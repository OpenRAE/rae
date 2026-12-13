package delivery

import (
	"math"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func requireInvalid(t *testing.T, name string, err error) {
	t.Helper()
	if category, ok := fault.CategoryOf(err); !ok || category != fault.InvalidInput {
		t.Fatalf("%s: error = %v, want invalid input", name, err)
	}
}

func TestOperationCommitmentsRefuseValuesOutsideTheContracts(t *testing.T) {
	_, err := ProjectRequest([]byte("{"))
	requireInvalid(t, "truncated request", err)
	_, err = ProjectRequest([]byte(`{"schema_version":"backend-operation-request-v1"}`))
	requireInvalid(t, "incomplete request", err)
	_, err = BindingDigest(make(chan int))
	requireInvalid(t, "unencodable binding", err)
	_, err = BindingDigest(map[string]any{"unknown": true})
	requireInvalid(t, "binding outside the model", err)
	_, err = ControlDigest(math.Inf(1))
	requireInvalid(t, "unencodable control", err)
	_, err = ControlDigest(map[string]any{"schema_version": "backend-operation-control-v1"})
	requireInvalid(t, "incomplete control", err)
	_, err = CanonicalDigest(math.NaN())
	requireInvalid(t, "unencodable value", err)
	if first, digestErr := CanonicalDigest(map[string]any{"b": 1, "a": []any{"x"}}); digestErr != nil || first == "" {
		t.Fatalf("a JSON value was refused: %v", digestErr)
	}
}

func TestAbsenceCommitmentRefusesCarriersOutsideTheContracts(t *testing.T) {
	_, err := AbsenceResolutionCommitment(make(chan int), nil, nil)
	requireInvalid(t, "unencodable request", err)
	_, err = AbsenceResolutionCommitment(map[string]any{}, nil, nil)
	requireInvalid(t, "incomplete request", err)
}
