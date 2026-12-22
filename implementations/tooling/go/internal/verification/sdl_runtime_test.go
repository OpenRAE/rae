package verification

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/sumdb/dirhash"
	modzip "golang.org/x/mod/zip"
)

func TestSDLRuntimeInputs(t *testing.T) {
	t.Run("pin", testSDLRuntimePin)
	t.Run("resolution", testSDLRuntimeResolution)
	t.Run("required tests", testSDLRuntimeRequiredTests)
	t.Run("source unchanged", testSDLRuntimeSourceUnchanged)
	t.Run("step prerequisites", testSDLRuntimePrerequisites)
}

func testSDLRuntimePin(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		name string
		edit func(*sdlRuntimeDownload)
	}{
		{"valid", func(*sdlRuntimeDownload) {}},
		{"wrong module", func(p *sdlRuntimeDownload) { p.Path += "/foreign" }},
		{"wrong version", func(p *sdlRuntimeDownload) { p.Version = "v0.0.1" }},
		{"wrong sum", func(p *sdlRuntimeDownload) { p.Sum = "wrong" }},
		{"wrong module sum", func(p *sdlRuntimeDownload) { p.GoModSum = "wrong" }},
		{"wrong origin", func(p *sdlRuntimeDownload) { p.Origin.Hash = "wrong" }},
		{"missing origin", func(p *sdlRuntimeDownload) { p.Origin = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := sdlRuntimeDownload{Path: sdlRuntimePath, Version: sdlRuntimeVersion, Sum: sdlRuntimeSum, GoModSum: sdlRuntimeModSum, Dir: "/module"}
			p.Origin = &sdlRuntimeOrigin{Hash: sdlRuntimeCommit}
			tc.edit(&p)
			if err := checkSDLRuntimePin(p); (err == nil) != (tc.name == "valid") {
				t.Fatalf("pin check: %v", err)
			}
		})
	}
}

func testSDLRuntimeResolution(t *testing.T) {
	t.Helper()
	for _, name := range []string{"valid", "replacement", "package replacement", "foreign main", "second main", "outside SDL", "missing modules", "missing packages", "wrong runtime", "foreign SDL module"} {
		t.Run(name, func(t *testing.T) { checkSDLRuntimeResolutionCase(t, name) })
	}
}

// writeModuleCache writes one module to a private cache in the layout that Go reads.
func writeModuleCache(t *testing.T, cache string) string {
	t.Helper()
	version := module.Version{Path: "example.org/dep", Version: "v1.0.0"}
	source := t.TempDir()
	write(t, source, "go.mod", "module example.org/dep\n\ngo 1.27\n")
	write(t, source, "dep.go", "package dep\n")
	downloads := filepath.Join(cache, "cache/download/example.org/dep/@v")
	write(t, downloads, "v1.0.0.mod", "module example.org/dep\n\ngo 1.27\n")
	write(t, downloads, "v1.0.0.info", `{"Version":"v1.0.0"}`)
	archive := filepath.Join(downloads, "v1.0.0.zip")
	downloadsRoot, err := os.OpenRoot(downloads)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = downloadsRoot.Close() }()
	file, err := downloadsRoot.Create("v1.0.0.zip")
	if err != nil {
		t.Fatal(err)
	}
	if createErr := errors.Join(modzip.CreateFromDir(file, version, source), file.Close()); createErr != nil {
		t.Fatal(createErr)
	}
	sum, err := dirhash.HashZip(archive, dirhash.Hash1)
	if err != nil {
		t.Fatal(err)
	}
	write(t, downloads, "v1.0.0.ziphash", sum)
	if unzipErr := modzip.Unzip(filepath.Join(cache, "example.org/dep@v1.0.0"), version, archive); unzipErr != nil {
		t.Fatal(unzipErr)
	}
	sourceRoot, err := os.OpenRoot(source)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sourceRoot.Close() }()
	modSum, err := dirhash.Hash1([]string{"go.mod"}, func(string) (io.ReadCloser, error) { return sourceRoot.Open("go.mod") })
	if err != nil {
		t.Fatal(err)
	}
	return "example.org/dep v1.0.0 " + sum + "\nexample.org/dep v1.0.0/go.mod " + modSum + "\n"
}

func TestSDLRuntimeRefusesAModifiedModuleCache(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("GOMODCACHE", cache)
	s := &sdlRuntimeRun{scratch: t.TempDir()}
	s.modfile = filepath.Join(s.scratch, "runtime.mod")
	write(t, s.scratch, "runtime.sum", writeModuleCache(t, cache))
	write(t, s.scratch, "runtime.mod", "module example.org/sdl\n\ngo 1.27\n\nrequire example.org/dep v1.0.0\n")
	write(t, s.sdlModule(), "go.mod", "module example.org/sdl\n\ngo 1.27\n")
	if result := s.verifyCache(t.Context()); result.ExitCode != 0 {
		t.Fatalf("an exact module cache was refused: %+v", result)
	}
	extracted := filepath.Join(cache, "example.org/dep@v1.0.0", "dep.go")
	if err := os.Chmod(extracted, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extracted, []byte("package dep\n\nfunc init() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result := s.verifyCache(t.Context()); result.ExitCode == 0 {
		t.Fatal("modified module source was admitted")
	}
}

// writeGoClient puts a private go command first in PATH. It records each call and fails.
func writeGoClient(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	write(t, dir, "go", "#!/bin/sh\n{ echo \"CALL $*\"; /usr/bin/env; } >> '"+log+"'\nexit 1\n")
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.Chmod("go", 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return log
}

func TestSDLRuntimeStopsWhenAcquisitionFails(t *testing.T) {
	log := writeGoClient(t)
	const marker = "synthetic-credential-marker"
	for _, name := range []string{"GITHUB_TOKEN", "GOPROXY", "GOAUTH", "RAES_GO_TEST_SANDBOX_IMAGE", "GOVERNANCE_REFERENCE_PYTHON"} {
		t.Setenv(name, marker)
	}
	t.Setenv("GOFLAGS", "-toolexec="+marker)
	s := &sdlRuntimeRun{scratch: t.TempDir(), modfile: "runtime.mod"}
	if err := os.MkdirAll(s.sdlModule(), 0o700); err != nil {
		t.Fatal(err)
	}
	stages := s.steps()
	stages[0].run = func(context.Context) stageResult { return pass() }
	got := collect(t.Context(), laneSDLRuntime, inOrder(stages))
	if got.ExitCode != 1 || got.Stages[0].ExitCode != 0 {
		t.Fatalf("acquisition failure was admitted: %+v", got)
	}
	for _, stage := range got.Stages[1:] {
		if stage.ExitCode == 0 {
			t.Errorf("%s passed after a failed acquisition", stage.Name)
		}
	}
	calls, err := fs.ReadFile(os.DirFS(filepath.Dir(log)), filepath.Base(log))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(calls), "CALL ") != 1 || !strings.Contains(string(calls), "CALL mod download") {
		t.Fatalf("work continued after a failed acquisition: %s", calls)
	}
	if strings.Contains(string(calls), marker) || !strings.Contains(string(calls), "\n"+sdlGoFlags+"\n") {
		t.Fatalf("the caller environment reached the Go command: %s", calls)
	}
}

func TestSDLRuntimePairIdentifiesItsInputs(t *testing.T) {
	object, digest := strings.Repeat("a", 40), strings.Repeat("b", 64)
	stage := `{"source_sha":"` + object + `","source_tree":"` + object + `","archive_sha256":"` + digest + `"}`
	modules := `{"Path":"example.org/sdl","Main":true}` + "\n" + `{"Path":"example.org/dep","Version":"v1.0.0"}`
	pair, err := newSDLRuntimePair([]byte(stage), []byte(modules))
	if err != nil {
		t.Fatal(err)
	}
	want := &sdlRuntimePair{SourceSHA: object, SourceTree: object, ArchiveSHA256: digest, RuntimeVersion: sdlRuntimeVersion, RuntimeSum: sdlRuntimeSum, RuntimeCommit: sdlRuntimeCommit, Modules: []string{"example.org/sdl", "example.org/dep@v1.0.0"}}
	if diff := cmp.Diff(want, pair); diff != "" {
		t.Fatal(diff)
	}
	for _, invalid := range []string{"{}", strings.ReplaceAll(stage, object, "HEAD"), strings.ReplaceAll(stage, digest, "")} {
		if _, err := newSDLRuntimePair([]byte(invalid), []byte(modules)); err == nil {
			t.Fatalf("an inexact pair was admitted: %s", invalid)
		}
	}
}

func checkSDLRuntimeResolutionCase(t *testing.T, name string) {
	t.Helper()
	const dir = "/private/source/implementations/go"
	modules := []sdlRuntimeModule{{Path: sdlRuntimeSDL, Dir: dir, Main: true}, {Path: sdlRuntimePath, Version: sdlRuntimeVersion, Dir: "/cache/runtime"}}
	packages := []sdlRuntimePackage{{ImportPath: sdlRuntimeSDL + "/sdl", Dir: dir + "/sdl", Module: &modules[0]}}
	switch name {
	case "replacement":
		modules[1].Replace = &sdlRuntimeModule{Path: "foreign"}
	case "package replacement":
		packages[0].Module = &sdlRuntimeModule{Path: sdlRuntimeSDL, Main: true, Dir: dir, Replace: &sdlRuntimeModule{Path: "foreign"}}
	case "foreign main":
		modules[0].Path = "foreign"
	case "second main":
		modules = append(modules, modules[0])
	case "outside SDL":
		packages[0].Dir = dir + "-foreign/sdl"
	case "missing modules":
		modules = nil
	case "missing packages":
		packages = nil
	case "wrong runtime":
		modules[1].Version = "v0.0.1"
	case "foreign SDL module":
		packages[0].Module = &sdlRuntimeModule{Path: "foreign"}
	}

	// Go emits a stream of objects, not a JSON array.
	var moduleData, packageData []byte
	for _, m := range modules {
		moduleData = append(moduleData, encodeSDLRuntimeInput(t, m)...)
		moduleData = append(moduleData, '\n')
	}
	for _, p := range packages {
		packageData = append(packageData, encodeSDLRuntimeInput(t, p)...)
		packageData = append(packageData, '\n')
	}
	if err := checkSDLRuntimeResolution(moduleData, packageData, dir); (err == nil) != (name == "valid") {
		t.Fatalf("resolution check: %v", err)
	}
}

func testSDLRuntimeRequiredTests(t *testing.T) {
	t.Helper()
	for _, name := range []string{"valid", "missing", "skip", "fail", "empty selection", "empty output"} {
		t.Run(name, func(t *testing.T) { checkSDLRuntimeRequiredTestsCase(t, name) })
	}
}

func testSDLRuntimeSourceUnchanged(t *testing.T) {
	t.Helper()
	for _, name := range []string{"valid", "changed", "removed", "added"} {
		t.Run(name, func(t *testing.T) {
			before := map[string][32]byte{"source.go": {1}, "runtime.mod": {2}, "runtime.sum": {3}}
			after := map[string][32]byte{"source.go": {1}, "runtime.mod": {2}, "runtime.sum": {3}}
			switch name {
			case "changed":
				after["source.go"] = [32]byte{9}
			case "removed":
				delete(after, "source.go")
			case "added":
				after["new.go"] = [32]byte{4}
			}
			if err := checkSDLRuntimeUnchanged(before, after); (err == nil) != (name == "valid") {
				t.Fatalf("digest check: %v", err)
			}
		})
	}
}

func testSDLRuntimePrerequisites(t *testing.T) {
	t.Helper()
	steps := (runner{}).sdlRuntimeSteps()
	var names []string
	for i, stage := range steps {
		names = append(names, stage.name)
		if i > 0 && stage.run(context.Background()).ExitCode == 0 {
			t.Errorf("%s ran without its prerequisite", stage.name)
		}
	}
	if !slices.Equal(names, []string{"stage-source", "runtime-pin", "resolution", "module-cache", "fixtures", "compile", "runtime-tests", "source-unchanged"}) {
		t.Fatalf("steps: %v", names)
	}
}

func TestSDLRuntimeReviewedModules(t *testing.T) {
	base, err := modfile.Parse("sdl.mod", readSDLRuntimeModule(t, "sdl.mod"), nil)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := modfile.Parse("runtime.mod", readSDLRuntimeModule(t, "runtime.mod"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Module.Mod.Path != base.Module.Mod.Path || runtime.Go.Version != base.Go.Version || len(runtime.Replace) != 0 {
		t.Fatal("runtime modfile must retain the SDL module without replacements")
	}
	for _, req := range base.Require {
		if !slices.ContainsFunc(runtime.Require, func(r *modfile.Require) bool { return r.Mod == req.Mod }) {
			t.Errorf("missing SDL requirement %s", req.Mod)
		}
	}
	if !slices.ContainsFunc(runtime.Require, func(r *modfile.Require) bool {
		return r.Mod.Path == sdlRuntimePath && r.Mod.Version == sdlRuntimeVersion
	}) {
		t.Fatal("runtime pin is missing")
	}
	sums := readSDLRuntimeSums(t)
	if sums[sdlRuntimePath+" "+sdlRuntimeVersion] != sdlRuntimeSum || sums[sdlRuntimePath+" "+sdlRuntimeVersion+"/go.mod"] != sdlRuntimeModSum {
		t.Fatal("runtime sums differ from the pin")
	}
}

func TestSDLRuntimeDigests(t *testing.T) {
	for _, name := range []string{"valid", "source", "runtime.mod", "runtime.sum", "added", "removed", "symlink"} {
		t.Run(name, func(t *testing.T) { checkSDLRuntimeDigestCase(t, name) })
	}
}

func checkSDLRuntimeRequiredTestsCase(t *testing.T, name string) {
	t.Helper()
	names := []string{"TestRequired", "TestOther"}
	var data []byte
	for _, test := range names {
		if name == "missing" && test == names[1] {
			continue
		}
		action := "pass"
		if name == "skip" || name == "fail" {
			action = name
		}
		for _, event := range []string{"run", action} {
			b, err := json.Marshal(testEvent{Action: event, Package: "runtime/control", Test: test})
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, b...)
		}
	}
	if name == "empty selection" {
		names = nil
	}
	if name == "empty output" {
		data = nil
	}
	result := checkSDLRuntimeTests(data, names)
	if (result.ExitCode == 0) != (name == "valid") {
		t.Fatalf("test check: %+v", result)
	}
}

func checkSDLRuntimeDigestCase(t *testing.T, name string) {
	t.Helper()
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, data string) {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(source, "source.go"), "source")
	write(filepath.Join(dir, "runtime.mod"), "module")
	write(filepath.Join(dir, "runtime.sum"), "sums")
	before, err := sdlRuntimeDigests(source, filepath.Join(dir, "runtime.mod"))
	if err != nil {
		t.Fatal(err)
	}
	switch name {
	case "source":
		write(filepath.Join(source, "source.go"), "changed")
	case "runtime.mod", "runtime.sum":
		write(filepath.Join(dir, name), "changed")
	case "added":
		write(filepath.Join(source, "added.go"), "added")
	case "removed":
		if removeErr := os.Remove(filepath.Join(source, "source.go")); removeErr != nil {
			t.Fatal(removeErr)
		}
	case "symlink":
		if linkErr := os.Symlink(filepath.Join(dir, "runtime.mod"), filepath.Join(source, "link")); linkErr != nil {
			t.Fatal(linkErr)
		}
	}
	after, err := sdlRuntimeDigests(source, filepath.Join(dir, "runtime.mod"))
	if err == nil {
		err = checkSDLRuntimeUnchanged(before, after)
	}
	if (err == nil) != (name == "valid") {
		t.Fatalf("digest check: %v", err)
	}
}

func readSDLRuntimeModule(t *testing.T, name string) []byte {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS("../../../release/sdl"), name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readSDLRuntimeSums(t *testing.T) map[string]string {
	t.Helper()
	sums := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(readSDLRuntimeModule(t, "runtime.sum"))), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || !strings.HasPrefix(fields[2], "h1:") {
			t.Fatalf("invalid sum: %q", line)
		}
		sums[fields[0]+" "+fields[1]] = fields[2]
	}
	return sums
}

func encodeSDLRuntimeInput(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
