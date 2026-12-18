package archive

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func TestArchiveZeroValuesFailClosed(t *testing.T) {
	for _, archive := range []*Archive{nil, {}} {
		if _, err := archive.PublishMaterialization(t.Context(), []byte("name: empty")); err == nil {
			t.Fatal("zero archive published")
		}
		if _, err := archive.ReadMaterialization(t.Context(), binding.MaterializationArchiveRecordV1{}); err == nil {
			t.Fatal("zero archive read")
		}
		if err := archive.Close(); err != nil || archive.ArchivedMaterializationSDL() != nil {
			t.Fatal("zero archive retained mutable state")
		}
	}
}

func TestArchiveInvalidRootsFailClosed(t *testing.T) {
	compiler := archiveCompilerReference{}
	file := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{"", file, filepath.Join(file, "nested")} {
		if archive, err := Open(root, compiler); err == nil || archive != nil {
			t.Fatalf("invalid root %q opened an archive", root)
		}
	}
	if _, err := Open(t.TempDir(), nil); err == nil {
		t.Fatal("archive opened without a compiler")
	}
	link := filepath.Join(t.TempDir(), "archive-link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if archive, err := Open(link, compiler); err == nil || archive != nil {
		t.Fatal("archive followed a substituted root link")
	}
}

func TestArchiveRejectsInvalidSourceAndProvenanceBeforePublication(t *testing.T) {
	archive, source := archiveFixture(t)
	for _, raw := range [][]byte{nil, []byte("["), []byte("name: no-provenance\nnodes: {}\n")} {
		if _, err := archive.PublishMaterialization(t.Context(), raw); err == nil {
			t.Fatalf("invalid source was published: %q", raw)
		}
	}
	parsed, err := sdl.ParseWithContext(t.Context(), source, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct{ field, value string }{
		{"run_id", "../foreign"}, {"attestation_id", ""}, {"recorded_at", "invalid"},
	} {
		doc := document(parsed.Document())
		mapValue(doc, "materialization_provenance")[row.field] = row.value
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := archive.PublishMaterialization(t.Context(), raw); err == nil {
			t.Fatalf("invalid provenance %s was published", row.field)
		}
	}
}

func TestArchiveCancellationAndClosedPublicationRetainNoAuthority(t *testing.T) {
	archive, source := archiveFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := archive.PublishMaterialization(ctx, source); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled publication: %v", err)
	}
	if _, err := archive.ReadMaterialization(ctx, binding.MaterializationArchiveRecordV1{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read: %v", err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := archive.PublishMaterialization(t.Context(), source); err == nil {
		t.Fatal("closed archive published a new artifact")
	}
}

func TestArchiveRejectsChangedBytesEvenWhenTheirLengthAndModeMatch(t *testing.T) {
	archive, source := archiveFixture(t)
	record, err := archive.PublishMaterialization(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	path := stringValue(mapValue(document(record), "reference"), "ref_path")
	file, err := archive.state.root.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.WriteAt([]byte("X"), 0); err != nil {
		t.Error(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = archive.ReadMaterialization(t.Context(), record); err == nil {
		t.Fatal("same-sized changed archive bytes satisfied the retained checksum")
	}
}
