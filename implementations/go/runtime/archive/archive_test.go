package archive

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

type archiveCompilerReference struct{ Document, FullDocument json.RawMessage }

func (c archiveCompilerReference) CompileMaterialization(request admission.MaterializationCompileRequest) (admission.MaterializationCompilation, error) {
	return admission.MaterializationCompilation{SourceSHA256: digest.SHA256(request.Source), Document: c.Document, FullDocument: c.FullDocument}, nil
}
func (archiveCompilerReference) NormalizeMaterializationNode(admission.MaterializationNodeProjection) (json.RawMessage, error) {
	return nil, invalid()
}
func archiveFixture(t *testing.T) (*Archive, []byte) {
	t.Helper()
	raw, err := os.ReadFile("../../contract/admission/testdata/materialization-archive.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		SDL          string          `json:"SDL"`
		Document     json.RawMessage `json:"Document"`
		FullDocument json.RawMessage `json:"FullDocument"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	archive, err := Open(t.TempDir(), archiveCompilerReference{reference.Document, reference.FullDocument})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := archive.Close(); err != nil {
			t.Error(err)
		}
	})
	return archive, []byte(reference.SDL)
}
func TestArchiveUsesProtectedImmutableReferenceBytes(t *testing.T) {
	archive, source := archiveFixture(t)
	record, err := archive.PublishMaterialization(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	read, err := archive.ReadMaterialization(t.Context(), record)
	if err != nil {
		t.Fatal(err)
	}
	if len(read) == 0 {
		t.Fatal("archive read no protected source")
	}
	second, err := archive.PublishMaterialization(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if string(recordJSON(t, record)) != string(recordJSON(t, second)) {
		t.Fatal("identical publication changed the record")
	}
	doc := document(record)
	reference := mapValue(doc, "reference")
	if reference["ref_digest"] != "sha256:d31ab0c07b725714197101f84422cc1fead1ef978d8096ec8ebd9563cf244319" {
		t.Fatal("materialization semantic identity changed")
	}
	path := stringValue(reference, "ref_path")
	if err = archive.state.root.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err = archive.ReadMaterialization(t.Context(), record); err == nil {
		t.Fatal("unprotected archive bytes were admitted")
	}
}
func TestArchiveRejectsTraversalAndSymlinkSubstitution(t *testing.T) {
	archive, source := archiveFixture(t)
	record, err := archive.PublishMaterialization(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	doc := document(record)
	mapValue(doc, "reference")["ref_path"] = "../../outside.sdl"
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	forged := record
	if err = json.Unmarshal(raw, &forged); err != nil {
		t.Fatal(err)
	}
	if _, err = archive.ReadMaterialization(t.Context(), forged); err == nil {
		t.Fatal("archive accepted traversal")
	}
	if err = archive.state.root.Rename("runs/run-1/attestations", "runs/run-1/retained"); err != nil {
		t.Fatal(err)
	}
	if err = archive.state.root.Symlink("retained", "runs/run-1/attestations"); err != nil {
		t.Fatal(err)
	}
	if _, err = archive.ReadMaterialization(t.Context(), record); err == nil {
		t.Fatal("archive followed a substituted directory link")
	}
}

func TestArchiveCloseKeepsDurableFilesAndRejectsClosedAccess(t *testing.T) {
	a, source := archiveFixture(t)
	record, err := a.PublishMaterialization(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	directory := a.state.directory
	compiler := a.state.MaterializationCompiler
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = a.ReadMaterialization(t.Context(), record); err == nil {
		t.Fatal("closed archive read bytes")
	}
	reopened, err := Open(directory, compiler)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if checkErr := reopened.Close(); checkErr != nil {
			t.Error(checkErr)
		}
	}()
	if _, err = reopened.ReadMaterialization(t.Context(), record); err != nil {
		t.Fatalf("archive files did not survive close: %v", err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
}
func recordJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestArchivePreservesReferenceMaterializationInputLimit(t *testing.T) {
	archive, source := archiveFixture(t)
	// A YAML comment keeps the admitted scenario unchanged while crossing the
	// reference materialization limit, below the general SDL parser's limit.
	source = append(source, '\n', '#')
	source = append(source, bytes.Repeat([]byte("x"), (4<<20)+1-len(source))...)
	if _, err := archive.PublishMaterialization(t.Context(), source); err == nil {
		t.Fatal("archive accepted more than the reference 4 MiB materialization input limit")
	}
}
