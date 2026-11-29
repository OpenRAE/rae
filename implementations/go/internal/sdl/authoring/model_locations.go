package authoring

import (
	"errors"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// sourceLocatedModelError gives each model finding the range of its nearest
// authored value. It does not change the refusal or its category.
type sourceLocatedModelError struct {
	cause    error
	findings []source.Diagnostic
}

func (e *sourceLocatedModelError) Error() string { return e.cause.Error() }
func (e *sourceLocatedModelError) Unwrap() error { return e.cause }

// SourceDiagnostics returns copies of the located findings.
func (e *sourceLocatedModelError) SourceDiagnostics() []source.Diagnostic {
	return copySourceDiagnostics(e.findings)
}

// locateModelFindings locates the findings of a model refusal in its source.
// Other errors return unchanged.
func locateModelFindings(err error, parsed *source.Document) error {
	var model *modelError
	if parsed == nil || !errors.As(err, &model) {
		return err
	}
	var located []source.Diagnostic
	for _, finding := range model.SourceDiagnostics() {
		if finding.Range == (source.Range{}) {
			finding.Range = parsed.NearestRange(finding.Pointer)
		}
		if !slices.ContainsFunc(located, func(seen source.Diagnostic) bool {
			return seen.Code == finding.Code && seen.Pointer == finding.Pointer && seen.Range == finding.Range
		}) {
			located = append(located, finding)
		}
	}
	return &sourceLocatedModelError{cause: err, findings: located}
}
