package release

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
)

func TestNativeAdmissionRefusesMalformedCollections(t *testing.T) {
	for _, kind := range []string{"schema", "tag", "targets", "roles", "source-executable", "binary-executable", "evidence", "dist-root", "evidence-root"} {
		t.Run(kind, func(t *testing.T) {
			f := nativeFixture(t)
			want := invalidCollectionCase(t, f, kind)
			assets, err := f.verify()
			if failureCode(err) != want || assets != nil {
				t.Fatalf("malformed %s admitted: %v, %v; want %s", kind, assets, err, want)
			}
		})
	}
}

func invalidCollectionCase(t *testing.T, f *releaseFixture, kind string) string {
	t.Helper()
	switch kind {
	case "schema":
		f.index.Schema = "unknown"
	case "tag":
		f.identity.Tag, f.index.Release.Tag = "unknown", "unknown"
		return "admission-release-tag-malformed"
	case "targets":
		f.profile.Targets = append(f.profile.Targets, f.profile.Targets[0])
		return "release-profile-invalid"
	case "roles":
		f.index.Subjects[1] = f.index.Subjects[0]
		return "admission-subject-cardinality"
	case "source-executable":
		f.index.Subjects[0].Executable = f.index.Subjects[1].Executable
	case "binary-executable":
		f.index.Subjects[1].Executable = nil
	case "evidence":
		f.index.Evidence = append(f.index.Evidence, asset{Filename: "extra.json", Size: 0, SHA256: strings.Repeat("a", 64)})
		return "admission-unexpected-evidence"
	case "dist-root":
		f.dist = filepath.Join(t.TempDir(), "absent")
		return "release-path-unsafe"
	case "evidence-root":
		f.evidence = filepath.Join(t.TempDir(), "absent")
		return "release-path-unsafe"
	}
	return "admission-index-unsupported"
}

func TestNativeArchiveVerificationRefusesChangedDigestOrEntries(t *testing.T) {
	f := nativeFixture(t)
	root, err := os.OpenRoot(f.dist)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	record := f.index.Subjects[1]
	record.File.SHA256 = strings.Repeat("d", 64)
	if checkErr := verifyArchive(t.Context(), root, record, f.profile.Binary); failureCode(checkErr) != "admission-subject-digest-mismatch" {
		t.Fatalf("changed compressed digest accepted: %v", checkErr)
	}
	record.File.Filename = "absent.tar.gz"
	if checkErr := verifyArchive(t.Context(), root, record, f.profile.Binary); failureCode(checkErr) != "release-path-unsafe" {
		t.Fatalf("missing compressed archive accepted: %v", checkErr)
	}
	for _, test := range []struct {
		name  string
		entry archive.Entry
		code  string
	}{
		{"foreign", archive.Entry{Path: "foreign", Kind: archive.Regular}, "admission-archive-invalid"},
		{"executable", archive.Entry{Path: f.profile.Binary, Kind: archive.Regular, Size: 1, SHA256: strings.Repeat("a", 64), Executable: true}, "admission-executable-digest-mismatch"},
		{"missing", archive.Entry{Path: "LICENSE", Kind: archive.Regular}, "admission-archive-invalid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if checkErr := verifyArchiveEntries([]archive.Entry{test.entry}, record, f.profile.Binary); failureCode(checkErr) != test.code {
				t.Fatalf("invalid entry accepted: %v", checkErr)
			}
		})
	}
}

func TestNativeIndexRecheckRefusesReplacedOrMalformedEvidence(t *testing.T) {
	for _, data := range []string{"invalid", `{"schema":1}`, `{}`} {
		t.Run(data, func(t *testing.T) {
			f := nativeFixture(t)
			root, err := os.OpenRoot(f.evidence)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			writeFixture(t, filepath.Join(f.evidence, indexFilename), []byte(data))
			record := asset{Filename: indexFilename, Size: int64(len(data)), SHA256: digestBytes([]byte(data))}
			if checkErr := recheckIndex(root, f.index, record); checkErr == nil {
				t.Fatal("replaced or malformed index accepted")
			}
			record.SHA256 = strings.Repeat("d", 64)
			if checkErr := recheckIndex(root, f.index, record); checkErr == nil {
				t.Fatal("changed index digest accepted")
			}
		})
	}
}

func TestNativeEvidenceRefusesUnpassedSmokesAndForeignSBOM(t *testing.T) {
	for _, kind := range []string{"smokes", "sbom-type", "sbom-subject"} {
		t.Run(kind, func(t *testing.T) {
			f := nativeFixture(t)
			want := "admission-sbom-foreign-subject"
			if kind == "smokes" {
				fixtureJSON(t, filepath.Join(f.evidence, inventoryFilename), buildInventory{Schema: "raes-go-build-inventory/v1", Release: f.identity, Policy: f.policy, Subjects: f.index.Subjects})
				want = "admission-inventory-subject-mismatch"
			} else {
				data := []byte(`{"bomFormat":"foreign"}`)
				if kind == "sbom-type" {
					data = []byte(`{"bomFormat":1}`)
				}
				writeFixture(t, filepath.Join(f.evidence, f.index.Subjects[0].File.Filename+".cdx.json"), data)
			}
			f.reindex(t)
			if assets, err := f.verify(); assets != nil || failureCode(err) != want {
				t.Fatalf("invalid %s admitted: %v, %v", kind, assets, err)
			}
		})
	}
}
