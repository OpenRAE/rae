package researchcapture

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func nativePreparationFixture(t *testing.T) (evidenceStore, captureOptions) {
	t.Helper()
	root, _ := newCaptureTestRoot(t, testFormalFamily)
	var closure []byte
	for _, module := range []struct{ folder, command string }{
		{"implementations/go", "researchobserve"},
		{"implementations/tooling/go", "researchcheck"},
	} {
		modulePath := "github.com/OpenRAE/rae/" + module.folder
		writeCaptureFile(t, root, module.folder+"/go.mod", []byte("module "+modulePath+"\n\ngo 1.27.5\n"))
		writeCaptureFile(t, root, module.folder+"/go.sum", nil)
		dir := filepath.Join(root, module.folder, "cmd", module.command)
		writeCaptureFile(t, dir, "main.go", []byte("package main\nfunc main() {}\n"))
		row := buildPackage{Dir: dir, ImportPath: modulePath + "/cmd/" + module.command,
			Module: &buildModule{Path: modulePath, Dir: filepath.Join(root, module.folder), Main: true}, GoFiles: []string{"main.go"}}
		raw, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		closure = append(append(closure, raw...), '\n')
	}
	captureGit(t, root, "init", "--initial-branch=dev", "--quiet")
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Bind native preparation fixture")
	file := filepath.Join(t.TempDir(), "closure.json")
	writeCaptureFile(t, filepath.Dir(file), filepath.Base(file), closure)
	return openRetainedStore(t, root, testFormalFamily), captureOptions{
		outputDir: ".cache/prepared", moduleCache: t.TempDir(),
		buildClosures: map[string]string{file: digest(closure)}, instrumentSHA: strings.Repeat("a", 64),
	}
}

func TestNativePreparationBindsBothCommandsAndExactSourceBytes(t *testing.T) {
	t.Parallel()
	store, opts := nativePreparationFixture(t)
	state, inventory, err := store.prepareSourceState(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(values(state["sources"])) != 6 || len(values(inventory["project_files"])) != 6 || len(values(inventory["module_sources"])) != 0 {
		t.Fatalf("incomplete source closure: %v, %v", state, inventory)
	}
	if err = store.checkSourceInventory(t.Context(), inventory, state, opts.instrumentSHA, opts.moduleCache, true); err != nil {
		t.Fatal(err)
	}
	writeCaptureFile(t, store.root, "implementations/go/cmd/researchobserve/main.go", []byte("package main\nfunc main() { panic(1) }\n"))
	if err = store.checkSourceInventory(t.Context(), inventory, state, opts.instrumentSHA, opts.moduleCache, true); err == nil {
		t.Fatal("an observation source changed without invalidating its inventory")
	}
	if _, _, err = store.prepareSourceState(t.Context(), captureOptions{buildClosures: map[string]string{}}); err == nil {
		t.Fatal("preparation admitted closures without both research commands")
	}
}

func TestNativePreparationAuthenticatesExternalModuleInputs(t *testing.T) {
	t.Parallel()
	store, opts := nativePreparationFixture(t)
	const checksum = "h1:W7llaO6kldCrgRHilnsiePcXERbs+zcMNthZ2POWt0w="
	writeCaptureFile(t, opts.moduleCache, fixtureModuleFile, []byte("locked module data\n"))
	writeCaptureFile(t, store.root, fixtureGoSum, []byte("example.org/Example v1.2.3 "+checksum+"\n"))
	moduleDir := filepath.Join(opts.moduleCache, filepath.Dir(fixtureModuleFile))
	row := buildPackage{Dir: moduleDir, ImportPath: "example.org/Example", GoFiles: []string{"input.txt"},
		Module: &buildModule{Path: "example.org/Example", Version: "v1.2.3", Sum: checksum, Dir: moduleDir}}
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	for file := range opts.buildClosures {
		closure := append(readCaptureFile(t, filepath.Dir(file), filepath.Base(file)), raw...)
		closure = append(append(closure, '\n'), raw...)
		writeCaptureFile(t, filepath.Dir(file), filepath.Base(file), closure)
		opts.buildClosures[file] = digest(closure)
	}
	state, inventory, err := store.prepareSourceState(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(values(inventory["module_sources"])) != 1 || state["checkout_state"] != checkoutModified {
		t.Fatalf("module deduplication or source posture differs: %v, %v", state, inventory)
	}
	writeCaptureFile(t, opts.moduleCache, fixtureModuleFile, []byte("changed dependency\n"))
	if _, _, err = store.prepareSourceState(t.Context(), opts); err == nil {
		t.Fatal("preparation admitted dependency bytes that differ from go.sum")
	}
	builder := nativeBuildInputs{store: store, opts: opts, modules: map[[4]string]document{}}
	outside := *row.Module
	outside.Dir = t.TempDir()
	writeCaptureFile(t, outside.Dir, "input.txt", []byte("locked module data\n"))
	if err = builder.moduleInput(&outside, filepath.Join(outside.Dir, "input.txt")); err == nil {
		t.Fatal("module input outside the approved offline cache was admitted")
	}
}

func TestNativePreparationRejectsUnsafeBuildDeclarations(t *testing.T) {
	t.Parallel()
	store, opts := nativePreparationFixture(t)
	base := buildPackage{Dir: filepath.Join(store.root, "implementations/go/cmd/researchobserve"),
		ImportPath: "github.com/OpenRAE/rae/implementations/go/cmd/researchobserve", GoFiles: []string{"main.go"}}
	for _, test := range []struct {
		name string
		edit func(*buildPackage)
	}{
		{"missing-module", func(row *buildPackage) { row.Module = nil }},
		{"replacement", func(row *buildPackage) { row.Module.Replace = &buildModule{} }},
		{"relative-package", func(row *buildPackage) { row.Dir = "relative" }},
		{"relative-module", func(row *buildPackage) { row.Module.Dir = "relative" }},
		{"traversal", func(row *buildPackage) { row.GoFiles = []string{"../main.go"} }},
		{"outside-project", func(row *buildPackage) { row.Dir = t.TempDir() }},
		{"module-without-checksum", func(row *buildPackage) { row.Module.Main = false }},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := base
			row.Module = &buildModule{Path: "github.com/OpenRAE/rae/implementations/go", Dir: filepath.Join(store.root, "implementations/go"), Main: true}
			test.edit(&row)
			builder := nativeBuildInputs{store: store, opts: opts, project: map[string]string{}, modules: map[[4]string]document{}, commands: map[string]bool{}}
			if err := builder.addPackage(row); err == nil {
				t.Fatal("unsafe build declaration was admitted")
			}
		})
	}
	for _, raw := range []string{"{", "{} true", `{"Standard":true} trailing`} {
		builder := nativeBuildInputs{store: store, opts: opts}
		if err := builder.readClosure(t.Context(), []byte(raw)); err == nil {
			t.Fatalf("malformed closure %q was admitted", raw)
		}
	}
	builder := nativeBuildInputs{store: store, opts: opts}
	if err := builder.admitSize(sourceLimit + 1); err == nil {
		t.Fatal("oversized build inputs were admitted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := builder.readClosure(ctx, []byte(`{"Standard":true}`)); err == nil {
		t.Fatal("cancelled build collection continued")
	}
}

func TestNativePreparationRefusesBeforePublishingPartialOutput(t *testing.T) {
	t.Parallel()
	store, opts := nativePreparationFixture(t)
	for _, edit := range []func(*captureOptions){
		func(options *captureOptions) { options.outputDir = "../outside" },
		func(options *captureOptions) { options.template = "unindexed.json" },
		func(options *captureOptions) {
			options.buildClosures = map[string]string{"/missing/closure.json": strings.Repeat("b", 64)}
		},
	} {
		invalid := opts
		edit(&invalid)
		if _, err := store.prepareNative(t.Context(), invalid); err == nil {
			t.Fatal("unsafe preparation was admitted")
		}
		if _, err := os.Stat(filepath.Join(store.root, opts.outputDir)); !os.IsNotExist(err) {
			t.Fatalf("failed preparation published output: %v", err)
		}
	}
}

func TestNativePreparationPersistsOnlyPassingPinnedObservations(t *testing.T) {
	t.Parallel()
	if err := exec.CommandContext(t.Context(), "/usr/bin/bwrap", "--unshare-net", "--ro-bind", "/usr", "/usr",
		"--ro-bind-try", "/lib", "/lib", "--ro-bind-try", "/lib64", "/lib64", "/usr/bin/true").Run(); err != nil {
		if os.Getenv("RAES_REQUIRE_GO_CAPTURE_REPLAY") == "1" {
			t.Fatalf("required replay sandbox is unavailable: %v", err)
		}
		t.Skip("the replay sandbox is unavailable")
	}
	store, opts := nativePreparationFixture(t)
	program := []byte("#!/bin/sh\nprintf '%s\\n' '{\"version\":1,\"findings\":[],\"cases\":{\"fixture\":{\"verdict\":\"observed\",\"validation\":\"passed\",\"measures\":{},\"claim_scope\":\"fixture-only\"}}}'\n")
	opts.instrument = filepath.Join(t.TempDir(), "producer")
	opts.instrumentSHA = digest(program)
	if err := os.WriteFile(opts.instrument, program, 0o500); err != nil { // #nosec G306 -- A fixed fixture producer runs only inside the replay sandbox.
		t.Fatal(err)
	}
	result, err := store.prepareNative(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := decodeDocument([]byte(result), documentLimit)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _, err := store.json(text(prepared[snapshotLabel]), documentLimit)
	if err != nil {
		t.Fatal(err)
	}
	run := readCaptureObject(t, store.root, text(prepared["observation_run"]))
	if snapshot[profileField] != nativeSnapshotProfile || run["producer_sha256"] != opts.instrumentSHA || !replayPassed(object(snapshot["replay"])) {
		t.Fatalf("preparation lost its observation or producer binding: %v, %v", snapshot, run)
	}
	if _, err = store.prepareNative(t.Context(), opts); err != nil {
		t.Fatalf("identical preparation was not idempotent: %v", err)
	}
	program = []byte(strings.ReplaceAll(string(program), `"validation":"passed"`, `"validation":"failed"`))
	opts.instrument = filepath.Join(filepath.Dir(opts.instrument), "refusing-producer")
	if err = os.WriteFile(opts.instrument, program, 0o500); err != nil { // #nosec G306 -- Replace the private fixture producer with a fixed refusal result.
		t.Fatal(err)
	}
	opts.instrumentSHA, opts.outputDir = digest(program), ".cache/refused"
	if _, err = store.prepareNative(t.Context(), opts); err == nil {
		t.Fatal("preparation persisted failed observations")
	}
	if _, err = os.Stat(filepath.Join(store.root, opts.outputDir)); !os.IsNotExist(err) {
		t.Fatalf("failed observations left prepared output: %v", err)
	}
}
