package researchcapture

import (
	"bytes"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type retainedReplayFixture struct {
	family, bundle, collection, scope, id, verdict string
}

func TestRetainedPythonCaptureReplayCases(t *testing.T) {
	t.Parallel()

	for _, fixture := range []retainedReplayFixture{
		{testFormalFamily, testFormalBundle, "observations", "formal-semantic-case", "case_id", "actual_outcome"},
		{testFormalFamily, testFormalBundle, "participant_observations", "participant-obligation", "obligation_id", "positive_outcome"},
		{testCoverageFamily, testCoverageBundle, "concept_results", "concept-coverage", "concept_id", "classification"},
	} {
		t.Run(fixture.collection, func(t *testing.T) {
			store := openRetainedStore(t, testCaptureCheckout, fixture.family)
			record, err := store.manifestRecord(path.Join(store.family.folder(), fixture.bundle))
			if err != nil {
				t.Fatal(err)
			}
			report, err := store.expectedReplay(t.Context(), record, captureOptions{}, "recorded")
			if err != nil {
				t.Fatal(err)
			}
			rows := retainedReplayRows(t, store, record, fixture.collection)
			checkRetainedReplayRows(t, fixture, rows, object(report["cases"]))
			_, err = store.expectedReplay(t.Context(), record, captureOptions{}, "source-bound")
			expectCaptureError(t, err, "source-bound replay requires a Go capture")
			duplicate := slices.IndexFunc(rows, func(raw any) bool {
				return fixture.collection != "observations" || object(raw)["replayable"] == true
			})
			if duplicate < 0 {
				t.Fatal("retained fixture contains no replayable cases")
			}
			row := rows[duplicate]
			_, err = legacyReplay(store.family, document{fixture.collection: []any{row, row}})
			expectCaptureError(t, err, "recorded research cases have invalid or duplicate results")
		})
	}
	selected, _ := evidenceFamily(testFormalFamily)
	_, err := legacyReplay(selected, document{})
	expectCaptureError(t, err, "recorded research case results are invalid")
}

func checkRetainedReplayRows(t *testing.T, fixture retainedReplayFixture, rows []any, cases document) {
	t.Helper()

	for _, raw := range rows {
		row := object(raw)
		actual := object(cases[text(row[fixture.id])])
		if fixture.collection == "observations" && row["replayable"] != true {
			if actual != nil {
				t.Fatalf("included non-replayable case %q", row[fixture.id])
			}
			continue
		}
		if actual["claim_scope"] != fixture.scope || actual["verdict"] != row[fixture.verdict] ||
			actual["validation"] != validationPassed {
			t.Fatalf("retained case %q has result %v", row[fixture.id], actual)
		}
	}
}

func retainedReplayRows(t *testing.T, store evidenceStore, record captureRecord, collection string) []any {
	t.Helper()

	raw, err := store.pinned(record.manifest, "snapshot")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := decodeDocument(raw, documentLimit)
	if err != nil {
		t.Fatal(err)
	}
	return values(snapshot[collection])
}

func TestCaptureCommandRejectsInvalidArguments(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		args []string
		want string
	}{
		{nil, "usage: researchcapture"},
		{[]string{"verify", "unknown"}, "unknown research evidence family"},
		{[]string{"unknown", testFormalFamily}, "unknown research capture command"},
		{[]string{"verify", testFormalFamily, "extra"}, "unexpected positional argument"},
		{[]string{"record", testFormalFamily}, "record requires --template"},
		{[]string{"candidate", testFormalFamily}, "candidate requires a template"},
		{[]string{"candidate", testFormalFamily, "--template=t", "--snapshot=s", "--analysis=a",
			"--observation-run=o", "--source-inventory=i"}, "candidate requires an approved absolute instrument"},
		{[]string{"record", testFormalFamily, "--artifact=one=a", "--artifact=one=b"}, "requires one unique ARTIFACT_ID=PATH"},
	} {
		var out, diagnostics bytes.Buffer
		if status := run(t.Context(), test.args, &out, &diagnostics); status != 2 || out.Len() != 0 ||
			!strings.Contains(diagnostics.String(), test.want) {
			t.Errorf("%v returned %d and %q; want usage error containing %q", test.args, status, &diagnostics, test.want)
		}
	}
}

func TestCaptureRefusesInvalidIndexAndReplaySelection(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, index, want string }{
		{"schema", `{"schema_version":"wrong","bundles_directory":"bundles"}`, "evidence index fields or schema version are invalid"},
		{"directory", `{"schema_version":"formal-semantic-validation-bundle-index/v2","bundles_directory":"../bundles"}`, "unsafe or missing bundles_directory"},
		{"empty", `{"schema_version":"formal-semantic-validation-bundle-index/v2","bundles_directory":"empty"}`, "evidence index selects no evidence records"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, "empty"), 0o700); err != nil {
				t.Fatal(err)
			}
			writeCaptureFile(t, root, path.Join(testFormalFolder, "bundle-manifest.json"), []byte(test.index))
			if got := captureRefused(t, root, "verify", testFormalFamily); !strings.Contains(got, test.want) {
				t.Fatalf("verify refused with %q; want %q", got, test.want)
			}
		})
	}
	root, family := newCaptureTestRoot(t, testFormalFamily)
	if got := captureRefused(t, root, "replay", family, "--source-profile", "python-reference-source/v2"); !strings.Contains(got, "replay requires an approved local instrument and digest") {
		t.Errorf("replay without a bound instrument returned %q", got)
	}
}

func TestCaptureRefusesMalformedReplayReports(t *testing.T) {
	t.Parallel()

	for _, result := range []string{
		`{}`, `{"version":1,"cases":{},"findings":[]}`,
		`{"version":1,"cases":{"":{"verdict":"accepted","validation":"passed","measures":{},"claim_scope":"fixture"}},"findings":[]}`,
		`{"version":1,"cases":{"case":{"verdict":"accepted","validation":"unknown","measures":{},"claim_scope":"fixture"}},"findings":[]}`,
		`{"version":1,"cases":{"case":{"verdict":"accepted","validation":"passed","measures":{},"claim_scope":"fixture"}},"findings":{}}`,
		`{"version":1,"cases":{"case":{"verdict":"accepted","validation":"passed","measures":{},"claim_scope":"fixture"}},"findings":[{"rule_id":"","path":"sample","message":"sample"}]}`,
	} {
		report, err := decodeDocument([]byte(result), documentLimit)
		if err != nil || validReplayReport(report) {
			t.Errorf("expected a well-formed JSON object with an invalid replay report: %s (%v)", result, err)
		}
	}
}

func TestCaptureReleaseRevisionMatchesPythonDecimalOrdering(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		revision string
		want     releaseNumber
	}{
		{"٠١.𝟚.00", releaseNumber{"1", "2", "0"}},
		{"99.1.7", releaseNumber{"99", "1", "7"}},
		{"1..0", releaseNumber{}},
		{"1.💭.0", releaseNumber{}},
		{"1.0", releaseNumber{}},
		{strings.Repeat("1", 4301) + ".0.0", releaseNumber{}},
	} {
		got, err := releaseRevision(test.revision)
		if (test.want == releaseNumber{} && err == nil) || (test.want != releaseNumber{} && (err != nil || got != test.want)) {
			t.Errorf("releaseRevision gave %q, %v; want %q", got, err, test.want)
		}
	}
	earlier, _ := releaseRevision("9.200.0")
	later, _ := releaseRevision("100.0.0")
	if compareRelease(earlier, later) >= 0 {
		t.Fatal("release order must compare numeric components")
	}
}

func TestCaptureInstrumentAdmissionRequiresExactExecutable(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	body := []byte("#!/bin/sh\nexit 0\n")
	writeCaptureFile(t, dir, "fixture", body)
	program := filepath.Join(dir, "fixture")
	_, err := stageInstrument(dir, "relative", testFileDigest(body))
	expectCaptureError(t, err, "research replay instrument path is unsafe")
	_, err = stageInstrument(dir, filepath.Join(dir, "missing"), testFileDigest(body))
	expectCaptureError(t, err, "the approved research instrument is unavailable")
	_, err = stageInstrument(dir, program, testFileDigest(body))
	expectCaptureError(t, err, "the approved research instrument is unavailable or oversized")
	if chmodErr := os.Chmod(program, 0o700); chmodErr != nil { // #nosec G302 -- The fixture must have owner execute permission.
		t.Fatal(chmodErr)
	}
	_, err = stageInstrument(dir, program, testFileDigest([]byte("other producer")))
	expectCaptureError(t, err, "research replay instrument digest differs from the approved identity")
	if _, err := stageInstrument(dir, program, testFileDigest(body)); err != nil {
		t.Fatal(err)
	}
}

func openRetainedStore(t *testing.T, checkout, name string) evidenceStore {
	t.Helper()

	repo, err := os.OpenRoot(checkout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	selected, _ := evidenceFamily(name)
	return evidenceStore{root: checkout, repo: repo, family: selected,
		now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }}
}

func expectCaptureError(t *testing.T, err error, want string) {
	t.Helper()

	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("operation returned %v; want refusal containing %q", err, want)
	}
}

func TestPreparedAnalysisReferencesMustBeImmutable(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		doc  string
		want bool
	}{
		{`{"snapshot_path":"@snapshot"}`, false},
		{`{"snapshot_path":"docs/research/snapshot.json"}`, true},
		{`{"claim":{"evidence_artifacts":["docs/research/snapshot.json"]}}`, true},
		{`{"claim":{"evidence_artifacts":["@snapshot","other.json"]}}`, false},
	} {
		var analysis document
		if err := json.Unmarshal([]byte(test.doc), &analysis); err != nil {
			t.Fatal(err)
		}
		if actual := referencesPreparedSnapshot(analysis); actual != test.want {
			t.Errorf("%s matched a mutable reference = %t; want %t", test.doc, actual, test.want)
		}
	}
}
