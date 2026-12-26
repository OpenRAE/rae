package researchcapture

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"testing"
)

const fixtureSource = "implementations/go/fixture.txt"
const fixtureGoSum = "implementations/go/go.sum"
const fixtureModuleFile = "example.org/!example@v1.2.3/input.txt"

func TestGoCaptureRecordAndReplay(t *testing.T) {
	t.Parallel()

	if err := exec.CommandContext(t.Context(), "/usr/bin/bwrap", "--unshare-net", "--ro-bind", "/usr", "/usr",
		"--ro-bind-try", "/lib", "/lib", "--ro-bind-try", "/lib64", "/lib64", "/usr/bin/true").Run(); err != nil {
		if os.Getenv("RAES_REQUIRE_GO_CAPTURE_REPLAY") == "1" {
			t.Fatalf("the required capture replay sandbox is unavailable: %v", err)
		}
		t.Skip("the capture replay sandbox is unavailable")
	}
	for _, spec := range []struct{ family, bundle string }{
		{testFormalFamily, testFormalBundle}, {testCoverageFamily, testCoverageBundle},
	} {
		t.Run(spec.family, func(t *testing.T) {
			runGoCaptureFixture(t, spec.family, spec.bundle)
		})
	}
}

func TestGoCaptureRequiresApprovedSourceClosure(t *testing.T) {
	t.Parallel()

	root, _ := newCaptureTestRoot(t, testFormalFamily)
	template := path.Join("docs/research", testFormalFamily, testFormalBundle)
	files := prepareGoCaptureFixture(t, root, testFormalFamily, template, testFileDigest([]byte("producer")), []any{})
	args := []string{"record", testFormalFamily, "--template", template, "--snapshot", files.snapshot,
		"--analysis", files.analysis, "--observation-run", files.run, "--source-inventory", files.inventory,
		"--module-cache", files.moduleCache, "--source-inventory-sha256", files.inventorySHA}
	expectRefusal := func(want string, options ...string) {
		t.Helper()
		if got := captureRefused(t, root, options...); got != want {
			t.Fatalf("record refusal = %q; want %q", got, want)
		}
	}
	expectRefusal("Go capture requires the approved source inventory and digest", args[:len(args)-2]...)

	moduleBytes := readCaptureFile(t, files.moduleCache, fixtureModuleFile)
	writeCaptureFile(t, files.moduleCache, fixtureModuleFile, []byte("changed module\n"))
	expectRefusal("Go module source differs from the approved bytes or exceeds the source budget", args...)
	writeCaptureFile(t, files.moduleCache, fixtureModuleFile, moduleBytes)
	addedModuleFile := path.Join(path.Dir(fixtureModuleFile), "unlisted.txt")
	writeCaptureFile(t, files.moduleCache, addedModuleFile, []byte("extra module data\n"))
	expectRefusal("Go module cache differs from its approved Go checksum", args...)
	if err := os.Remove(filepath.Join(files.moduleCache, addedModuleFile)); err != nil {
		t.Fatal(err)
	}

	snapshotBytes := readCaptureFile(t, root, files.snapshot)
	runBytes := readCaptureFile(t, root, files.run)
	inventoryBytes := readCaptureFile(t, root, files.inventory)
	snapshot := readCaptureObject(t, root, files.snapshot)
	state := object(snapshot["source_state"])
	state["sources"] = values(state["sources"])[1:]
	inventory := readCaptureObject(t, root, files.inventory)
	moduleRow := object(values(inventory["module_sources"])[0])
	project := [][3]string{{referenceRepo, fixtureGoSum, testFileDigest(readCaptureFile(t, root, fixtureGoSum))}}
	modules := [][5]string{{text(moduleRow["module"]), text(moduleRow["version"]), text(moduleRow["checksum"]),
		text(moduleRow["path"]), text(moduleRow["sha256"])}}
	state["implementation_digest"] = testFileDigest(mustFixtureJSON(t, [2]any{project, modules}))
	updatedSnapshot := mustFixtureJSON(t, snapshot)
	run := readCaptureObject(t, root, files.run)
	run["source_state_sha256"] = testFileDigest(mustFixtureJSON(t, state))
	run["snapshot_sha256"] = testFileDigest(updatedSnapshot)
	writeCaptureFile(t, root, files.snapshot, updatedSnapshot)
	writeCaptureFile(t, root, files.run, mustFixtureJSON(t, run))
	expectRefusal("Go source inventory does not bind the producer and complete source state", args...)

	inventory["source_state_sha256"] = run["source_state_sha256"]
	inventory["project_files"] = values(inventory["project_files"])[1:]
	unapproved := mustFixtureJSON(t, inventory)
	run["source_inventory_sha256"] = testFileDigest(unapproved)
	writeCaptureFile(t, root, files.inventory, unapproved)
	writeCaptureFile(t, root, files.run, mustFixtureJSON(t, run))
	expectRefusal("Go capture requires the approved source inventory and digest", args...)

	writeCaptureFile(t, root, files.snapshot, snapshotBytes)
	writeCaptureFile(t, root, files.run, runBytes)
	writeCaptureFile(t, root, files.inventory, inventoryBytes)
	captureSuccess(t, root, args...)
}

func runGoCaptureFixture(t *testing.T, name, bundle string) {
	t.Helper()
	root, _ := newCaptureTestRoot(t, name)
	producer, producerSHA := fixtureInstrument(t)
	template := path.Join("docs/research", name, bundle)
	findings := []any{
		document{"rule_id": "fixture-missing-join", "path": "fixture/input.json", "message": "A join is missing."},
		document{"rule_id": "fixture-stale-pin", "path": "fixture/source.json", "message": "The pin is stale."},
	}
	files := prepareGoCaptureFixture(t, root, name, template, producerSHA, findings)
	export := filepath.Join(t.TempDir(), "candidate")
	record := files.args("record", name, template)
	candidate := append(files.args("candidate", name, template), "--instrument", producer, "--instrument-sha256", producerSHA, "--export-dir", export)
	target := checkCandidateRetry(t, root, files, candidate, export)
	if recorded := captureSuccess(t, root, record...); recorded != target {
		t.Fatalf("candidate exported %q; record retained %q", target, recorded)
	}
	checkCandidateExport(t, root, export, target)
	options := []string{"--source-profile", goProfile, "--source-inventory-sha256", files.inventorySHA,
		"--module-cache", files.moduleCache, "--instrument", producer, "--instrument-sha256", producerSHA}
	replay := append([]string{"replay", name}, options...)
	var result map[string]any
	if err := json.Unmarshal([]byte(captureSuccess(t, root, replay...)), &result); err != nil || len(object(result["cases"])) != 1 ||
		!equalCaptureJSON(result["findings"], findings) {
		t.Fatalf("expected one live fixture case and the exact ordered findings: %v: %v", result, err)
	}
	checkRecordedSourceReplay(t, root, name, replay, result)

	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record Go fixture capture")
	publish := append([]string{"publish", name}, options...)
	if message := captureRefused(t, root, publish...); message != "Go publication requires passing source-bound validation" {
		t.Fatalf("publication of findings was refused for the wrong reason: %q", message)
	}
	recordFixtureValidation(t, root, files, record, "2026-03-02T00:00:00Z", "failed")
	if message := captureRefused(t, root, publish...); message != "Go publication requires passing source-bound validation" {
		t.Fatalf("publication of a failed case was refused for the wrong reason: %q", message)
	}
	target = recordFixtureValidation(t, root, files, record, "2026-03-03T00:00:00Z", "passed")
	receipt := captureSuccess(t, root, publish...)
	if got := readCaptureObject(t, root, receipt)["capture_path"]; got != target {
		t.Fatalf("publication selected %q, want %q", got, target)
	}
	checkPublicationBoundary(t, root, publish, receipt, func() {
		recordFixtureValidation(t, root, files, record, "2026-03-03T00:00:00Z", "failed")
	})
}

// checkPublicationBoundary requires publication from a clean dev checkout that
// still has the observed source, and one latest observation.
func checkPublicationBoundary(t *testing.T, root string, publish []string, receipt string, recordSameInstant func()) {
	t.Helper()
	refuse := func(want string) {
		t.Helper()
		if message := captureRefused(t, root, publish...); message != want {
			t.Fatalf("publication was refused for the wrong reason: %q; want %q", message, want)
		}
	}
	refuse("publication requires a clean integrated checkout")
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Retain the fixture receipt")
	const branchRefusal = "numbered evidence publication is allowed only on the dev integration branch"
	captureGit(t, root, "checkout", "--quiet", "-b", "feature")
	refuse(branchRefusal)
	captureGit(t, root, "checkout", "--quiet", "--detach")
	refuse(branchRefusal)
	captureGit(t, root, "checkout", "--quiet", "dev")
	before := readCaptureFile(t, root, receipt)
	if got := captureSuccess(t, root, publish...); got != receipt || !bytes.Equal(before, readCaptureFile(t, root, receipt)) {
		t.Fatalf("a retry published %q; want the unchanged %q", got, receipt)
	}
	source := readCaptureFile(t, root, fixtureSource)
	writeCaptureFile(t, root, fixtureSource, []byte("changed\n"))
	captureGit(t, root, "commit", "--quiet", "--all", "-m", "Change the observed source")
	refuse("no current research capture binds the live implementation source")
	writeCaptureFile(t, root, fixtureSource, source)
	captureGit(t, root, "commit", "--quiet", "--all", "-m", "Restore the observed source")
	recordSameInstant()
	refuse("current research capture is ambiguous")
}

func checkRecordedSourceReplay(t *testing.T, root, name string, replay []string, original document) {
	t.Helper()
	writeCaptureFile(t, root, fixtureSource, []byte("different\n"))
	defer writeCaptureFile(t, root, fixtureSource, []byte("observed\n"))
	if name == testCoverageFamily {
		if message := captureRefused(t, root, replay...); message != "Go source inventory differs from the checkout" {
			t.Fatalf("modified source was refused for the wrong reason: %q", message)
		}
		return
	}
	got := captureSuccess(t, root, replay...)
	actual, err := decodeDocument([]byte(got), documentLimit)
	if err != nil || !equalCaptureJSON(actual, original) {
		t.Fatalf("recorded replay did not use the committed source: %s: %v", got, err)
	}
}

func checkCandidateRetry(t *testing.T, root string, files fixtureInputs, candidate []string, destination string) string {
	t.Helper()
	runBytes := readCaptureFile(t, root, files.run)
	run := readCaptureObject(t, root, files.run)
	reversed := values(object(run["replay"])["findings"])
	slices.Reverse(reversed)
	writeCaptureFile(t, root, files.run, mustFixtureJSON(t, run))
	assertReplayMismatch(t, root, candidate)
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("changed replay produced a candidate export or a stat error: %v", err)
	}
	writeCaptureFile(t, root, files.run, runBytes)
	if err := os.Mkdir(destination, 0o700); err != nil {
		t.Fatal(err)
	}
	if message := captureRefused(t, root, candidate...); message != "candidate export directory could not be published" {
		t.Fatalf("existing destination was refused for the wrong reason: %q", message)
	}
	if err := os.Remove(destination); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(destination))
	if err != nil || len(entries) != 0 {
		t.Fatalf("candidate failure left a partial export: %v: %v", entries, err)
	}
	target := captureSuccess(t, root, candidate...)
	if changed := captureGit(t, root, "status", "--porcelain", "--", "docs/research"); changed != "" {
		t.Fatalf("candidate modified the active research index: %s", changed)
	}
	return target
}

func recordFixtureValidation(t *testing.T, root string, files fixtureInputs, record []string, collected, validation string) string {
	t.Helper()
	updateFixtureValidation(t, root, files, collected, validation)
	target := captureSuccess(t, root, record...)
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record a Go fixture capture")
	return target
}

func updateFixtureValidation(t *testing.T, root string, files fixtureInputs, collected, validation string) {
	t.Helper()
	snapshot := readCaptureObject(t, root, files.snapshot)
	snapshot["captured_at"] = collected
	snapshotBytes := mustFixtureJSON(t, snapshot)
	run := readCaptureObject(t, root, files.run)
	run["collected_at"] = collected
	run["snapshot_sha256"] = testFileDigest(snapshotBytes)
	object(run["replay"])["findings"] = []any{}
	object(object(object(run["replay"])["cases"])["fixture"])["validation"] = validation
	writeCaptureFile(t, root, files.snapshot, snapshotBytes)
	writeCaptureFile(t, root, files.run, mustFixtureJSON(t, run))
}

func TestPrepareGoCaptureActionFixture(t *testing.T) {
	destination := os.Getenv("RAES_CAPTURE_ACTION_FIXTURE")
	if !filepath.IsAbs(destination) {
		t.Skip("the hosted action supplies a fixture destination")
	}
	if err := os.Mkdir(destination, 0o700); err != nil { // #nosec G703 -- The workflow supplies a new runner-owned fixture destination.
		t.Fatal(err)
	}
	root, _ := newCaptureTestRoot(t, testCoverageFamily)
	producer, sha := fixtureInstrument(t)
	template := path.Join(testCoverageFolder, testCoverageBundle)
	files := prepareGoCaptureFixture(t, root, testCoverageFamily, template, sha, []any{})
	updateFixtureValidation(t, root, files, "2026-03-03T00:00:00Z", validationPassed)
	for location, source := range map[string]string{"checkout": root, "modules": files.moduleCache} {
		if err := os.CopyFS(filepath.Join(destination, location), os.DirFS(source)); err != nil {
			t.Fatal(err)
		}
	}
	installed := filepath.Join(destination, "instrument")
	if err := os.WriteFile(installed, readCaptureFile(t, filepath.Dir(producer), filepath.Base(producer)), 0o500); err != nil { // #nosec G306 G703 -- This writes the fixture executable into the new runner-owned fixture directory.
		t.Fatal(err)
	}
	metadata := mustFixtureJSON(t, document{
		"revision": captureGit(t, root, "rev-parse", "HEAD"), "family": testCoverageFamily,
		"template": template, "snapshot": files.snapshot, "analysis": files.analysis, "run": files.run,
		"inventory": files.inventory, "inventory_sha256": files.inventorySHA, "instrument_sha256": sha,
	})
	if err := os.WriteFile(filepath.Join(destination, "fixture.json"), metadata, 0o600); err != nil { // #nosec G703 -- The directory was exclusively created above.
		t.Fatal(err)
	}
}

func checkCandidateExport(t *testing.T, root, export, manifest string) {
	t.Helper()
	inventory := readCaptureObject(t, export, candidateInventoryFile)
	head := captureGit(t, root, "rev-parse", "HEAD")
	if inventory["repository"] != referenceRepo || inventory["revision"] != head || inventory["capture_path"] != manifest {
		t.Fatalf("candidate inventory does not identify %s at %s: %v", manifest, head, inventory)
	}
	identity := path.Base(path.Dir(manifest))
	receipt := path.Join(path.Dir(path.Dir(path.Dir(manifest))), "capture-records", identity+".json")
	required := []string{manifest, receipt, path.Join(path.Dir(manifest), runFile), path.Join(path.Dir(manifest), sourceInventoryFile)}
	record := readCaptureObject(t, root, manifest)
	snapshot := readCaptureObject(t, root, text(record["snapshot_path"]))
	if object(snapshot["source_state"])["checkout_state"] == "modified" {
		required = append(required, fixtureSource, fixtureGoSum)
	}
	for _, field := range []string{"snapshot_path", "analysis_path", "protocol_path", "corpus_path"} {
		if name := text(record[field]); name != "" {
			required = append(required, name)
		}
	}
	for _, raw := range values(record["artifacts"]) {
		required = append(required, text(object(raw)["path"]))
	}
	slices.Sort(required)
	required = slices.Compact(required)

	var paths []string
	for _, raw := range values(inventory["files"]) {
		pin := object(raw)
		name := text(pin["path"])
		data := readCaptureFile(t, export, name)
		if !bytes.Equal(data, readCaptureFile(t, root, name)) || pin["bytes"] != float64(len(data)) ||
			pin["sha256"] != testFileDigest(data) {
			t.Errorf("candidate export changed the bytes or pin for %q", name)
		}
		paths = append(paths, name)
	}
	if !slices.Equal(paths, required) {
		t.Fatalf("exported paths = %v; want %v", paths, required)
	}
}

func assertReplayMismatch(t *testing.T, root string, replay []string) {
	t.Helper()
	if message := captureRefused(t, root, replay...); message != "research replay changed the recorded case results or findings" {
		t.Fatalf("replay refused for the wrong reason: %q", message)
	}
}

type fixtureInputs struct {
	snapshot, analysis, run, inventory, inventorySHA, moduleCache string
}

func (files fixtureInputs) args(action, family, template string) []string {
	return []string{action, family, "--template", template, "--snapshot", files.snapshot, "--analysis", files.analysis,
		"--observation-run", files.run, "--source-inventory", files.inventory,
		"--source-inventory-sha256", files.inventorySHA, "--module-cache", files.moduleCache}
}

func prepareGoCaptureFixture(t *testing.T, root, name, template, producerSHA string, findings []any) fixtureInputs {
	t.Helper()
	source := []byte("observed\n")
	writeCaptureFile(t, root, fixtureSource, source)
	cache := t.TempDir()
	moduleBytes := []byte("locked module data\n")
	writeCaptureFile(t, cache, fixtureModuleFile, moduleBytes)
	const checksum = "h1:W7llaO6kldCrgRHilnsiePcXERbs+zcMNthZ2POWt0w="
	lock := []byte("example.org/Example v1.2.3 " + checksum + "\n")
	writeCaptureFile(t, root, fixtureGoSum, lock)
	modified := name == testCoverageFamily
	if modified {
		writeCaptureFile(t, root, fixtureSource, []byte("before observation\n"))
	}
	captureGit(t, root, "init", "--initial-branch=dev", "--quiet")
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record fixture inputs")
	base := captureGit(t, root, "rev-parse", "HEAD")
	checkoutState := "clean"
	if modified {
		writeCaptureFile(t, root, fixtureSource, source)
		checkoutState = "modified"
	}
	projects := [][3]string{{referenceRepo, fixtureSource, testFileDigest(source)}, {referenceRepo, fixtureGoSum, testFileDigest(lock)}}
	modulePin := [5]string{"example.org/Example", "v1.2.3", checksum, "input.txt", testFileDigest(moduleBytes)}
	state := goFixtureSourceState(t, base, checkoutState, projects, [][5]string{modulePin})
	stateSHA := testFileDigest(mustFixtureJSON(t, state))
	inventory := mustFixtureJSON(t, document{"version": 1, "producer_sha256": producerSHA, "source_state_sha256": stateSHA,
		"project_files":  []document{{"path": fixtureSource, "sha256": projects[0][2]}, {"path": fixtureGoSum, "sha256": projects[1][2]}},
		"module_sources": []document{{"module": modulePin[0], "version": modulePin[1], "checksum": modulePin[2], "path": modulePin[3], "sha256": modulePin[4]}}})
	inventorySHA := testFileDigest(inventory)
	const collected = "2026-03-01T00:00:00Z"
	snapshot := mustFixtureJSON(t, document{"source_state": state, "captured_at": collected})
	analysis := []byte(`{"claim":{"evidence_artifacts":["@snapshot"]}}`)
	templateBytes := readCaptureFile(t, root, template)
	templateRecord := readCaptureObject(t, root, template)
	reply := document{"version": 1, "findings": findings, "cases": document{
		"fixture": document{"verdict": "observed", "validation": "failed", "measures": document{}, "claim_scope": "fixture-only"},
	}}
	run := document{"version": 1, "family": name, "producer_sha256": producerSHA, "collected_at": collected,
		"source_state_sha256": stateSHA, "source_inventory_sha256": inventorySHA, "template_path": template,
		"template_sha256": testFileDigest(templateBytes), "snapshot_sha256": testFileDigest(snapshot),
		"analysis_sha256": testFileDigest(analysis), "artifacts": templateRecord["artifacts"], "replay": reply}
	paths := fixtureInputs{snapshot: "prepared/snapshot.json", analysis: "prepared/analysis.json", run: "prepared/run.json",
		inventory: "prepared/source-inventory.json", inventorySHA: inventorySHA, moduleCache: cache}
	writeCaptureFile(t, root, paths.snapshot, snapshot)
	writeCaptureFile(t, root, paths.analysis, analysis)
	writeCaptureFile(t, root, paths.run, mustFixtureJSON(t, run))
	writeCaptureFile(t, root, paths.inventory, inventory)
	return paths
}

func goFixtureSourceState(t *testing.T, revision, checkout string, projects [][3]string, modules [][5]string) document {
	t.Helper()
	rows := make([]document, 0, len(projects))
	for _, pin := range projects {
		rows = append(rows, document{"repository": pin[0], "commit": revision, "path": pin[1], "sha256": pin[2]})
	}
	return document{"profile": goProfile, "base_revision": revision, "source_repository": referenceRepo,
		"checkout_state": checkout, "implementation_digest": testFileDigest(mustFixtureJSON(t, [2]any{projects, modules})),
		"sources": rows}
}

func mustFixtureJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := canonical(value, false)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func fixtureInstrument(t *testing.T) (string, string) {
	t.Helper()
	// This fixture producer measures one file through the same sandboxed interface as a family instrument.
	script := []byte(`#!/bin/sh
set -eu
IFS= read -r request || [ -n "$request" ]
case "$request" in
    *'"mode":"recorded"'*|*'"mode":"source-bound"'*) ;;
    *) exit 2 ;;
esac
test ! -e .git
test ! -e prepared
test ! -w /tmp
test "$(ulimit -t)" = 600
test "$(ulimit -n)" = 256
IFS= read -r observed < implementations/go/fixture.txt
test "$observed" = observed
manifest="$(printf '%s' "$request" | jq -er .manifest_path)"
snapshot="$(jq -er .snapshot_path "$manifest")"
case "$(jq -er .captured_at "$snapshot")" in
    2026-03-01T00:00:00Z)
        validation=failed
        findings='[{"rule_id":"fixture-missing-join","path":"fixture/input.json","message":"A join is missing."},{"rule_id":"fixture-stale-pin","path":"fixture/source.json","message":"The pin is stale."}]'
        ;;
    2026-03-02T00:00:00Z) validation=failed; findings='[]' ;;
    2026-03-03T00:00:00Z) validation=passed; findings='[]' ;;
    *) exit 2 ;;
esac
printf '{"version":1,"cases":{"fixture":{"verdict":"%s","validation":"%s","measures":{},"claim_scope":"fixture-only"}},"findings":%s}\n' "$observed" "$validation" "$findings"
`)
	producer := filepath.Join(t.TempDir(), "producer")
	if err := os.WriteFile(producer, script, 0o500); err != nil { // #nosec G306 -- The private fixture producer is executed in the replay sandbox.
		t.Fatal(err)
	}
	return producer, testFileDigest(script)
}
