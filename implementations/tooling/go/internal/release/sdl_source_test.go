package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// sdlGitTree makes an isolated Git object fixture. It does not use an index.
func sdlGitTree(t *testing.T, root string, files map[string][]byte) string {
	t.Helper()
	var input bytes.Buffer
	input.WriteString("commit refs/heads/fixture\ncommitter Fixture <fixture@example.invalid> 1 +0000\ndata 7\nfixture\ndeleteall\n")
	for name, data := range files {
		input.WriteString("M 100644 inline " + name + "\ndata ")
		input.WriteString(strings.TrimSpace(string(mustJSON(t, len(data)))))
		input.WriteByte('\n')
		input.Write(data)
		input.WriteByte('\n')
	}
	input.WriteByte('\n')
	cmd := exec.CommandContext(t.Context(), "/usr/bin/git", "fast-import", "--quiet", "--force")
	cmd.Dir, cmd.Env, cmd.Stdin = root, releaseEnvironment(false), &input
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture objects: %v: %s", err, data)
	}
	return fixtureGit(t, root, "rev-parse", "refs/heads/fixture")
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

type sdlFixture struct {
	root, sha string
	selection map[string]any
	files     map[string][]byte
}

func newSDLFixture(t *testing.T) *sdlFixture {
	t.Helper()
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	f := &sdlFixture{root: root, files: map[string][]byte{
		"implementations/go/go.mod":                                  []byte("module github.com/OpenRAE/rae/implementations/go\ngo 1.27.5\n"),
		"implementations/go/go.sum":                                  {},
		"implementations/go/contract/runtime/value.go":               []byte("package runtime; import _ \"runtime\"\n"),
		"implementations/go/contract/runtime/testdata/wire.json":     []byte("wire\n"),
		"implementations/go/runtime/provider/testdata/wire.json":     []byte("wire\n"),
		"implementations/go/runtime/provider/value.go":               []byte("package provider\n"),
		"implementations/go/internal/parity/value.go":                []byte("package parity\n"),
		"implementations/go/internal/testdata/consoleworker/main.go": []byte("package main\n"),
		"implementations/go/testdata/consumer/go.mod":                []byte("module example.org/consumer\n"),
		"implementations/go/cmd/raes/main.go":                        []byte("package main\n"),
		"implementations/go/runtime/httpapi/value.go":                []byte("package httpapi\n"),
		"contracts/schema.json":                                      []byte("{}\n"), "specs/example": []byte("spec\n"),
		"LICENSE": []byte("license\n"), "THIRD_PARTY_NOTICES.md": []byte("notices\n"),
	}}
	f.sha = sdlGitTree(t, root, f.files)
	model := map[string]any{"layers": []any{map[string]any{"name": "contract"}, map[string]any{"name": "runtime"}}, "packages": []any{
		map[string]any{"dir": "implementations/go/contract/runtime", "layer": "contract"},
		map[string]any{"dir": "implementations/go/runtime/provider", "layer": "runtime"},
		map[string]any{"dir": "implementations/go/internal/parity", "layer": "parity"},
		map[string]any{"dir": "implementations/go/cmd/raes", "layer": "command"},
		map[string]any{"dir": "implementations/go/runtime/httpapi", "layer": "adapter"},
	}}
	fixtureJSON(t, filepath.Join(root, "implementations/architecture.json"), model)
	fixtureJSON(t, filepath.Join(root, "docs/decisions/issue-1891-runtime-extraction-inventory.json"), map[string]any{"rules": []any{map[string]any{"old_prefix": "implementations/go", "owner": "rae", "disposition": "retained"}, map[string]any{"old_prefix": "implementations/go/internal/parity", "owner": "rae", "disposition": "migration-only"}}})
	f.selection = map[string]any{
		"schema_version": "raes-sdl-source/v1",
		"roots":          []string{"implementations/go", "contracts", "specs", "LICENSE", "THIRD_PARTY_NOTICES.md"},
		"module_files":   map[string]string{"go.mod": "implementations/tooling/release/sdl/sdl.mod", "go.sum": "implementations/tooling/release/sdl/sdl.sum"},
		"mixed_inputs":   []any{map[string]any{"path": "implementations/go/internal/testdata/consoleworker", "owner": "runtime"}, map[string]any{"path": "implementations/go/testdata/consumer", "owner": "consumer"}},
		"fixtures":       []any{map[string]string{"path": "implementations/go/contract/runtime/testdata/wire.json", "source_revision": f.sha, "source_path": "implementations/go/runtime/provider/testdata/wire.json", "sha256": digestBytes([]byte("wire\n"))}},
		"extraction":     map[string]string{"source_revision": "67d84de8d17366c0b25d124ef85662d6ccd7f2bf", "runtime_revision": "1aee4a442f94bc8db707bec835aed1789d673452", "record_sha256": "b8ad668e330a015972d3e071209ed150faaaf1b7c23dca04b6242a4237156ff0"},
	}
	for _, name := range []string{"go.mod", "go.sum"} {
		writeFixture(t, filepath.Join(root, "implementations/tooling/release/sdl", strings.Replace(name, "go.", "sdl.", 1)), f.files["implementations/go/"+name])
	}
	return f
}

func (f *sdlFixture) stage(ctx context.Context, t *testing.T, out string) (int, string) {
	t.Helper()
	fixtureJSON(t, filepath.Join(f.root, "implementations/tooling/release/sdl-source.json"), f.selection)
	var stdout, stderr bytes.Buffer
	code := Run(ctx, []string{"stage-sdl", "--repo-root", f.root, "--candidate-root", f.root, "--source-sha", f.sha, "--distribution-dir", out}, &stdout, &stderr)
	if code != 0 && stdout.Len() != 0 {
		t.Fatal("refusal has usable output")
	}
	return code, stderr.String()
}

type sdlSelectionCase struct {
	name   string
	change func(*testing.T, *sdlFixture)
}

func sdlSourceSelectionCases() []sdlSelectionCase {
	return []sdlSelectionCase{

		{"changed fixture bytes", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			f.files["implementations/go/contract/runtime/testdata/wire.json"] = []byte("changed\n")
			f.sha = sdlGitTree(t, f.root, f.files)
		}},
		{"unknown field", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			f.selection["unexpected"] = true
		}},
		{"injected roots", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			f.selection["roots"] = []string{"../outside"}
		}},
		{"duplicate mixed rule", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			f.selection["mixed_inputs"] = []any{map[string]string{"path": "implementations/go/testdata/consumer", "owner": "consumer"}, map[string]string{"path": "implementations/go/testdata/consumer", "owner": "consumer"}}
		}},
		{"wrong mixed owner", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			f.selection["mixed_inputs"] = []any{map[string]string{"path": "implementations/go/internal/testdata/consoleworker", "owner": "consumer"}, map[string]string{"path": "implementations/go/testdata/consumer", "owner": "runtime"}}
		}},
		{"missing migration authority", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			fixtureJSON(t, filepath.Join(f.root, "docs/decisions/issue-1891-runtime-extraction-inventory.json"), map[string]any{"rules": []any{}})
		}},
		{"unknown package", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			f.files["implementations/go/unknown/value.go"] = []byte("package unknown")
			f.sha = sdlGitTree(t, f.root, f.files)
		}},
		{"hidden module", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			f.files["implementations/go/contract/runtime/.hidden/go.mod"] = []byte("module example.org/hidden")
			f.sha = sdlGitTree(t, f.root, f.files)
		}},
		{"tagged runtime import", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			f.files["implementations/go/contract/runtime/tagged.go"] = []byte("//go:build hidden\n\npackage runtime; import _ \"github.com/OpenRAE/rae/implementations/go/runtime/provider\"\n")
			f.sha = sdlGitTree(t, f.root, f.files)
		}},
		{"runtime test import", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			f.files["implementations/go/contract/runtime/value_test.go"] = []byte("package runtime; import _ \"github.com/OpenRAE/runtime/implementations/go/runtime/provider\"\n")
			f.sha = sdlGitTree(t, f.root, f.files)
		}},
		{"module zip collision", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			f.files["implementations/go/contract/runtime/Value.go"] = []byte("package runtime\n")
			f.sha = sdlGitTree(t, f.root, f.files)
		}},
		{"runtime requirement", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			writeFixture(t, filepath.Join(f.root, "implementations/tooling/release/sdl/sdl.mod"), []byte("module github.com/OpenRAE/rae/implementations/go\ngo 1.27.5\nrequire go.temporal.io/sdk v1.52.0\n"))
		}},
		{"runtime sums", func(t *testing.T, f *sdlFixture) {
			t.Helper()
			writeFixture(t, filepath.Join(f.root, "implementations/tooling/release/sdl/sdl.sum"), []byte("go.temporal.io/sdk v1.52.0 h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n"))
		}},
	}
}

func TestSDLSourceSelection(t *testing.T) {
	t.Run("reviewed source", checkSDLReviewedSource)

	t.Run("real source and reviewed policy", checkSDLRealSourcePolicy)

	for _, tc := range sdlSourceSelectionCases() {
		t.Run(tc.name, func(t *testing.T) {
			f := newSDLFixture(t)
			tc.change(t, f)
			out := filepath.Join(t.TempDir(), "stage")
			if code, err := f.stage(t.Context(), t, out); code == 0 {
				t.Fatalf("unsafe source admitted: %s", err)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatalf("refusal left output: %v", err)
			}
		})
	}
}

// rewriteSDLArchive changes bytes after construction, outside source selection.
func rewriteSDLArchive(t *testing.T, raw []byte, change func(*tar.Header, []byte) (*tar.Header, []byte)) []byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	for {
		h, e := tr.Next()
		if e != nil {
			break
		}
		data := make([]byte, h.Size)
		if _, e = io.ReadFull(tr, data); e != nil {
			t.Fatal(e)
		}
		h, data = change(h, data)
		h.Size = int64(len(data))
		if e = tw.WriteHeader(h); e != nil {
			t.Fatal(e)
		}
		if _, e = tw.Write(data); e != nil {
			t.Fatal(e)
		}
	}
	if err = tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestSDLReleaseInventory(t *testing.T) {
	t.Run("source cannot use binary approval", checkSDLSourceNeedsInventory)
	t.Run("resolved version must match the reviewed requirement", checkSDLReviewedResolution)
	t.Run("module graph and linked runtime are refused", checkSDLRuntimeDependencies)

	t.Run("archive entries bind bytes and modes", checkSDLArchiveEntries)
	t.Run("release tag cannot hide excluded source", checkSDLReleaseTag)
}

func checkSDLReviewedSource(t *testing.T) {
	t.Helper()
	f := newSDLFixture(t)
	out := filepath.Join(t.TempDir(), "stage")
	if code, err := f.stage(t.Context(), t, out); code != 0 {
		t.Fatalf("SDL source selection is not available: status %d: %s", code, err)
	}
	data, err := fs.ReadFile(os.DirFS(out), "sdl-stage.json")
	if err != nil {
		t.Fatal(err)
	}
	var inventory struct {
		SourceTree string            `json:"source_tree"`
		Policy     map[string]string `json:"policy"`
	}
	if json.Unmarshal(data, &inventory) != nil || !sourcePattern.MatchString(inventory.SourceTree) || len(inventory.Policy) != 5 {
		t.Fatal("stage inputs are not bound to the protected policy and Git tree")
	}
	for _, name := range []string{"contract/runtime/value.go", "contract/runtime/testdata/wire.json", "go.mod", "go.sum"} {
		if _, err := os.Stat(filepath.Join(out, "source/implementations/go", name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"runtime", "internal/parity", "internal/testdata", "testdata/consumer", "cmd/raes"} {
		if _, err := os.Stat(filepath.Join(out, "source/implementations/go", name)); !os.IsNotExist(err) {
			t.Fatalf("excluded source exists: %s: %v", name, err)
		}
	}
}

func checkSDLRealSourcePolicy(t *testing.T) {
	t.Helper()
	repo, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	root, err := openDirectory(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	policy, err := loadSDLSourcePolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	names, err := sourceGit(t.Context(), repo, []string{"ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "implementations/go", "contracts", "specs", "LICENSE", "THIRD_PARTY_NOTICES.md"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	files := sdlPolicySourceFiles(t, root, policy, names)
	if _, err = policy.admitFiles(t.Context(), options{repo: repo}, files, false); err != nil {
		t.Fatal(err)
	}
	if len(policy.selection.Fixtures) != 31 {
		t.Fatal("retained fixture authority is missing")
	}
	// Retained tests cannot read data that leaves with the runtime or the parity harness.
	excluded := regexp.MustCompile(`"(\.\./)+(internal/(parity|testdata|runtime)|runtime|cmd/raes)/`)
	for _, file := range files {
		if strings.HasSuffix(file.name, ".go") && excluded.Match(file.data) {
			t.Errorf("retained source reads excluded data: %s", file.name)
		}
	}
}

func checkSDLSourceNeedsInventory(t *testing.T) {
	t.Helper()
	f := nativeFixture(t)
	assets, err := verifyAdmission(t.Context(), options{command: "verify-sdl", dist: f.dist, evidence: f.evidence}, f.index, f.identity, f.profile, f.policy, f.attestations)
	if err == nil || assets != nil {
		t.Fatal("source without an independent Git inventory was admitted")
	}
}

func checkSDLReviewedResolution(t *testing.T) {
	t.Helper()
	sum := "h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	mod := []byte("module github.com/OpenRAE/rae/implementations/go\ngo 1.27.5\nrequire example.org/dep v1.1.0\n")
	sums := []byte("example.org/dep v1.0.0 " + sum + "\nexample.org/dep v1.1.0 " + sum + "\n")
	modules := []byte(`{"Path":"github.com/OpenRAE/rae/implementations/go","Main":true,"Dir":"/candidate"}` + "\n" + `{"Path":"example.org/dep","Version":"v1.0.0","Sum":"` + sum + `"}`)
	if err := checkSDLResolution(modules, "/candidate", mod, sums); err == nil {
		t.Fatal("an older requirement was admitted")
	}
	modules = bytes.ReplaceAll(modules, []byte(`"Version":"v1.0.0"`), []byte(`"Version":"v1.1.0"`))
	if err := checkSDLResolution(modules, "/candidate", mod, sums); err != nil {
		t.Fatal(err)
	}
	for _, change := range []struct{ from, to string }{
		{`"Dir":"/candidate"`, `"Dir":"/foreign"`},
		{`"Version":"v1.1.0"`, `"Replace":{"Path":"/foreign"},"Version":"v1.1.0"`},
		{`"Main":true`, `"Main":false`},
	} {
		changed := bytes.ReplaceAll(modules, []byte(change.from), []byte(change.to))
		if err := checkSDLResolution(changed, "/candidate", mod, sums); err == nil {
			t.Fatal("foreign resolution was admitted")
		}
	}
	// Go lists pruned modules without a sum. They supply no packages.
	pruned := append(slices.Clone(modules), []byte("\n"+`{"Path":"example.org/pruned","Version":"v1.0.0"}`)...)
	if err := checkSDLResolution(pruned, "/candidate", mod, sums); err != nil {
		t.Fatal("a pruned module was refused:", err)
	}
	for name, changed := range map[string][]byte{
		"required module without a sum": bytes.ReplaceAll(modules, []byte(`,"Sum":"`+sum+`"`), nil),
		"unreviewed sum":                append(slices.Clone(modules), []byte("\n"+`{"Path":"example.org/pruned","Version":"v1.0.0","Sum":"`+sum+`"}`)...),
	} {
		if err := checkSDLResolution(changed, "/candidate", mod, sums); err == nil {
			t.Fatal("unreviewed resolution was admitted:", name)
		}
	}
}

func checkSDLRuntimeDependencies(t *testing.T) {
	t.Helper()
	sum := "h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	info := &debug.BuildInfo{Main: debug.Module{Path: "github.com/OpenRAE/rae/implementations/go"}}
	mod := []byte("module " + info.Main.Path + "\ngo 1.27.5\n")
	if err := checkSDLDependencies(info, mod, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := checkSDLDependencies(info, mod, nil, []string{info.Main.Path + " github.com/OpenRAE/runtime/implementations/go@v0.0.0"}); err == nil {
		t.Fatal("transitive runtime was admitted")
	}
	info.Deps = []*debug.Module{{Path: "go.temporal.io/sdk", Version: "v1.52.0", Sum: sum}}
	mod = append(mod, []byte("require go.temporal.io/sdk v1.52.0\n")...)
	if err := checkSDLDependencies(info, mod, []byte("go.temporal.io/sdk v1.52.0 "+sum+"\n"), nil); err == nil {
		t.Fatal("linked runtime was admitted")
	}
}

func checkSDLArchiveEntries(t *testing.T) {
	t.Helper()
	f := newSDLFixture(t)
	out := filepath.Join(t.TempDir(), "stage")
	if code, err := f.stage(t.Context(), t, out); code != 0 {
		t.Fatal(err)
	}
	raw, err := fs.ReadFile(os.DirFS(out), "sdl-source.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	opts := options{repo: f.root, candidate: f.root, sourceSHA: f.sha}
	if err = verifySDLSource(t.Context(), opts, raw, false); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"bytes", "mode", "module", "requirements", "sum", "license", "contracts", "runtime", "traversal", "link", "collision"} {
		t.Run(kind, func(t *testing.T) {
			change := sdlArchiveChange{kind: kind}
			changed := rewriteSDLArchive(t, raw, change.apply)
			if !change.seen {
				t.Fatal("fixture target is missing")
			}
			if err := verifySDLSource(t.Context(), opts, changed, false); err == nil {
				t.Fatal("changed source was admitted")
			}
		})
	}
}

func checkSDLReleaseTag(t *testing.T) {
	t.Helper()
	f := newSDLFixture(t)
	out := filepath.Join(t.TempDir(), "combined")
	if code, err := f.stage(t.Context(), t, out); code != 0 {
		t.Fatal(err)
	}
	raw, err := fs.ReadFile(os.DirFS(out), "sdl-source.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	tag := "implementations/go/v0.1.0"
	fixtureGit(t, f.root, "tag", tag, f.sha)
	opts := options{repo: f.root, candidate: f.root, sourceSHA: f.sha, tag: tag}
	if err = verifySDLSource(t.Context(), opts, raw, true); err == nil {
		t.Fatal("combined tag was admitted")
	}
	policyRoot, err := openDirectory(f.root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = policyRoot.Close() }()
	policy, err := loadSDLSourcePolicy(policyRoot)
	if err != nil {
		t.Fatal(err)
	}
	removeSDLExcludedFiles(t, f, policy)
	f.sha = sdlGitTree(t, f.root, f.files)
	opts.sourceSHA = f.sha
	opts.tag = "implementations/go/v0.1.1"
	fixtureGit(t, f.root, "tag", opts.tag, f.sha)
	out = filepath.Join(t.TempDir(), "split")
	if code, err := f.stage(t.Context(), t, out); code != 0 {
		t.Fatal(err)
	}
	raw, err = fs.ReadFile(os.DirFS(out), "sdl-source.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	if err = verifySDLSource(t.Context(), opts, raw, true); err != nil {
		t.Fatal(err)
	}
	opts.tag = tag
	if err = verifySDLSource(t.Context(), opts, raw, true); err == nil {
		t.Fatal("foreign tag revision was admitted")
	}
	checkSDLUnlistedTagFiles(t, f, opts, raw)
}

func sdlPolicySourceFiles(t *testing.T, root *os.Root, policy sdlSourcePolicy, names []byte) []sdlSourceFile {
	t.Helper()
	var files []sdlSourceFile
	for name := range strings.SplitSeq(strings.TrimSuffix(string(names), "\x00"), "\x00") {
		keep, keepErr := policy.keep(name)
		if keepErr != nil {
			t.Fatalf("%s: %v", name, keepErr)
		}
		if !keep {
			continue
		}
		data, err := root.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, sdlSourceFile{name: name, mode: "100644", data: data})
	}
	return files
}

type sdlArchiveChange struct {
	kind string
	seen bool
}

func (c *sdlArchiveChange) apply(h *tar.Header, data []byte) (*tar.Header, []byte) {
	target := sdlArchiveTarget(c.kind)
	if h.Name == target {
		switch c.kind {
		case "mode":
			h.Mode = 0o600
		case "runtime":
			h.Name = "implementations/go/runtime/provider/value.go"
		case "traversal":
			h.Name = "../foreign"
		case "link":
			h.Typeflag = tar.TypeSymlink
			h.Linkname = "LICENSE"
			data = nil
		case "collision":
			h.Name = "LICENSE"
		default:
			data = append(data, []byte("changed")...)
		}
		c.seen = true
	}
	return h, data
}

func sdlArchiveTarget(kind string) string {
	target := "implementations/go/contract/runtime/value.go"
	switch kind {
	case "module", "requirements":
		target = "implementations/go/go.mod"
	case "sum":
		target = "implementations/go/go.sum"
	case "license":
		target = "LICENSE"
	case "contracts":
		target = "contracts/schema.json"
	}
	return target
}

func removeSDLExcludedFiles(t *testing.T, f *sdlFixture, policy sdlSourcePolicy) {
	t.Helper()
	for name := range f.files {
		keep, keepErr := policy.keep(name)
		if keepErr != nil {
			t.Fatal(keepErr)
		}
		if !keep && policy.owner(name) != "consumer" {
			delete(f.files, name)
		}
	}
}

func checkSDLUnlistedTagFiles(t *testing.T, f *sdlFixture, opts options, raw []byte) {
	t.Helper()
	for i, name := range []string{"outside/go.mod", "outside/helper.go", "go.work", "implementations/go/testdata/consumer/nested/go.mod"} {
		f.files[name] = []byte("module example.org/hidden\n")
		if strings.HasSuffix(name, ".go") {
			f.files[name] = []byte("package main\n")
		}
		f.sha = sdlGitTree(t, f.root, f.files)
		opts.sourceSHA = f.sha
		opts.tag = "implementations/go/v0.2." + strconv.Itoa(i)
		fixtureGit(t, f.root, "tag", opts.tag, f.sha)
		if err := verifySDLSource(t.Context(), opts, raw, true); err == nil {
			t.Errorf("unlisted tag module or helper was admitted: %s", name)
		}
		delete(f.files, name)
	}
}

func TestRuntimeModuleUsesPathBoundaries(t *testing.T) {
	for name, want := range map[string]bool{
		"github.com/OpenRAE/runtime":                    true,
		"github.com/OpenRAE/runtime/implementations/go": true,
		"github.com/OpenRAE/runtime-tools":              false,
		"github.com/jackc/pgx/v5":                       true,
		"go.temporal.io/sdk":                            true,
		"modernc.org/sqlite":                            true,
		"modernc.organization/sqlite":                   false,
	} {
		if got := runtimeModule(name); got != want {
			t.Errorf("runtimeModule(%q) = %t, want %t", name, got, want)
		}
	}
}
