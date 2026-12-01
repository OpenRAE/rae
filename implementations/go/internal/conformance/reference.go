package conformance

import (
	"context"
	"errors"
	"fmt"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// referenceProcessor composes the SDL parser, the compiler and the planner.
type referenceProcessor struct{ version string }

// ReferenceProcessor returns the repository reference processor with the
// manifest of the given release version.
func ReferenceProcessor(version string) Processor { //nolint:ireturn // The suite accepts any explicitly selected processor.
	return referenceProcessor{version: version}
}

func (r referenceProcessor) Manifest() (binding.ProcessorManifestV2, error) {
	return processor.Manifest(r.version, nil)
}

// Realize parses, compiles and plans one source. A semantic validation
// refusal is not a parse refusal.
func (r referenceProcessor) Realize(ctx context.Context, source []byte, backend binding.BackendManifestV2) (Realization, error) {
	scenario, err := sdl.ParseWithContext(ctx, source, sdl.DefaultParseOptions())
	if err != nil {
		if ctx.Err() != nil {
			return Realization{}, err
		}
		if carrier, ok := errors.AsType[diagnostic.Error](err); ok && carrier.Code() == "sdl-semantic-invalid" {
			return Realization{}, err
		}
		return Realization{}, fmt.Errorf("%w: %w", ErrParseRefused, err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		return Realization{}, err
	}
	planned, err := planning.PlanWithManifest(compiled, backend, planning.Options{})
	if err != nil {
		return Realization{}, err
	}
	return Realization{Compilation: compiled.Diagnostics(), Planning: planned.Diagnostics, Plan: planned.Plan}, nil
}

// ReferenceBackend returns the reference dry-run backend manifest with the
// given release version. It is a planning target, not evidence that a
// backend ran.
func ReferenceBackend(version string) (binding.BackendManifestV2, error) {
	return stub.ManifestWithVersion(stub.DefaultOptions(), version)
}
