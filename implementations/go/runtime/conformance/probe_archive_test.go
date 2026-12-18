package conformance

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type archiveCompilerReference struct{ Document, FullDocument json.RawMessage }

func (c archiveCompilerReference) CompileMaterialization(request admission.MaterializationCompileRequest) (admission.MaterializationCompilation, error) {
	return admission.MaterializationCompilation{SourceSHA256: digest.SHA256(request.Source), Document: c.Document, FullDocument: c.FullDocument}, nil
}
func (archiveCompilerReference) NormalizeMaterializationNode(admission.MaterializationNodeProjection) (json.RawMessage, error) {
	return nil, invalid()
}
func archiveFixture(t *testing.T) (*probeArchive, []byte) {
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
	archive, err := newProbeArchive(archiveCompilerReference{reference.Document, reference.FullDocument}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := archive.remove(); err != nil {
			t.Error(err)
		}
	})
	return archive, []byte(reference.SDL)
}
func TestProbeArchiveUsesProtectedImmutableReferenceBytes(t *testing.T) {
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
	if !equalValue(document(record), document(second)) {
		t.Fatal("identical publication changed the record")
	}
	doc := document(record)
	reference := mapValue(doc, "reference")
	if reference["ref_digest"] != "sha256:d31ab0c07b725714197101f84422cc1fead1ef978d8096ec8ebd9563cf244319" {
		t.Fatal("materialization semantic identity changed")
	}
	path := stringValue(reference, "ref_path")
	if err = probeArchiveRoot(t, archive).Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err = archive.ReadMaterialization(t.Context(), record); err == nil {
		t.Fatal("unprotected archive bytes were admitted")
	}
}
func TestProbeArchiveRejectsTraversalAndSymlinkSubstitution(t *testing.T) {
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
	if err = probeArchiveRoot(t, archive).Rename("runs/run-1/attestations", "runs/run-1/retained"); err != nil {
		t.Fatal(err)
	}
	if err = probeArchiveRoot(t, archive).Symlink("retained", "runs/run-1/attestations"); err != nil {
		t.Fatal(err)
	}
	if _, err = archive.ReadMaterialization(t.Context(), record); err == nil {
		t.Fatal("archive followed a substituted directory link")
	}
}

type closeProbeRuntime struct {
	control.ControlPlane

	refuse bool
}

func (p *closeProbeRuntime) Close() error {
	if p.refuse {
		return invalid()
	}
	return nil
}
func TestProbeArchiveIsRetainedUntilEveryRuntimeCloses(t *testing.T) {
	archive, _ := archiveFixture(t)
	plane := &closeProbeRuntime{refuse: true}
	owner := probeRuntimeOwner{archive: archive, runtimes: []control.ControlPlane{plane}}
	if err := owner.close(t.Context()); err == nil {
		t.Fatal("unresolved runtime close was hidden")
	}
	if _, err := os.Stat(archive.directory); err != nil {
		t.Fatal("archive was removed while a runtime retained it")
	}
	plane.refuse = false
	if err := owner.close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(archive.directory); !os.IsNotExist(err) {
		t.Fatal("closed probe archive was not removed")
	}
}
func TestProbeArchiveRequiresAnExplicitCompiler(t *testing.T) {
	if _, err := newProbeArchive(nil, t.TempDir()); err == nil {
		t.Fatal("archive manufactured compiler authority")
	}
}

func TestNegotiatedMaterializationGetsFreshTargetBoundScopes(t *testing.T) {
	target := policyTarget(t)
	if materializationProbeScope(target) != nil {
		t.Fatal("an unnegotiated target acquired a reporting scope")
	}
	versions, _ := target.Manifest.SupportedContractVersions.Value()
	versions = append(versions, "backend-materialization-attestation-v1")
	raw, err := json.Marshal(versions)
	if err != nil {
		t.Fatal(err)
	}
	if err = target.Manifest.SupportedContractVersions.UnmarshalJSON(raw); err != nil {
		t.Fatal(err)
	}
	first, second := materializationProbeScope(target), materializationProbeScope(target)
	if first == nil || second == nil || first.RunID == nil || second.RunID == nil || *first.RunID == *second.RunID || first.TargetName == nil || *first.TargetName != targetName(target) {
		t.Fatal("probe scopes were reused or detached from their target")
	}
}

func TestProbeArchiveRejectsAnInvalidRecordBeforeReading(t *testing.T) {
	archive, source := archiveFixture(t)
	record, err := archive.PublishMaterialization(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	doc := document(record)
	mapValue(mapValue(doc, "artifact"), "checksum")["algorithm"] = "sha512"
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	if _, err = archive.ReadMaterialization(t.Context(), record); err == nil {
		t.Fatal("an invalid checksum contract acquired protected archive bytes")
	}
}

func probeArchiveRoot(t *testing.T, archive *probeArchive) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(archive.directory)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	return root
}
