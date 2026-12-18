package conformance

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func TestArchiveBoundaryRejectsInvalidSourceAndClosedOwnership(t *testing.T) {
	archive, source := archiveFixture(t)
	for _, input := range [][]byte{nil, []byte("name: ["), []byte("name: no-provenance\nnodes: {}\n"), make([]byte, sdl.DefaultLimits().MaxInputBytes+1)} {
		if _, err := archive.PublishMaterialization(t.Context(), input); err == nil {
			t.Fatal("invalid source entered the protected archive")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := archive.PublishMaterialization(ctx, source); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled publication touched archive ownership")
	}
	if _, err := archive.ReadMaterialization(ctx, binding.MaterializationArchiveRecordV1{}); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled read touched archive ownership")
	}
	record, err := archive.PublishMaterialization(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if archive.ArchivedMaterializationSDL() != nil {
		t.Fatal("mutable last-read bytes replaced record-specific evidence")
	}
	if err = archive.remove(); err != nil {
		t.Fatal(err)
	}
	if _, err = archive.ReadMaterialization(t.Context(), record); err == nil {
		t.Fatal("closed archive supplied retained evidence")
	}
	if _, err = archive.PublishMaterialization(t.Context(), source); err == nil {
		t.Fatal("closed ownership accepted publication")
	}
}

func TestArchiveBoundaryDetectsSameSizeByteReplacement(t *testing.T) {
	archive, source := archiveFixture(t)
	record, err := archive.PublishMaterialization(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	path := stringValue(mapValue(document(record), "reference"), "ref_path")
	protected, err := probeArchiveRoot(t, archive).ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(protected), "name:", "nAme:", 1)
	if changed == string(protected) {
		t.Fatal("fixture did not contain a replaceable name")
	}
	file, err := probeArchiveRoot(t, archive).OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := file.WriteString(changed)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatal("fixture replacement failed")
	}
	if _, err = archive.ReadMaterialization(t.Context(), record); err == nil {
		t.Fatal("same-size archive replacement passed checksum verification")
	}
}
