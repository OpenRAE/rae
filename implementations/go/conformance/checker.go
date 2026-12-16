package conformance

import (
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/concept"
	"github.com/OpenRAE/rae/implementations/go/contract/profile"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

// Checker runs the conformance checks with the published contract owners.
// It is safe for concurrent use. Keep it for reuse: construction compiles
// the published schemas.
type Checker struct {
	version   string
	schemas   *validation.Validator
	admission *admission.Validator
	profiles  *profile.Profiles
	authority *concept.Authority
}

// NewChecker loads the published contract owners. The version identifies
// the producer of the reports, for example the release version.
func NewChecker(version string) (*Checker, error) {
	if version == "" {
		return nil, fault.New(fault.InvalidInput, "conformance-version-required", nil)
	}
	schemas, err := validation.New(nil)
	if err != nil {
		return nil, err
	}
	owner, err := admission.NewWithSchemas(schemas)
	if err != nil {
		return nil, err
	}
	profiles, err := profile.Load(schemas)
	if err != nil {
		return nil, err
	}
	authority, err := concept.Load(schemas)
	if err != nil {
		return nil, err
	}
	return &Checker{version: version, schemas: schemas, admission: owner, profiles: profiles, authority: authority}, nil
}

// EncodeReport validates the report and writes its machine-readable JSON
// form. A report that claims more than its evidence shows is an InvalidInput
// fault.
func (c *Checker) EncodeReport(r Report) ([]byte, error) {
	if err := c.ValidateReport(r); err != nil {
		return nil, err
	}
	return encodeReport(r, c.version)
}
