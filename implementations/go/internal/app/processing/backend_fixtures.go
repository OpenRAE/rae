package processing

import (
	"context"
	"io/fs"

	"github.com/OpenRAE/rae/implementations/go/conformance"
)

// BackendFixturesRequest selects the published fixture and profile corpora.
// A nil filesystem selects its embedded corpus.
type BackendFixturesRequest struct {
	Release  string
	Profile  string
	Fixtures fs.FS
	Profiles fs.FS
}

// CheckBackendFixtures checks pure contract fixtures without running a backend.
func CheckBackendFixtures(ctx context.Context, request BackendFixturesRequest) (ConformanceReport, error) {
	if err := ctx.Err(); err != nil {
		return ConformanceReport{}, err
	}
	owner, err := checker(request.Release)
	if err != nil {
		return ConformanceReport{}, err
	}
	report, err := owner.CheckFixtures(conformance.Fixtures{Profile: request.Profile, Fixtures: request.Fixtures, Profiles: request.Profiles})
	if err != nil {
		return ConformanceReport{}, err
	}
	if err = ctx.Err(); err != nil {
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
