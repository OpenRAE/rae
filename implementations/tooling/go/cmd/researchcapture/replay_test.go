package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"testing"
)

const fixtureSource = "implementations/go/fixture.txt"
const fixtureFindings = "prepared/findings.json"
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
	if python := os.Getenv(referencePython); python != "" {
		rows := referenceCapture(t, python, "findings", root, name)
		if err := json.Unmarshal([]byte(rows), &findings); err != nil || len(findings) < 2 {
			t.Fatalf("expected at least two Python findings: %v: %s", err, rows)
		}
	}
	files := prepareGoCaptureFixture(t, root, name, template, producerSHA, findings)
	export := filepath.Join(t.TempDir(), "candidate")
	candidate := []string{"candidate", name, "--template", template, "--snapshot", files.snapshot,
		"--analysis", files.analysis, "--observation-run", files.run, "--source-inventory", files.inventory,
		"--source-inventory-sha256", files.inventorySHA, "--module-cache", files.moduleCache, "--instrument", producer,
		"--instrument-sha256", producerSHA, "--export-dir", export}
	target := captureSuccess(t, root, candidate...)
	checkCandidateExport(t, root, export, target)
	options := []string{"--source-profile", goProfile, "--source-inventory-sha256", files.inventorySHA,
		"--module-cache", files.moduleCache, "--instrument", producer, "--instrument-sha256", producerSHA}
	replay := append([]string{"replay", name}, options...)
	var result map[string]any
	if err := json.Unmarshal([]byte(captureSuccess(t, root, replay...)), &result); err != nil || len(object(result["cases"])) != 1 ||
		!equalCaptureJSON(result["findings"], findings) {
		t.Fatalf("expected one live fixture case and the exact ordered findings: %v: %v", result, err)
	}
	reversed := slices.Clone(findings)
	slices.Reverse(reversed)
	writeCaptureFile(t, root, fixtureFindings, mustFixtureJSON(t, reversed))
	assertReplayMismatch(t, root, replay)
	rejectedExport := filepath.Join(t.TempDir(), "rejected")
	rejected := slices.Clone(candidate)
	rejected[len(rejected)-1] = rejectedExport
	assertReplayMismatch(t, root, rejected)
	if _, err := os.Stat(rejectedExport); !os.IsNotExist(err) {
		t.Fatalf("changed replay produced a candidate export or a stat error: %v", err)
	}
	changed := maps.Clone(object(reversed[0]))
	changed["message"] = "A different finding."
	reversed[0] = changed
	slices.Reverse(reversed)
	writeCaptureFile(t, root, fixtureFindings, mustFixtureJSON(t, reversed))
	assertReplayMismatch(t, root, replay)
	writeCaptureFile(t, root, fixtureFindings, mustFixtureJSON(t, findings))
	writeCaptureFile(t, root, fixtureSource, []byte("different\n"))
	if name == testCoverageFamily {
		if message := captureRefused(t, root, replay...); message != "Go source inventory differs from the checkout" {
			t.Fatalf("modified source was refused for the wrong reason: %q", message)
		}
	} else {
		assertReplayMismatch(t, root, replay)
	}
	writeCaptureFile(t, root, fixtureSource, []byte("observed\n"))

	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record Go fixture capture")
	publish := append([]string{"publish", name}, options...)
	if message := captureRefused(t, root, publish...); message != "Go publication requires source-bound replay without validation findings" {
		t.Fatalf("publication of findings was refused for the wrong reason: %q", message)
	}
	publishPassingFixture(t, root, name, template, files, publish)
}

func publishPassingFixture(t *testing.T, root, name, template string, files fixtureInputs, publish []string) {
	t.Helper()
	const collected = "2026-03-02T00:00:00Z"
	snapshot := readCaptureObject(t, root, files.snapshot)
	snapshot["captured_at"] = collected
	snapshotBytes := mustFixtureJSON(t, snapshot)
	run := readCaptureObject(t, root, files.run)
	run["collected_at"] = collected
	run["snapshot_sha256"] = testFileDigest(snapshotBytes)
	object(run["replay"])["findings"] = []any{}
	writeCaptureFile(t, root, files.snapshot, snapshotBytes)
	writeCaptureFile(t, root, files.run, mustFixtureJSON(t, run))
	writeCaptureFile(t, root, fixtureFindings, []byte("[]"))
	target := captureSuccess(t, root, "record", name, "--template", template, "--snapshot", files.snapshot,
		"--analysis", files.analysis, "--observation-run", files.run, "--source-inventory", files.inventory,
		"--source-inventory-sha256", files.inventorySHA, "--module-cache", files.moduleCache)
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record a passing Go fixture capture")
	receipt := captureSuccess(t, root, publish...)
	if got := readCaptureObject(t, root, receipt)["capture_path"]; got != target {
		t.Fatalf("publication selected %q, want %q", got, target)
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
		"fixture": document{"verdict": "observed", "measures": document{}, "claim_scope": "fixture-only"},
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
	writeCaptureFile(t, root, fixtureFindings, mustFixtureJSON(t, findings))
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
IFS= read -r observed < implementations/go/fixture.txt
case "$observed" in
    observed|different) ;;
    *) exit 2 ;;
esac
printf '{"version":1,"cases":{"fixture":{"verdict":"%s","measures":{},"claim_scope":"fixture-only"}},"findings":' "$observed"
cat prepared/findings.json
printf '}\n'
`)
	producer := filepath.Join(t.TempDir(), "producer")
	if err := os.WriteFile(producer, script, 0o500); err != nil { // #nosec G306 -- The private fixture producer is executed in the replay sandbox.
		t.Fatal(err)
	}
	return producer, testFileDigest(script)
}
