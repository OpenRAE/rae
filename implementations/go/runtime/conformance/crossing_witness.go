package conformance

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type crossingWitness struct {
	records    [][]byte
	validation control.CrossingValidation
}

func (w crossingWitness) CrossingOccurrences() [][]byte { return w.records }
func (w crossingWitness) CrossingSubjects() [][]byte {
	return fragmentBytes(w.validation.KnownSubjects)
}
func (w crossingWitness) CrossingPolicies() [][]byte     { return fragmentBytes(w.validation.Policies) }
func (w crossingWitness) CrossingEvidenceRefs() []string { return w.validation.KnownEvidenceRefs }
func (w crossingWitness) CrossingAuthorityRefs() []string {
	return w.validation.KnownAuthorityBasisRefs
}
func (w crossingWitness) CrossingOpacitySupports() [][]byte {
	return fragmentBytes(w.validation.OpacityEnforcementSupports)
}
func fragmentBytes(fragments []admission.Fragment) [][]byte {
	rows := make([][]byte, 0, len(fragments))
	for _, f := range fragments {
		if f == nil {
			rows = append(rows, nil)
			continue
		}
		raw, err := json.Marshal(f.Document())
		if err != nil {
			rows = append(rows, nil)
		} else {
			rows = append(rows, raw)
		}
	}
	return rows
}

//nolint:gochecknoglobals // Immutable contextual admission owner.
var liveAdmission = sync.OnceValues(func() (*admission.Validator, error) {
	schemas, err := liveSchemas()
	if err != nil {
		return nil, err
	}
	return admission.NewWithSchemas(schemas)
})

func validateCrossings(records [][]byte, witness admission.CrossingContext) error {
	owner, err := liveAdmission()
	if err != nil {
		return err
	}
	for _, raw := range records {
		if _, err = owner.Validate(crossingContract, raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, witness); err != nil {
			return err
		}
	}
	return nil
}
func checkedCrossingHistory(ctx context.Context, resolver control.CrossingResolver, snapshot binding.RuntimeSnapshotV1, participant string) (crossingWitness, error) {
	if resolver == nil {
		return crossingWitness{}, invalid()
	}
	validation, err := resolver.ValidationContext(ctx, snapshot, participant)
	if err != nil {
		return crossingWitness{}, err
	}
	witness := crossingWitness{validation: validation}
	for _, record := range participantCrossings(snapshotDocument(snapshot), participant) {
		raw, encodeErr := admittedBytes(record)
		if encodeErr != nil {
			return witness, encodeErr
		}
		witness.records = append(witness.records, raw)
	}
	return witness, validateCrossings(witness.records, witness)
}
