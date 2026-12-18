// Package archive retains immutable materialization artifacts in protected local storage.
package archive

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// Match the reference archive materialization limit, independently of the
// general SDL parser limit.
const materializationMaxBytes = 4 << 20

var archiveLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

// Archive retains immutable, admitted materialization artifacts in a protected directory.
type Archive struct{ state *archiveState }

type archiveState struct {
	admission.MaterializationCompiler

	root      *os.Root
	directory string
	mu        sync.Mutex
	closed    bool
}

// Open opens or creates a persistent archive. Closing it retains its artifacts.
func Open(outputDir string, compiler admission.MaterializationCompiler) (*Archive, error) {
	if compiler == nil || outputDir == "" {
		return nil, invalid()
	}
	if !host.supported {
		return nil, archiveFailure(errors.ErrUnsupported, false)
	}
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return nil, archiveFailure(err, false)
	}
	before, err := os.Lstat(outputDir)
	if err != nil {
		return nil, archiveFailure(err, false)
	}
	if !before.IsDir() {
		return nil, archiveFailure(os.ErrInvalid, true)
	}
	root, err := os.OpenRoot(outputDir)
	if err != nil {
		return nil, archiveFailure(err, false)
	}
	actual, statErr := root.Stat(".")
	after, entryErr := os.Lstat(outputDir)
	if statErr != nil || entryErr != nil || !after.IsDir() || !os.SameFile(before, actual) || !os.SameFile(after, actual) {
		return nil, errors.Join(archiveFailure(os.ErrInvalid, true), archiveFailure(root.Close(), false))
	}
	return &Archive{state: &archiveState{MaterializationCompiler: compiler, root: root, directory: outputDir}}, nil
}

// PublishMaterialization validates and renders source before immutable publication.
func (a *Archive) PublishMaterialization(ctx context.Context, source []byte) (binding.MaterializationArchiveRecordV1, error) {
	if a == nil || a.state == nil {
		return binding.MaterializationArchiveRecordV1{}, invalid()
	}
	return a.state.PublishMaterialization(ctx, source)
}

// ReadMaterialization resolves protected bytes with the record's exact digest.
func (a *Archive) ReadMaterialization(ctx context.Context, record binding.MaterializationArchiveRecordV1) ([]byte, error) {
	if a == nil || a.state == nil {
		return nil, invalid()
	}
	return a.state.ReadMaterialization(ctx, record)
}

// Close releases the archive handle without deleting retained artifacts.
func (a *Archive) Close() error {
	if a == nil || a.state == nil {
		return nil
	}
	s := a.state
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	if err := s.root.Close(); err != nil {
		return archiveFailure(err, false)
	}
	s.closed = true
	return nil
}

// ArchivedMaterializationSDL returns no mutable last-read state.
func (*Archive) ArchivedMaterializationSDL() []byte {
	// A record's protected bytes come from ReadMaterialization. Runtime supplies
	// them to its record-specific admission context, rather than a mutable last read.
	return nil
}
func (a *archiveState) PublishMaterialization(ctx context.Context, source []byte) (binding.MaterializationArchiveRecordV1, error) {
	if err := canceled(ctx); err != nil {
		return binding.MaterializationArchiveRecordV1{}, err
	}
	if len(source) == 0 || int64(len(source)) > materializationMaxBytes {
		return binding.MaterializationArchiveRecordV1{}, invalid()
	}
	scenario, err := sdl.ParseWithContext(ctx, source, sdl.DefaultParseOptions())
	if err != nil {
		return binding.MaterializationArchiveRecordV1{}, invalid()
	}
	provenance := mapValue(scenario.Document(), "materialization_provenance")
	if provenance == nil {
		return binding.MaterializationArchiveRecordV1{}, invalid()
	}
	run, id := stringValue(provenance, "run_id"), stringValue(provenance, "attestation_id")
	if !archiveLabel.MatchString(run) || !archiveLabel.MatchString(id) {
		return binding.MaterializationArchiveRecordV1{}, invalid()
	}
	rendered, err := sdl.RenderSource(ctx, scenario)
	if err != nil || int64(len(rendered)) > materializationMaxBytes {
		return binding.MaterializationArchiveRecordV1{}, invalid()
	}
	semantic, err := sdl.CanonicalDigest(scenario)
	if err != nil {
		return binding.MaterializationArchiveRecordV1{}, invalid()
	}
	record, err := a.archiveRecord(provenance, rendered, semantic)
	if err != nil {
		return record, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return record, archiveFailure(os.ErrClosed, true)
	}
	directory, err := a.directoryFor(run, true)
	if err != nil {
		return record, err
	}
	publishErr := publishArchiveBytes(directory, id+".sdl", rendered)
	closeErr := archiveFailure(directory.Close(), false)
	return record, errors.Join(publishErr, closeErr)
}
func (a *archiveState) archiveRecord(provenance map[string]any, source []byte, semantic string) (binding.MaterializationArchiveRecordV1, error) {
	var record binding.MaterializationArchiveRecordV1
	timestamp, err := time.Parse(time.RFC3339Nano, stringValue(provenance, "recorded_at"))
	if err != nil {
		return record, invalid()
	}
	created := timestamp.Format("2006-01-02T15:04:05")
	if timestamp.Nanosecond()/1000 != 0 {
		created += timestamp.Format(".000000")
	}
	created += timestamp.Format("-07:00")
	run, id := stringValue(provenance, "run_id"), stringValue(provenance, "attestation_id")
	checksum := strings.TrimPrefix(digest.SHA256(source), "sha256:")
	doc := map[string]any{"reference": map[string]any{"ref_id": id, "ref_digest": semantic, "ref_path": "runs/" + run + "/attestations/" + id + ".sdl"}, "artifact": map[string]any{"artifact_id": id, "role": "materialization-attestation", "media_type": "application/vnd.raes.sdl+yaml", "uri": "urn:sha256:" + checksum, "checksum": map[string]any{"algorithm": "sha256", "value": checksum}, "size_bytes": len(source), "created_at": created, "source": stringValue(mapValue(provenance, "producer"), "name"), "sensitivity": "restricted"}, "run_id": run, "operation_id": provenance["operation_id"]}
	if provenance["inventory"] != nil {
		doc["inventory"] = provenance["inventory"]
	}
	raw, err := admittedBytes(doc)
	if err != nil {
		return record, err
	}
	schemas, err := liveSchemas()
	if err != nil {
		return record, err
	}
	defaulted, err := schemas.Defaulted(materializationArchiveContract, raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
	if err != nil {
		return record, err
	}
	raw, err = admittedBytes(defaulted)
	if err != nil {
		return record, err
	}
	owner, err := liveAdmission()
	if err != nil {
		return record, err
	}
	witness := archiveBytesContext{MaterializationCompiler: a.MaterializationCompiler, source: source}
	if _, err = owner.Validate(materializationArchiveContract, raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, witness); err != nil {
		return record, err
	}
	err = json.Unmarshal(raw, &record)
	return record, err
}

type archiveBytesContext struct {
	admission.MaterializationCompiler

	source []byte
}

func (w archiveBytesContext) ArchivedMaterializationSDL() []byte { return slices.Clone(w.source) }
func (a *archiveState) ReadMaterialization(ctx context.Context, record binding.MaterializationArchiveRecordV1) ([]byte, error) {
	if err := canceled(ctx); err != nil {
		return nil, err
	}
	raw, err := admittedBytes(record)
	if err != nil {
		return nil, err
	}
	schemas, err := liveSchemas()
	if err != nil {
		return nil, err
	}
	if err = schemas.CheckSchema(materializationArchiveContract, raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}); err != nil {
		return nil, archiveFailure(err, true)
	}
	doc := document(record)
	run := stringValue(doc, "run_id")
	ref := mapValue(doc, "reference")
	id := stringValue(ref, "ref_id")
	if !archiveLabel.MatchString(run) || !archiveLabel.MatchString(id) || ref["ref_path"] != "runs/"+run+"/attestations/"+id+".sdl" {
		return nil, archiveFailure(os.ErrInvalid, true)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil, archiveFailure(os.ErrClosed, true)
	}
	directory, err := a.directoryFor(run, false)
	if err != nil {
		return nil, err
	}
	data, readErr := readArchiveBytes(directory, id+".sdl")
	closeErr := archiveFailure(directory.Close(), true)
	if err = errors.Join(readErr, closeErr); err != nil {
		return nil, err
	}
	artifact := mapValue(doc, "artifact")
	if int64(len(data)) != stringNumber(artifact["size_bytes"]) || strings.TrimPrefix(digest.SHA256(data), "sha256:") != stringValue(mapValue(artifact, "checksum"), "value") {
		return nil, archiveFailure(os.ErrInvalid, true)
	}
	return data, nil
}
func archiveFailure(err error, retained bool) error {
	if err == nil {
		return nil
	}
	if retained && (errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrInvalid) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR)) {
		return fault.New(fault.EvidenceIntegrity, "runtime-protected-archive-invalid", nil)
	}
	return fault.New(fault.Operational, "runtime-protected-archive-unavailable", nil)
}
