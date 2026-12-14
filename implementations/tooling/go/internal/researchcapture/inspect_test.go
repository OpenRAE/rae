package researchcapture

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInspectAdmitsInventoryAndSelectsRecordedRelease(t *testing.T) {
	t.Parallel()
	for _, spec := range []struct{ family, bundle string }{
		{testCoverageFamily, testCoverageBundle}, {testFormalFamily, testFormalBundle},
	} {
		t.Run(spec.family, func(t *testing.T) {
			checkRecordedInventory(t, spec.family, spec.bundle)
		})
	}
}

func TestInspectPrefersTheExactRetainedCaptureWrapper(t *testing.T) {
	t.Parallel()
	root, _ := newCaptureTestRoot(t, testCoverageFamily)
	for _, directory := range []string{"captures", "capture-records"} {
		if err := os.RemoveAll(filepath.Join(root, testCoverageFolder, directory)); err != nil {
			t.Fatal(err)
		}
	}
	captureSuccess(t, root, "record", testCoverageFamily, "--template", testCoverageFolder+"/"+testCoverageBundle)
	want := path.Join(testCoverageFolder, "captures", testCoverageRecord, "manifest.json")
	got, err := Inspect(t.Context(), root, testCoverageFamily)
	if err != nil || got.Selected != want {
		t.Fatalf("selected %q, %v; want exact wrapper %q", got.Selected, err, want)
	}
}

func TestInspectRefusesDriftInAnUnselectedHistoricalRecord(t *testing.T) {
	t.Parallel()
	root, _ := newCaptureTestRoot(t, testCoverageFamily)
	const manifest = testCoverageFolder + "/bundles/" + ("a" + "ces") + "-standardized-specification-coverage-9347f64-v1.json"
	record := readCaptureObject(t, root, manifest)
	name := text(record["analysis_path"])
	writeCaptureFile(t, root, name, append(readCaptureFile(t, root, name), '\n'))
	if _, err := Inspect(t.Context(), root, testCoverageFamily); err == nil || !strings.Contains(err.Error(), "pin is stale") {
		t.Fatalf("historical drift was not refused: %v", err)
	}
}

func TestInspectRefusesUnknownFamilyAndCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Inspect(ctx, t.TempDir(), testCoverageFamily); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation = %v", err)
	}
	if _, err := Inspect(t.Context(), t.TempDir(), "other"); err == nil {
		t.Fatal("unknown evidence family was admitted")
	}
}

func checkRecordedInventory(t *testing.T, familyName, bundle string) {
	t.Helper()
	root, _ := newCaptureTestRoot(t, familyName)
	for _, directory := range []string{"captures", "capture-records"} {
		if err := os.RemoveAll(filepath.Join(root, "docs/research", familyName, directory)); err != nil {
			t.Fatal(err)
		}
	}
	want := path.Join("docs/research", familyName, bundle)
	got, err := Inspect(t.Context(), root, familyName)
	if err != nil {
		t.Fatal(err)
	}
	if got.Selected != want || len(got.Records) < 2 {
		t.Fatalf("selected %q with %d records; want %q and retained history", got.Selected, len(got.Records), want)
	}
	checkInventoryRecords(t, root, got.Records)
}

func checkInventoryRecords(t *testing.T, root string, records []Record) {
	t.Helper()
	var names []string
	for _, record := range records {
		names = append(names, record.Path)
		if record.SHA256 != testFileDigest(readCaptureFile(t, root, record.Path)) || record.Revision == "" {
			t.Fatalf("unbound record: %+v", record)
		}
	}
	if !slices.IsSorted(names) || len(slices.Compact(names)) != len(records) {
		t.Fatal("inventory paths must be ordered and unique")
	}
}
