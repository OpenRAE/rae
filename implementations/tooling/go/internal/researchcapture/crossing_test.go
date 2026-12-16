package researchcapture

import (
	"archive/zip"
	"encoding/base64"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/mod/sumdb/dirhash"
)

func crossingPreparationFixture(t *testing.T) (evidenceStore, captureOptions) {
	t.Helper()
	root := t.TempDir()
	writeCaptureFile(t, root, crossingProtocol, []byte(`{"schema_version":"participant-crossing-capture-protocol/v1","family":"participant-crossing"}`))
	closure := []byte{}
	for _, item := range []struct{ module, command string }{{"implementations/go", "internal/runtime/cmd/crossingobserve"}, {"implementations/tooling/go", "cmd/researchcheck"}, {"implementations/tooling/go", "cmd/prooftool"}} {
		modulePath := "github.com/OpenRAE/rae/" + item.module
		writeCaptureFile(t, root, item.module+"/go.mod", []byte("module "+modulePath+"\n\ngo 1.27.5\n"))
		writeCaptureFile(t, root, item.module+"/go.sum", nil)
		dir := filepath.Join(root, item.module, item.command)
		writeCaptureFile(t, dir, "main.go", []byte("package main\nfunc main(){}\n"))
		row := buildPackage{Dir: dir, ImportPath: modulePath + "/" + item.command, Module: &buildModule{Path: modulePath, Dir: filepath.Join(root, item.module), Main: true}, GoFiles: []string{"main.go"}}
		raw, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		closure = append(append(closure, raw...), '\n')
	}
	captureGit(t, root, "init", "--initial-branch=dev", "--quiet")
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Bind crossing capture fixture")
	file := filepath.Join(t.TempDir(), "closure.json")
	writeCaptureFile(t, filepath.Dir(file), filepath.Base(file), closure)
	return openRetainedStore(t, root, crossingFamily), captureOptions{outputDir: ".cache/prepared", buildClosures: map[string]string{file: digest(closure)}, moduleCache: t.TempDir(), instrumentSHA: strings.Repeat("a", 64)}
}
func TestCrossingCaptureRequiresAllThreeBuildClosures(t *testing.T) {
	store, opts := crossingPreparationFixture(t)
	if _, _, err := store.prepareSourceState(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	for name := range opts.buildClosures {
		raw := readCaptureFile(t, filepath.Dir(name), filepath.Base(name))
		rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
		for omit := range rows {
			var kept []string
			for i, row := range rows {
				if i != omit {
					kept = append(kept, row)
				}
			}
			incomplete := []byte(strings.Join(kept, "\n") + "\n")
			writeCaptureFile(t, filepath.Dir(name), filepath.Base(name), incomplete)
			opts.buildClosures[name] = digest(incomplete)
			if _, _, err := store.prepareSourceState(t.Context(), opts); err == nil {
				t.Fatalf("omitted command %d accepted", omit)
			}
		}
	}
}
func TestCrossingCaptureAdmitsOnlyBoundedArtifactGroups(t *testing.T) {
	valid := document{}
	for _, group := range []string{"machine", "corpus", "multi", "mapping"} {
		valid[group+"/manifest.json"] = base64.StdEncoding.EncodeToString([]byte("{}\n"))
	}
	if _, err := crossingCollectedArtifacts(valid); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		change func(document)
	}{
		{"missing-group", func(v document) { delete(v, "corpus/manifest.json") }},
		{"traversal", func(v document) { v["machine/../escape"] = v["machine/manifest.json"] }},
		{"unknown-group", func(v document) { v["other/file.json"] = v["machine/manifest.json"] }},
		{"invalid-encoding", func(v document) { v["corpus/manifest.json"] = "!" }},
		{"oversized", func(v document) {
			v["mapping/cases.json"] = base64.StdEncoding.EncodeToString(make([]byte, documentLimit+1))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := maps.Clone(valid)
			test.change(candidate)
			if _, err := crossingCollectedArtifacts(candidate); err == nil {
				t.Fatal("unsafe artifact inventory admitted")
			}
		})
	}
}
func TestCrossingCaptureProofMountIsPrivateAndReadOnly(t *testing.T) {
	cache := t.TempDir()
	if err := os.Mkdir(filepath.Join(cache, "mcrl2"), 0o700); err != nil {
		t.Fatal(err)
	}
	opts := captureOptions{proof: "/tools/proof", proofSHA: strings.Repeat("a", 64), proofCache: cache}
	mounts, err := crossingProofMounts(t.TempDir(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(mounts) != 3 || mounts[0] != readOnlyBindFlag || mounts[1] != filepath.Join(cache, "mcrl2") || mounts[2] != "/bundle/.cache/raes-sdl/tooling/installations/mcrl2" {
		t.Fatal(mounts)
	}
	link := filepath.Join(t.TempDir(), "linked")
	if err = os.Symlink(cache, link); err != nil {
		t.Fatal(err)
	}
	opts.proofCache = link
	if _, err = crossingProofMounts(t.TempDir(), opts); err == nil {
		t.Fatal("linked proof cache admitted")
	}
}
func TestCrossingCapturePreparationAndReplayKeepExactArtifacts(t *testing.T) {
	requireCrossingSandbox(t)
	store, opts := crossingPreparationFixture(t)
	script := crossingProtocolFixture(t)
	opts.instrument = filepath.Join(t.TempDir(), "instrument")
	//nolint:gosec // G306: the private protocol fixture needs owner-only execution.
	if err := os.WriteFile(opts.instrument, script, 0o500); err != nil {
		t.Fatal(err)
	}
	opts.instrumentSHA = digest(script)
	opts.observer, opts.observerSHA = opts.instrument, opts.instrumentSHA
	opts.proof, opts.proofSHA = opts.instrument, opts.instrumentSHA
	opts.proofCache = t.TempDir()
	if err := os.Mkdir(filepath.Join(opts.proofCache, "mcrl2"), 0o700); err != nil {
		t.Fatal(err)
	}
	prepared, err := store.prepareCrossing(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := decodeDocument([]byte(prepared), documentLimit)
	if err != nil {
		t.Fatal(err)
	}
	opts.template = text(fields["template"])
	opts.snapshot = text(fields[snapshotLabel])
	opts.analysis = text(fields[analysisLabel])
	opts.observation = text(fields["observation_run"])
	opts.sourceInventory = text(fields["source_inventory"])
	opts.sourceInventorySHA = text(fields["source_inventory_sha256"])
	opts.artifacts = map[string]string{}
	for _, value := range values(fields["artifact_replacements"]) {
		if err = opts.addArtifact(text(value)); err != nil {
			t.Fatal(err)
		}
	}
	opts.exportDir = filepath.Join(t.TempDir(), "candidate")
	name, err := store.recordCandidate(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	manifest := readCaptureObject(t, opts.exportDir, name)
	if len(values(manifest["artifacts"])) != 4 {
		t.Fatal("artifact inventory lost")
	}
	for _, value := range values(manifest["artifacts"]) {
		row := object(value)
		raw := readCaptureFile(t, opts.exportDir, text(row[pathField]))
		if digest(raw) != row[sha256Field] {
			t.Fatal("candidate artifact pin differs")
		}
	}
	if _, err = store.recordCandidate(t.Context(), opts); err == nil {
		t.Fatal("candidate export replaced existing directory")
	}
	receipt := path.Join(store.family.folder(), "capture-records", text(manifest[revisionKey])+".json")
	if _, err = os.Stat(filepath.Join(opts.exportDir, receipt)); err != nil {
		t.Fatal("independent receipt missing")
	}
}

func requireCrossingSandbox(t *testing.T) {
	t.Helper()
	if err := exec.CommandContext(t.Context(), "/usr/bin/bwrap", "--unshare-net", "--ro-bind", "/usr", "/usr", "--ro-bind-try", "/lib", "/lib", "--ro-bind-try", "/lib64", "/lib64", "/usr/bin/true").Run(); err != nil {
		if os.Getenv("RAES_REQUIRE_GO_CAPTURE_REPLAY") == "1" {
			t.Fatal(err)
		}
		t.Skip("replay sandbox unavailable")
	}
}

func crossingProtocolFixture(t *testing.T) []byte {
	t.Helper()
	report := document{"version": 1, "findings": []any{}, "cases": document{"fixture": document{"verdict": "observed", "validation": "passed", "measures": document{}, "claim_scope": "fixture-only"}}}
	artifacts := document{}
	for _, group := range []string{"machine", "corpus", "multi", "mapping"} {
		artifacts[group+"/manifest.json"] = []byte("{}\n")
	}
	collection, err := json.Marshal(document{"report": report, "artifacts": artifacts})
	if err != nil {
		t.Fatal(err)
	}
	replay, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	// This fixed fixture chooses only between the two declared protocol modes.
	script := []byte("#!/bin/sh\ninput=$(cat)\ncase \"$input\" in *'\"mode\":\"collect\"'*) printf '%s\\n' '" + string(collection) + "';; *) printf '%s\\n' '" + string(replay) + "';; esac\n")
	return script
}

func TestCrossingReplayInputsKeepSourceAndArtifactLimitsSeparate(t *testing.T) {
	root := t.TempDir()
	store := openRetainedStore(t, root, crossingFamily)
	const name = "implementations/go/internal/sdl/authoring/testdata/reference.json"
	data := make([]byte, documentLimit+1)
	writeCaptureFile(t, root, name, data)
	collector := replayInputCollector{store: store, pins: map[string]string{}}
	if err := collector.pin(name); err != nil {
		t.Fatal(err)
	}
	inventory, err := canonical(document{versionField: 1, "files": []any{document{pathField: name, sha256Field: digest(data)}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	writeCaptureFile(t, root, "prepared/inputs.json", inventory)
	pins, err := store.replayInputPins(captureOptions{replayInputs: "prepared/inputs.json", replayInputsSHA: digest(inventory)})
	if err != nil {
		t.Fatal(err)
	}
	export, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = export.Close() }()
	files, err := copyPinnedFiles(export, pins, store.captureFileReader(nil))
	if err != nil || len(files) != 1 || files[0].SHA256 != digest(data) {
		t.Fatalf("source replay/export failed: %v", err)
	}
	legacy := openRetainedStore(t, root, testFormalFamily)
	if _, err = legacy.captureFileReader(nil)(name); err == nil {
		t.Fatal("legacy document limit changed")
	}
	artifact := store.family.folder() + "/artifacts/oversized.json"
	writeCaptureFile(t, root, artifact, data)
	if _, err = store.captureFileReader(nil)(artifact); err == nil {
		t.Fatal("crossing artifact limit changed")
	}
	writeCaptureFile(t, root, name, make([]byte, (16<<20)+1))
	if err = collector.pin(name); err == nil {
		t.Fatal("oversized source accepted by inventory")
	}
	if _, err = store.captureFileReader(nil)(name); err == nil {
		t.Fatal("oversized source accepted by export")
	}
}

func TestCrossingCompiledProjectSourcesUseTheSourceFileBound(t *testing.T) {
	store, opts := crossingPreparationFixture(t)
	const relative = "implementations/go/internal/runtime/cmd/crossingobserve/reference.json"
	writeCaptureFile(t, store.root, relative, make([]byte, documentLimit+1))
	for name := range opts.buildClosures {
		raw := readCaptureFile(t, filepath.Dir(name), filepath.Base(name))
		var closure []byte
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		for decoder.More() {
			var row buildPackage
			if err := decoder.Decode(&row); err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(row.ImportPath, "/crossingobserve") {
				row.EmbedFiles = []string{"reference.json"}
			}
			encoded, err := json.Marshal(row)
			if err != nil {
				t.Fatal(err)
			}
			closure = append(append(closure, encoded...), '\n')
		}
		writeCaptureFile(t, filepath.Dir(name), filepath.Base(name), closure)
		opts.buildClosures[name] = digest(closure)
	}
	captureGit(t, store.root, "add", ".")
	captureGit(t, store.root, "commit", "--quiet", "-m", "Bind large compiled source fixture")
	state, inventory, err := store.prepareSourceState(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.checkSourceInventory(t.Context(), inventory, state, opts.instrumentSHA, opts.moduleCache, true); err != nil {
		t.Fatal(err)
	}
}

func TestCrossingCompiledModuleSourcesKeepArchiveAuthentication(t *testing.T) {
	store := openRetainedStore(t, t.TempDir(), crossingFamily)
	cacheRoot := t.TempDir()
	data := make([]byte, documentLimit+1)
	checksum := crossingSourceModuleArchive(t, cacheRoot, data)
	const moduleName = "example.org/large"
	const version = "v1.0.0"
	directory := filepath.Join(cacheRoot, moduleName+"@"+version)
	writeCaptureFile(t, directory, "input.go", data)
	builder := nativeBuildInputs{store: store, opts: captureOptions{moduleCache: cacheRoot}, modules: map[[4]string]document{}}
	module := buildModule{Path: moduleName, Version: version, Sum: checksum, Dir: directory}
	if err := builder.moduleInput(&module, filepath.Join(directory, "input.go")); err != nil {
		t.Fatal(err)
	}
	offline := openRetainedStore(t, cacheRoot, crossingFamily)
	row := builder.modules[[4]string{moduleName, version, checksum, "input.go"}]
	rows := []any{row}
	locks := map[[3]string]bool{{moduleName, version, checksum}: true}
	if _, err := offline.readModuleSources(locks, rows, sourceLimit); err != nil {
		t.Fatal(err)
	}
	legacy := openRetainedStore(t, cacheRoot, testFormalFamily)
	if _, err := legacy.readModuleSources(locks, rows, sourceLimit); err == nil {
		t.Fatal("legacy source limit changed")
	}
	changed := make([]byte, len(data)+1)
	copy(changed, data)
	changed[len(data)] = 'x'
	writeCaptureFile(t, directory, "input.go", changed)
	row[sha256Field] = digest(changed)
	if _, err := offline.readModuleSources(locks, rows, sourceLimit); err == nil {
		t.Fatal("altered module bytes bypassed archive authentication")
	}
}

func crossingSourceModuleArchive(t *testing.T, root string, data []byte) string {
	t.Helper()
	file := filepath.Join(root, "cache/download/example.org/large/@v/v1.0.0.zip")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	output, err := os.Create(file) // #nosec G304 -- A fixed private fixture path.
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(output)
	for name, raw := range map[string][]byte{"go.mod": []byte("module example.org/large\n"), "input.go": data} {
		entry, entryErr := writer.Create("example.org/large@v1.0.0/" + name)
		if entryErr != nil {
			t.Fatal(entryErr)
		}
		if _, entryErr = entry.Write(raw); entryErr != nil {
			t.Fatal(entryErr)
		}
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err = output.Close(); err != nil {
		t.Fatal(err)
	}
	checksum, err := dirhash.HashZip(file, dirhash.Hash1)
	if err != nil {
		t.Fatal(err)
	}
	return checksum
}
