package conformance

import (
	"context"
	"errors"
	"os"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/archive"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type probeArchive struct {
	admission.MaterializationCompiler
	*archive.Archive

	directory string
	mu        sync.Mutex
	removed   bool
}

func newProbeArchive(compiler admission.MaterializationCompiler, parent string) (*probeArchive, error) {
	if compiler == nil {
		return nil, invalid()
	}
	directory, err := os.MkdirTemp(parent, "raes-target-conformance-")
	if err != nil {
		return nil, err
	}
	persistent, err := archive.Open(directory, compiler)
	if err != nil {
		return nil, errors.Join(err, os.Remove(directory))
	}
	return &probeArchive{MaterializationCompiler: compiler, Archive: persistent, directory: directory}, nil
}

func (a *probeArchive) remove() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.removed {
		return nil
	}
	if err := a.Close(); err != nil {
		return err
	}
	if err := os.RemoveAll(a.directory); err != nil {
		return err
	}
	a.removed = true
	return nil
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
