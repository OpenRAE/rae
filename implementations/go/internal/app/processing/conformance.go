package processing

import (
	"context"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

// ConformanceRequest selects the processor features to check and the
// planning target. A nil Features selects compilation and planning. A nil
// Manifest selects the reference dry-run target. No backend runs.
type ConformanceRequest struct {
	Release  string
	Features []string
	Manifest *binding.BackendManifestV2
}

// ConformanceReport holds both renderings of one validated report.
type ConformanceReport struct {
	JSON   []byte
	Text   string
	Passed bool
}

// checkers holds one immutable checker per release; construction compiles
// the published schemas.
var checkers = struct { //nolint:gochecknoglobals // Process-wide cache of immutable owners.
	sync.Mutex

	byRelease map[string]*conformance.Checker
}{byRelease: map[string]*conformance.Checker{}}

func checker(release string) (*conformance.Checker, error) {
	checkers.Lock()
	defer checkers.Unlock()
	if loaded, ok := checkers.byRelease[release]; ok {
		return loaded, nil
	}
	created, err := conformance.NewChecker(release)
	if err != nil {
		return nil, err
	}
	checkers.byRelease[release] = created
	return created, nil
}

// CheckConformance checks the reference processor with the finite positive
// and negative SDL inputs of the suite. Unverified features stay unsupported.
func CheckConformance(ctx context.Context, request ConformanceRequest) (ConformanceReport, error) {
	owner, err := checker(request.Release)
	if err != nil {
		return ConformanceReport{}, err
	}
	target := conformance.ProcessorRequest{Features: request.Features}
	if request.Manifest != nil {
		target.Backend = *request.Manifest
	} else if target.Backend, err = DefaultManifest(request.Release); err != nil {
		return ConformanceReport{}, err
	}
	report, err := owner.CheckProcessor(ctx, conformance.ReferenceProcessor(request.Release), target)
	if err != nil {
		return ConformanceReport{}, err
	}
	encoded, err := owner.EncodeReport(report)
	if err != nil {
		return ConformanceReport{}, err
	}
	text, err := owner.EncodeText(report)
	if err != nil {
		return ConformanceReport{}, err
	}
	return ConformanceReport{JSON: encoded, Text: text, Passed: report.Passed}, nil
}
