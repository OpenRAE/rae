package researchcapture

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoCaptureRefusesDriftedObservation(t *testing.T) {
	t.Parallel()

	root, family := newCaptureTestRoot(t, testFormalFamily)
	template := path.Join(testFormalFolder, testFormalBundle)
	files := prepareGoCaptureFixture(t, root, family, template, testFileDigest([]byte("producer")), []any{})
	run := readCaptureObject(t, root, files.run)
	args := files.args(recordCommand, family, template)
	for _, test := range []struct {
		field string
		value any
		want  string
	}{
		{"family", testCoverageFamily, "Go observation run identity is invalid"},
		{"snapshot_sha256", strings.Repeat("0", 64), "Go observation run pins differ"},
		{"collected_at", "2026-03-02T00:00:00Z", "Go observation time does not match the snapshot"},
		{"template_sha256", strings.Repeat("0", 64), "capture artifact pin is stale or unsafe"},
	} {
		t.Run(test.field, func(t *testing.T) {
			old := run[test.field]
			run[test.field] = test.value
			writeCaptureFile(t, root, files.run, mustFixtureJSON(t, run))
			run[test.field] = old
			if got := captureRefused(t, root, args...); !strings.Contains(got, test.want) {
				t.Fatalf("record returned %q; want %q", got, test.want)
			}
		})
	}
	analysis := []byte(`{"snapshot_path":"prepared/snapshot.json"}`)
	run["analysis_sha256"] = testFileDigest(analysis)
	writeCaptureFile(t, root, files.analysis, analysis)
	writeCaptureFile(t, root, files.run, mustFixtureJSON(t, run))
	if got := captureRefused(t, root, args...); !strings.Contains(got, "analysis must use the immutable snapshot reference") {
		t.Fatalf("record accepted or misclassified a mutable analysis reference: %q", got)
	}
}

func TestCaptureRefusesInvalidPreparedInputs(t *testing.T) {
	t.Parallel()

	root, family := newCaptureTestRoot(t, testCoverageFamily)
	template := []string{"record", family, "--template", path.Join(testCoverageFolder, testCoverageBundle)}
	for _, test := range []struct {
		options []string
		want    string
	}{
		{[]string{"--snapshot", "prepared.json"}, "requires snapshot and analysis together"},
		{[]string{"--artifact", "test=prepared.json"}, "require a fresh snapshot and analysis"},
		{[]string{"--snapshot", "missing.json", "--analysis", "missing.json"}, "missing or unsafe repository artifact"},
	} {
		if got := captureRefused(t, root, append(template, test.options...)...); !strings.Contains(got, test.want) {
			t.Errorf("%v returned %q; want %q", test.options, got, test.want)
		}
	}
	writeCaptureFile(t, root, "snapshot.json", []byte(`{"source_state":{"profile":"python-reference-source/v2"}}`))
	args := append([]string(nil), template...)
	args = append(args, "--snapshot", "snapshot.json", "--analysis", "missing.json")
	if got := captureRefused(t, root, args...); !strings.Contains(got, "missing or unsafe repository artifact") {
		t.Fatalf("record did not refuse a missing analysis: %q", got)
	}
	writeCaptureFile(t, root, "analysis.json", []byte(`{}`))
	args = append(args[:len(template)], "--snapshot", "snapshot.json", "--analysis", "analysis.json", "--observation-run", "run.json")
	if got := captureRefused(t, root, args...); !strings.Contains(got, "Go observation provenance requires the Go source profile") {
		t.Fatalf("record did not refuse a foreign observation: %q", got)
	}
}

func TestCaptureRejectsReceiptDrift(t *testing.T) {
	t.Parallel()

	root, family := newCaptureTestRoot(t, testFormalFamily)
	target := path.Join(testFormalFolder, "captures", testFormalRecord, manifestFile)
	receipt := path.Join(testFormalFolder, "capture-records", testFormalRecord+".json")
	before := readCaptureFile(t, root, receipt)
	for _, table := range []struct {
		name, want string
		content    document
	}{
		{"unexpected fields", "capture retention record has invalid fields", document{}},
		{"missing capture", "capture retention requires every recorded manifest",
			document{capturePath: "missing", captureSHA: strings.Repeat("0", 64)}},
		{"stale digest", "capture retention manifest pin is stale",
			document{capturePath: target, captureSHA: strings.Repeat("0", 64)}},
	} {
		t.Run(table.name, func(t *testing.T) {
			writeCaptureFile(t, root, receipt, mustFixtureJSON(t, table.content))
			if got := captureRefused(t, root, "verify", family); !strings.Contains(got, table.want) {
				t.Fatalf("verify returned %q; want %q", got, table.want)
			}
		})
	}
	writeCaptureFile(t, root, receipt, before)
	wrong := path.Join(path.Dir(receipt), "wrong.json")
	if err := os.Rename(filepath.Join(root, receipt), filepath.Join(root, wrong)); err != nil {
		t.Fatal(err)
	}
	if got := captureRefused(t, root, "verify", family); !strings.Contains(got, "capture retention identity differs from its manifest") {
		t.Fatalf("verify did not detect a renamed receipt: %q", got)
	}
}

func TestCaptureRejectsInvalidPublicationReceipts(t *testing.T) {
	t.Parallel()

	const target = "capture/manifest.json"
	record := captureRecord{path: target, digest: strings.Repeat("a", 64)}
	index := &evidenceInventory{records: map[string]captureRecord{target: record}}
	valid := document{revisionKey: "76.0.0", capturePath: target, captureSHA: record.digest}
	for _, test := range []struct {
		name, want string
		receipt    document
		seen       map[string]bool
	}{
		{"v76.json", "invalid evidence publication receipt", document{}, map[string]bool{}},
		{"v77.json", "filename must match", valid, map[string]bool{}},
		{"v76.json", "must have unique revisions and captures", valid, map[string]bool{target: true}},
		{"v76.json", "has a stale capture pin",
			document{revisionKey: "76.0.0", capturePath: target, captureSHA: strings.Repeat("b", 64)}, map[string]bool{}},
	} {
		_, _, err := checkPublication(index, test.name, test.receipt, test.seen)
		expectCaptureError(t, err, test.want)
	}
}

func TestCaptureWriterLockRefusesUnsafePathsAndHonorsCancellation(t *testing.T) {
	t.Parallel()

	store := openRetainedStore(t, t.TempDir(), testFormalFamily)
	if err := store.ensureDir(stageRoot); err != nil {
		t.Fatal(err)
	}
	staging := filepath.Join(store.root, stageRoot)
	if err := os.Chmod(staging, 0o750); err != nil { // #nosec G302 -- Test rejects group access to a temporary directory.
		t.Fatal(err)
	}
	_, unsafeErr := store.familyLock(t.Context())
	expectCaptureError(t, unsafeErr, "unsafe capture staging directory")
	if err := os.Chmod(staging, 0o700); err != nil { // #nosec G302 -- Restore the required private directory permissions.
		t.Fatal(err)
	}
	lock := filepath.Join(staging, testFormalFamily+".lock")
	other := filepath.Join(staging, "other.lock")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(other, lock); err != nil {
		t.Fatal(err)
	}
	_, linkedErr := store.familyLock(t.Context())
	expectCaptureError(t, linkedErr, "unsafe capture writer lock")
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	unlock, err := store.familyLock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	_, lockErr := store.familyLock(cancelled)
	expectCaptureError(t, lockErr, "capture writer lock timed out or was cancelled")
}

func TestRetainedGoCaptureRejectsAnotherProducerAndInventory(t *testing.T) {
	t.Parallel()

	root, family := newCaptureTestRoot(t, testFormalFamily)
	template := path.Join(testFormalFolder, testFormalBundle)
	producer := testFileDigest([]byte("producer"))
	files := prepareGoCaptureFixture(t, root, family, template, producer, []any{})
	target := captureSuccess(t, root, files.args(recordCommand, family, template)...)
	store := openRetainedStore(t, root, family)
	record, err := store.manifestRecord(target)
	if err != nil {
		t.Fatal(err)
	}
	opts := captureOptions{instrumentSHA: testFileDigest([]byte("unrelated producer")), sourceInventorySHA: files.inventorySHA}
	_, producerErr := store.expectedReplay(t.Context(), record, opts, "recorded")
	expectCaptureError(t, producerErr, "does not bind the selected replay instrument")
	opts.instrumentSHA = producer
	opts.sourceInventorySHA = strings.Repeat("0", 64)
	_, inventoryErr := store.expectedReplay(t.Context(), record, opts, "recorded")
	expectCaptureError(t, inventoryErr, "requires the approved source inventory and digest")
	opts.sourceInventorySHA = files.inventorySHA
	opts.moduleCache = files.moduleCache
	if _, replayErr := store.expectedReplay(t.Context(), record, opts, "recorded"); replayErr != nil {
		t.Fatalf("replay refused the retained producer and source inventory: %v", replayErr)
	}
}

func TestCaptureReplayOutputHasStrictByteBound(t *testing.T) {
	t.Parallel()

	output := limitedOutput{limit: 5}
	if n, err := output.Write([]byte("exact")); n != 5 || err != nil {
		t.Fatalf("output at the byte limit returned %d, %v", n, err)
	}
	n, err := output.Write([]byte("!"))
	expectCaptureError(t, err, "research replay output exceeded the verification bound")
	if n != 0 || output.data.String() != "exact" {
		t.Fatalf("overflow stored partial data: %d bytes, %q", n, output.data.String())
	}
}

func TestRetainedGoCaptureRejectsIncompleteAddress(t *testing.T) {
	t.Parallel()

	root, family := newCaptureTestRoot(t, testFormalFamily)
	template := path.Join(testFormalFolder, testFormalBundle)
	files := prepareGoCaptureFixture(t, root, family, template, testFileDigest([]byte("producer")), []any{})
	target := captureSuccess(t, root, files.args(recordCommand, family, template)...)
	store := openRetainedStore(t, root, family)
	record, err := store.manifestRecord(target)
	if err != nil {
		t.Fatal(err)
	}
	drifted := record
	drifted.path = template
	expectCaptureError(t, store.checkAddress(drifted), "documents must stay in their unique capture directory")

	drifted = record
	drifted.revision = testFormalRecord
	expectCaptureError(t, store.checkAddress(drifted), "must use a content-addressed capture identity")

	address := path.Dir(target)
	inventory := filepath.Join(root, address, sourceInventoryFile)
	before := readCaptureFile(t, root, path.Join(address, sourceInventoryFile))
	if err := os.Remove(inventory); err != nil {
		t.Fatal(err)
	}
	expectCaptureError(t, store.checkAddress(record), "incomplete or has unexpected files")
	if err := os.Symlink(runFile, inventory); err != nil {
		t.Fatal(err)
	}
	expectCaptureError(t, store.checkAddress(record), "incomplete or has unexpected files")
	if err := os.Remove(inventory); err != nil {
		t.Fatal(err)
	}
	writeCaptureFile(t, root, path.Join(address, sourceInventoryFile), before)
	if addressErr := store.checkAddress(record); addressErr != nil {
		t.Fatalf("complete capture refused: %v", addressErr)
	}
}

func TestCaptureSelectionDoesNotFallBackToAnotherInventory(t *testing.T) {
	t.Parallel()

	root, family := newCaptureTestRoot(t, testFormalFamily)
	for _, test := range []struct{ digest, want string }{
		{"", "requires the approved source inventory and digest"},
		{strings.Repeat("a", 64), "no research evidence releases"},
	} {
		if got := captureRefused(t, root, "replay", family, "--source-profile", goProfile,
			"--source-inventory-sha256", test.digest); !strings.Contains(got, test.want) {
			t.Errorf("Go replay returned %q; want %q", got, test.want)
		}
	}
}

func TestCandidateExportRejectsUnsafeStagedEvidence(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	export, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = export.Close() }()
	data := []byte("pinned evidence")
	load := func(string) ([]byte, error) { return data, nil }
	for _, test := range []struct {
		name, sha, want string
	}{
		{"../outside", testFileDigest(data), "candidate export path is unsafe"},
		{"valid.txt", strings.Repeat("0", 64), "candidate file differs from its capture pin"},
	} {
		_, copyErr := copyPinnedFiles(export, map[string]string{test.name: test.sha}, load)
		expectCaptureError(t, copyErr, test.want)
	}
	if err := os.WriteFile(filepath.Join(root, "blocked"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	_, copyErr := copyPinnedFiles(export, map[string]string{"blocked/evidence": testFileDigest(data)}, load)
	if copyErr == nil {
		t.Fatal("candidate writer accepted a file as an output directory")
	}
}
