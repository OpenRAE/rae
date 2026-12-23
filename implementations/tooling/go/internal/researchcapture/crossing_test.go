package researchcapture

import (
	"bytes"
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

func TestCrossingFixedComparisonPlan(t *testing.T) {
	jobs := crossingComparisons(false)
	if len(jobs) != 46 || len(crossingComparisons(true)) != 47 {
		t.Fatal("wrong comparison budget")
	}
	seen := map[string]bool{}
	for _, j := range jobs {
		if seen[j.id] || !safePath(j.left) || !safePath(j.right) {
			t.Fatal("invalid fixed comparison")
		}
		seen[j.id] = true
	}
	if !seen["baseline"] || !seen["weak-choice.dpbranching-bisim"] || !seen["hidden-divergence.isolated"] {
		t.Fatal("missing fixed negative control")
	}
}

func TestCrossingRefusesSubstitutedAndUnsafeOutputs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "artifact"), []byte("checked"), 0600); err != nil {
		t.Fatal(err)
	}
	report := document{"version": 1, "files": document{"artifact": "sha256:" + digest([]byte("wrong"))}}
	if _, err := readCrossingStage(dir, report, 2<<20, 8<<20); err == nil {
		t.Fatal("accepted substituted output")
	}
	report["files"] = document{"../escape": "sha256:" + digest([]byte("checked"))}
	if _, err := readCrossingStage(dir, report, 2<<20, 8<<20); err == nil {
		t.Fatal("accepted output traversal")
	}
	report["files"] = document{"artifact": "sha256:" + digest([]byte("checked"))}
	files, err := readCrossingStage(dir, report, 2<<20, 8<<20)
	if err != nil || !bytes.Equal(files["artifact"], []byte("checked")) {
		t.Fatal("valid handoff refused", err)
	}
}

func TestCrossingCommandRequiresIndependentBuildAndToolPins(t *testing.T) {
	var out, diagnostic bytes.Buffer
	status := Run(context.Background(), []string{"--repo-root", t.TempDir(), "crossing"}, &out, &diagnostic)
	if status == 0 {
		t.Fatal("admitted unbound crossing execution")
	}
	root := t.TempDir()
	closure := []byte(`{"RAESBuildInputs":{"repository":"foreign/runtime"}}`)
	writeCaptureFile(t, root, "closure.json", closure)
	coverage := filepath.Join(root, "coverage")
	args := []string{"--repo-root", root, "crossing", "--model-tool", "/model", "--model-tool-sha256", strings.Repeat("a", 64),
		"--validation-tool", "/validator", "--validation-tool-sha256", strings.Repeat("b", 64),
		"--proof-tool", "/proof", "--proof-tool-sha256", strings.Repeat("c", 64),
		"--module-cache", "/modules", "--export-dir", filepath.Join(root, "export"), "--mcrl2-archive", "/archive",
		"--build-closure", filepath.Join(root, "closure.json") + "=" + digest(closure), "--coverage-dir", coverage}
	for range 2 {
		out.Reset()
		diagnostic.Reset()
		if Run(t.Context(), args, &out, &diagnostic) == 0 || out.Len() != 0 {
			t.Fatal("foreign build produced crossing evidence")
		}
		if _, err := os.Stat(coverage); !os.IsNotExist(err) {
			t.Fatal("foreign build reserved an output before source admission", err)
		}
	}
}

func TestCrossingNativeObservationPinsAreAllRequired(t *testing.T) {
	base := []string{"--model-tool", "/model", "--model-tool-sha256", strings.Repeat("a", 64), "--validation-tool", "/validator", "--validation-tool-sha256", strings.Repeat("b", 64), "--proof-tool", "/proof", "--proof-tool-sha256", strings.Repeat("c", 64), "--export-dir", "/new", "--mcrl2-archive", "/archive", "--module-cache", "/modules", "--build-closure", "/closure=" + strings.Repeat("d", 64)}
	valid := append(slices.Clone(base), "--runtime-observer", "/observer", "--runtime-observer-sha256", strings.Repeat("e", 64), "--observations", "implementations/go/runtime/control/testdata/crossing-observations.json", "--observations-sha256", strings.Repeat("f", 64))
	if _, err := parseCrossing(valid); err != nil {
		t.Fatal("valid native handoff refused", err)
	}
	if _, err := parseCrossing(valid[:len(valid)-2]); err == nil {
		t.Fatal("unbound observation admitted")
	}
}

func TestCrossingStageEnforcesSeparateByteBudgets(t *testing.T) {
	dir := t.TempDir()
	raw := []byte("checked")
	if err := os.WriteFile(filepath.Join(dir, "artifact"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	report := document{"version": 1, "files": document{"artifact": "sha256:" + digest(raw)}}
	for _, bounds := range [][2]int{{len(raw) - 1, len(raw)}, {len(raw), len(raw) - 1}} {
		if _, err := readCrossingStage(dir, report, bounds[0], bounds[1]); err == nil {
			t.Fatal("stage byte budget was ignored")
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "unlisted"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCrossingStage(dir, report, len(raw), len(raw)); err == nil {
		t.Fatal("unlisted output admitted")
	}
}

func TestCrossingCandidateIsImmutableAndCancelledRunsPublishNothing(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "candidate")
	opts := crossingOptions{export: destination}
	inputs := map[string][]byte{"abstract.aut": []byte("original")}
	comparisons := map[string][]byte{"comparison-baseline.json": []byte("raw decision")}
	admitted := map[string][]byte{"machine/result.json": []byte("admitted result")}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	state := document{"base_revision": strings.Repeat("a", 40)}
	pins := map[string]string{"contracts/policy.json": strings.Repeat("b", 64)}
	if _, err := exportCrossing(ctx, opts, crossingCapture{inputs: inputs, comparisons: comparisons, admitted: admitted, state: state, inventory: document{}, generation: document{}, admission: document{}, pins: pins}); err == nil {
		t.Fatal("cancelled candidate published")
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatal("partial candidate escaped")
	}
	result, exportErr := exportCrossing(t.Context(), opts, crossingCapture{inputs: inputs, comparisons: comparisons, admitted: admitted, state: state, inventory: document{}, generation: document{}, admission: document{}, pins: pins})
	if exportErr != nil {
		t.Fatal(exportErr)
	}
	report, decodeErr := decodeDocument([]byte(result), documentLimit)
	if decodeErr != nil {
		t.Fatal(decodeErr)
	}
	capture := text(report[pathField])
	if filepath.Base(capture) != "capture-"+text(report["identity"]) {
		t.Fatal("capture path is not content addressed")
	}
	for name, want := range map[string]string{"comparisons/comparison-baseline.json": "raw decision", "machine/result.json": "admitted result"} {
		// #nosec G304 G703 -- The closed map names are fixture paths under the private candidate.
		actual, readErr := fs.ReadFile(os.DirFS(capture), name)
		if readErr != nil || string(actual) != want {
			t.Fatal("stage output moved or changed during export", name, readErr)
		}
	}
	inputs["abstract.aut"] = []byte("replacement")
	if _, err := exportCrossing(t.Context(), opts, crossingCapture{inputs: inputs, comparisons: comparisons, admitted: admitted, state: state, inventory: document{}, generation: document{}, admission: document{}, pins: pins}); err == nil {
		t.Fatal("overwrote an immutable candidate")
	}
	// #nosec G304 -- destination is the private directory constructed by this test.
	raw, err := fs.ReadFile(os.DirFS(capture), "inputs/abstract.aut")
	if err != nil || string(raw) != "original" {
		t.Fatal("retained candidate changed", err)
	}
	// #nosec G304 -- destination is the private directory constructed by this test.
	run, err := fs.ReadFile(os.DirFS(capture), "run.json")
	if digest(run) != text(report["identity"]) {
		t.Fatal("capture name does not bind its exact run manifest")
	}
	if err != nil || !bytes.Contains(run, []byte(pins["contracts/policy.json"])) {
		t.Fatal("authority input identity missing", err)
	}
}

func TestCrossingCoverageDoesNotChangeTheReadOnlyInputBoundary(t *testing.T) {
	args := crossingSandbox("/source", "/tool", "/input", "/output", "/coverage-output")
	joined := strings.Join(args, "\n")
	for _, expected := range []string{"--clearenv", "--ro-bind\n/input\n/inputs", "--bind\n/coverage-output\n/coverage", "--setenv\nGOCOVERDIR\n/coverage", "--unshare-net"} {
		if !strings.Contains(joined, expected) {
			t.Fatal("missing fixed sandbox boundary", expected)
		}
	}
}

func TestCrossingBuildApprovalRefusesReboundAndUnpinnedSources(t *testing.T) {
	name := "implementations/tooling/go/cmd/crossingcheck/main.go"
	oldPin, newPin := strings.Repeat("a", 64), strings.Repeat("b", 64)
	pins := map[string]string{}
	raw := []byte(`{"RAESProjectPins":{"` + name + `":"` + oldPin + `"}}`)
	if err := crossingClosurePins(t.Context(), raw, pins); err != nil {
		t.Fatal(err)
	}
	inventory := document{"project_files": []any{document{"path": name, "sha256": oldPin}}}
	if err := crossingCheckProjectPins(inventory, pins); err != nil {
		t.Fatal("approved source refused", err)
	}
	inventory["project_files"] = []any{document{"path": name, "sha256": newPin}}
	if crossingCheckProjectPins(inventory, pins) == nil {
		t.Fatal("a rebound source described a different executing program")
	}
	if crossingCheckProjectPins(inventory, map[string]string{}) == nil {
		t.Fatal("a name-only build inventory certified source bytes")
	}
	t.Run("duplicate source rows", func(t *testing.T) {
		checkCrossingDuplicateSourceRows(t, name, oldPin, newPin)
	})
	t.Run("foreign compiler source", checkCrossingForeignCompilerSource)
	t.Run("foreign executable sources", checkCrossingForeignExecutableSources)
	t.Run("SDL executable sources", checkCrossingSDLExecutableSources)
	t.Run("foreign build closures", checkCrossingForeignBuildClosures)
}

func TestCrossingProofFailureAndMalformedOutputPublishNoComparison(t *testing.T) {
	root := t.TempDir()
	job := crossingComparisons(false)[0]
	for _, program := range []string{"/usr/bin/false", "/usr/bin/true"} {
		if _, err := crossingCompare(t.Context(), root, program, root, job); err == nil {
			t.Fatal("failed or malformed native output became a decision")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := crossingProofCommand(ctx, "/usr/bin/true", nil); err == nil {
		t.Fatal("cancelled comparison continued")
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 0 {
		t.Fatal("failed comparison published partial evidence", err)
	}
}

func TestCrossingCompilerRecordsMustAgree(t *testing.T) {
	first, err := crossingClosureBuildRecord(t.Context(), []byte(`{"RAESBuildInputs":{"compiler":"approved"}} {"Standard":true}`), nil)
	if err != nil || first["compiler"] != "approved" {
		t.Fatal("approved compiler record refused", err)
	}
	if _, err = crossingClosureBuildRecord(t.Context(), []byte(`{"RAESBuildInputs":{"compiler":"different"}}`), first); err == nil {
		t.Fatal("conflicting compiler identities admitted")
	}
}

func TestCrossingObservationReplayCannotRenewRuntimeExecution(t *testing.T) {
	opts := crossingOptions{observerSHA: strings.Repeat("a", 64)}
	fresh := crossingObservationOrigin(opts)
	if fresh["producer_sha256"] != opts.observerSHA {
		t.Fatal("native producer identity missing")
	}
	if fresh["current_runtime_execution"] != false {
		t.Fatal("an observer digest without a source identity claimed current execution")
	}
	opts.observerIdentity = document{"source": document{repositoryField: referenceRepo, revisionKey: strings.Repeat("b", 40),
		"executable_sha256": opts.observerSHA, "build_closure_sha256": []string{strings.Repeat("c", 64)}}}
	fresh = crossingObservationOrigin(opts)
	if fresh["current_runtime_execution"] != true || !equalCaptureJSON(fresh["build_identity"], opts.observerIdentity) {
		t.Fatal("native recording lost its admitted runtime source identity")
	}
	opts.observations = "implementations/go/internal/runtime/crossingobserve/testdata/old.json"
	replay := crossingObservationOrigin(opts)
	if replay["current_runtime_execution"] != false || replay["mode"] != "validation-replay" || replay["original_producer_identity"] != "not-established" || replay["build_identity"] != nil {
		t.Fatal("retained inputs became a current runtime recording")
	}
}

func TestCrossingMappingReusesTheStagedObserver(t *testing.T) {
	stage := t.TempDir()
	fixture := filepath.Join(t.TempDir(), "approved-tool")
	raw := []byte("synthetic staged program")
	if err := os.WriteFile(fixture, raw, 0500); err != nil { // #nosec G306 -- The private fixture needs owner execute permission to test approved executable staging.
		t.Fatal(err)
	}
	sha := digest(raw)
	opts := crossingOptions{model: fixture, modelSHA: sha, validator: fixture, validatorSHA: sha, proof: fixture, proofSHA: sha, observer: fixture, observerSHA: sha}
	executables, err := stageCrossingExecutables(stage, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(fixture); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	// Cancellation stops execution at the sandbox boundary. The original source
	// has gone, so mapping must consume the already approved staged executable.
	_, _, err = (evidenceStore{}).crossingMapping(ctx, stage, t.TempDir(), executables[observerRole], executables[crossingValidationRole], opts)
	if err == nil || !strings.Contains(err.Error(), "research replay instrument could not start") {
		t.Fatal("staging-to-mapping handoff failed before execution", err)
	}
}

func checkCrossingDuplicateSourceRows(t *testing.T, name, oldPin, newPin string) {
	t.Helper()
	row := document{pathField: name, sha256Field: oldPin}
	inventory := document{"project_files": []any{row, row}}
	if crossingCheckProjectPins(inventory, map[string]string{name: oldPin, "implementations/go/other.go": newPin}) == nil {
		t.Fatal("a duplicate source row hid a missing build input")
	}
}

func checkCrossingForeignCompilerSource(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	raw := []byte(`{"RAESBuildInputs":{"repository":"OpenRAE/runtime","revision":"` + strings.Repeat("a", 40) + `"}}`)
	writeCaptureFile(t, root, "closure.json", raw)
	opts := crossingOptions{source: captureOptions{buildClosures: map[string]string{filepath.Join(root, "closure.json"): digest(raw)}}}
	if _, err := crossingBuildIdentities(t.Context(), nil, document{"base_revision": strings.Repeat("a", 40)}, opts); err == nil {
		t.Fatal("a runtime build closure was accepted as the SDL compiler source")
	}
}

func checkCrossingForeignExecutableSources(t *testing.T) {
	t.Helper()
	const module = "github.com/OpenRAE/rae/implementations/go"
	revision := strings.Repeat("d", 40)
	source := document{repositoryField: referenceRepo, revisionKey: revision,
		"executable_sha256": strings.Repeat("e", 64), "build_closure_sha256": []string{strings.Repeat("f", 64)}}
	info := debug.BuildInfo{GoVersion: "go1.27.5", Path: module + "/internal/runtime/crossingobserve",
		Main:     debug.Module{Path: module},
		Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: revision}, {Key: "GOOS", Value: "linux"}, {Key: "GOARCH", Value: "amd64"}}}
	if _, err := crossingExecutableBuild(&info, observerRole, source); err != nil {
		t.Fatal("local observer refused", err)
	}
	for field, value := range map[string]string{repositoryField: "OpenRAE/runtime", revisionKey: "foreign", "executable_sha256": "foreign", "build_closure_sha256": "foreign"} {
		changed := document{}
		maps.Copy(changed, source)
		changed[field] = value
		if _, err := crossingExecutableBuild(&info, observerRole, changed); err == nil {
			t.Fatal("foreign executable source admitted", field)
		}
	}
	for _, foreign := range []string{"github.com/OpenRAE/runtime/implementations/go", "example.org/runtime"} {
		changed := info
		changed.Path = foreign + "/internal/runtime/crossingobserve"
		if _, err := crossingExecutableBuild(&changed, observerRole, source); err == nil {
			t.Fatal("foreign observer command admitted")
		}
		changed.Main.Path = foreign
		if _, err := crossingExecutableBuild(&changed, observerRole, source); err == nil {
			t.Fatal("foreign main module admitted")
		}
	}
}

func checkCrossingSDLExecutableSources(t *testing.T) {
	t.Helper()
	revision := strings.Repeat("a", 40)
	source := document{repositoryField: "OpenRAE/sdl", revisionKey: revision,
		"executable_sha256": strings.Repeat("b", 64), "build_closure_sha256": []string{strings.Repeat("c", 64)}}
	for role, command := range map[string]string{crossingCoordinatorRole: "researchcapture", crossingModelRole: "crossingcheck", crossingValidationRole: "crossingcheck", crossingProofRole: "prooftool", observerRole: ""} {
		module := "github.com/OpenRAE/rae/implementations/tooling/go"
		path := module + "/cmd/" + command
		if role == observerRole {
			module = "github.com/OpenRAE/rae/implementations/go"
			path = module + "/internal/runtime/crossingobserve"
		}
		info := debug.BuildInfo{GoVersion: "go1.27.5", Path: path, Main: debug.Module{Path: module},
			Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: revision}, {Key: "GOOS", Value: "linux"}, {Key: "GOARCH", Value: "amd64"}}}
		if _, err := crossingExecutableBuild(&info, role, source); err != nil {
			t.Fatal("combined SDL executable refused", role, err)
		}
	}
}

// Every supplied closure must name this repository. No second build source exists.
func checkCrossingForeignBuildClosures(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	revision, proofSHA, observerSHA := strings.Repeat("a", 40), strings.Repeat("c", 64), strings.Repeat("d", 64)
	closure := func(name string, row document) (string, string) {
		raw, err := canonical(row, false)
		if err != nil {
			t.Fatal(err)
		}
		writeCaptureFile(t, root, name, raw)
		return filepath.Join(root, name), digest(raw)
	}
	record := func(repository, binary string) document {
		return document{repositoryField: repository, revisionKey: revision, "binary_sha256": binary, "go_version": "go1.27.5",
			"go_archive_sha256": strings.Repeat("e", 64), "build_configuration": []any{"-mod=readonly", "-trimpath"}}
	}
	// This observer build has complete pins and the approved compiler. Only its repository is foreign.
	observer := func(repository, module string) document {
		pins, inputs := document{}, []any{}
		for _, name := range []string{"implementations/go/go.mod", goSourceSumFile, "implementations/go/internal/runtime/crossingobserve/main.go"} {
			pins[name] = strings.Repeat("f", 64)
			inputs = append(inputs, document{repositoryField: repository, revisionKey: revision, pathField: name, sha256Field: pins[name]})
		}
		inputsRecord := record(repository, observerSHA)
		inputsRecord["checkout_inputs"], inputsRecord["build_sources"] = inputs[:2], inputs[2:]
		return document{"ImportPath": module + "/internal/runtime/crossingobserve", "Dir": "/runtime/internal/runtime/crossingobserve", "GoFiles": []any{"main.go"},
			"Module":          document{"Main": true, "Path": module, "Dir": "/runtime"},
			"RAESProjectPins": pins, "RAESBuildInputs": inputsRecord}
	}
	local, localSHA := closure("sdl.json", document{"RAESBuildInputs": record(referenceRepo, proofSHA)})
	for _, tc := range []struct {
		name  string
		other document
		valid bool
	}{
		{"same source", document{"RAESBuildInputs": record(referenceRepo, proofSHA)}, true},
		{"reference runtime", observer("OpenRAE/runtime", "github.com/OpenRAE/runtime/implementations/go"), false},
		{"other runtime", observer("example/runtime", "example.org/runtime"), false},
		{"absent record", document{"ImportPath": "example.org/runtime"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			other, otherSHA := closure("other.json", tc.other)
			opts := crossingOptions{proofSHA: proofSHA, observer: "/observer", observerSHA: observerSHA,
				source: captureOptions{buildClosures: map[string]string{local: localSHA, other: otherSHA}}}
			got, err := crossingBuildIdentities(t.Context(), nil, document{"base_revision": revision}, opts)
			if (err == nil) != tc.valid {
				t.Fatalf("build closures: %v, want valid=%t", err, tc.valid)
			}
			if tc.valid && object(got["approved_compiler_inputs"])[revisionKey] != revision {
				t.Fatal("the source identity was lost")
			}
		})
	}
	if _, err := crossingBuildIdentities(t.Context(), nil, document{"base_revision": revision}, crossingOptions{proofSHA: proofSHA}); err == nil {
		t.Fatal("an absent build closure was accepted")
	}
}
