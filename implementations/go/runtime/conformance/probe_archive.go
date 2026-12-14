package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

var archiveLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

type probeArchive struct {
	admission.MaterializationCompiler

	root            *os.Root
	directory       string
	mu              sync.Mutex
	closed, removed bool
}

func newProbeArchive(compiler admission.MaterializationCompiler, parent string) (*probeArchive, error) {
	if compiler == nil {
		return nil, invalid()
	}
	directory, err := os.MkdirTemp(parent, "raes-target-conformance-")
	if err != nil {
		return nil, archiveFailure(err, false)
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, errors.Join(archiveFailure(err, false), archiveFailure(os.Remove(directory), false))
	}
	return &probeArchive{MaterializationCompiler: compiler, root: root, directory: directory}, nil
}
func (*probeArchive) ArchivedMaterializationSDL() []byte {
	// A record's protected bytes come from ReadMaterialization. Runtime supplies
	// them to its record-specific admission context, rather than a mutable last read.
	return nil
}
func (a *probeArchive) PublishMaterialization(ctx context.Context, source []byte) (binding.MaterializationArchiveRecordV1, error) {
	if err := canceled(ctx); err != nil {
		return binding.MaterializationArchiveRecordV1{}, err
	}
	if len(source) == 0 || int64(len(source)) > sdl.DefaultLimits().MaxInputBytes {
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
	if err != nil || int64(len(rendered)) > sdl.DefaultLimits().MaxInputBytes {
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
func (a *probeArchive) archiveRecord(provenance map[string]any, source []byte, semantic string) (binding.MaterializationArchiveRecordV1, error) {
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
	defaulted, err := schemas.Defaulted("materialization-archive-record-v1", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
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
	if _, err = owner.Validate("materialization-archive-record-v1", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, witness); err != nil {
		return record, err
	}
	return record, json.Unmarshal(raw, &record)
}

type archiveBytesContext struct {
	admission.MaterializationCompiler

	source []byte
}

func (w archiveBytesContext) ArchivedMaterializationSDL() []byte { return slices.Clone(w.source) }
func (a *probeArchive) ReadMaterialization(ctx context.Context, record binding.MaterializationArchiveRecordV1) ([]byte, error) {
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
	if err = schemas.CheckSchema("materialization-archive-record-v1", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}); err != nil {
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
func (a *probeArchive) remove() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.removed {
		return nil
	}
	if !a.closed {
		if err := a.root.RemoveAll("runs"); err != nil {
			return archiveFailure(err, false)
		}
		if err := a.root.Close(); err != nil {
			return archiveFailure(err, false)
		}
		a.closed = true
	}
	if err := os.Remove(a.directory); err != nil {
		return archiveFailure(err, false)
	}
	a.removed = true
	return nil
}
func archiveFailure(err error, retained bool) error {
	if err == nil {
		return nil
	}
	if retained {
		return fault.New(fault.EvidenceIntegrity, "conformance-protected-archive-invalid", nil)
	}
	return fault.New(fault.Operational, "conformance-protected-archive-unavailable", nil)
}

type probeRuntimeOwner struct {
	scope    *planning.Scope
	archive  *probeArchive
	runtimes []control.ControlPlane
}

func (p *probeRuntimeOwner) close(ctx context.Context) error {
	var failures []error
	for _, runtime := range p.runtimes {
		if err := closeProbe(ctx, runtime); err != nil {
			failures = append(failures, err)
		}
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	if p.archive != nil {
		return p.archive.remove()
	}
	return nil
}
func (p *probeRuntimeOwner) open(ctx context.Context, target Target, options control.Options) (control.ControlPlane, error) { //nolint:ireturn // The approved runtime constructor returns its sealed interface.
	return p.openSeeded(ctx, target, options, nil)
}
func (p *probeRuntimeOwner) openSeeded(ctx context.Context, target Target, options control.Options, fixture *binding.RuntimeSnapshotV1) (control.ControlPlane, error) { //nolint:ireturn // The approved runtime constructor returns its sealed interface.
	if fixture != nil && options.Scheduling != nil {
		return nil, invalid()
	}
	if options.Store == nil {
		options.Store = store.NewMemory()
	}
	if p.scope != nil {
		if p.archive == nil {
			compiler := probeMaterializationCompiler(options)
			var err error
			p.archive, err = newProbeArchive(compiler, "")
			if err != nil {
				return nil, err
			}
		}
		options.RunScope = "run:" + *p.scope.RunID
		options.MaterializationArchive = probeArchiveContext(p.archive)
	}
	owner, err := openProbe(ctx, target, options, nil)
	if err != nil {
		return nil, err
	}
	p.runtimes = append(p.runtimes, owner.plane)
	if fixture != nil {
		if err = seedProbeSnapshot(ctx, options, *fixture); err != nil {
			return nil, err
		}
	}
	return owner.plane, nil
}
func probeMaterializationCompiler(options control.Options) admission.MaterializationCompiler { //nolint:ireturn // Preserve the explicitly supplied compiler protocol.
	if options.Materialization != nil {
		return options.Materialization
	}
	if options.MaterializationInventory != nil {
		return options.MaterializationInventory
	}
	return options.MaterializationArchive
}
func probeArchiveContext(archive *probeArchive) admission.MaterializationArchiveContext { //nolint:ireturn // Preserve the archive and optional augmentation compiler protocols.
	if compiler, ok := archive.MaterializationCompiler.(control.AugmentationContentCompiler); ok {
		return struct {
			*probeArchive
			control.AugmentationContentCompiler
		}{archive, compiler}
	}
	return archive
}
