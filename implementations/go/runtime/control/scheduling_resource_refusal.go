package control

import (
	"errors"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

const (
	resourceStateConflict     = "runtime.participant-resource-state-conflict"
	resourcePoolConflict      = "runtime.participant-resource-pool-conflict"
	resourceCapacityMissing   = "runtime.participant-resource-capacity-missing"
	resourceProtectedMissing  = "runtime.participant-resource-protected-capacity-missing"
	resourceCapabilityMissing = "runtime.participant-resource-capabilities-missing"
	resourceStateMissing      = "runtime.participant-resource-state-missing"
	resourceStaleGeneration   = "runtime.participant-resource-stale-generation"
	resourcePoolStateMissing  = "runtime.participant-resource-pool-state-missing"
	resourceReservationAbsent = "runtime.participant-resource-reservation-missing"
	resourceMeasurementBad    = "runtime.participant-resource-measurement-invalid"
	resourceThrottled         = "runtime.participant-resource-throttled"
)

// resourceRefusalError is an expected resource outcome. The scheduler reports it as
// a diagnostic. All other resource errors stay faults.
type resourceRefusalError struct {
	finding diagnostic.Diagnostic
}

func (r *resourceRefusalError) Error() string { return r.finding.Code }

// refuseResource names the refused budget policy in the published address form.
func refuseResource(code, policy string) error {
	return refuseResourceAt(code, "participant-runtime", "/participant_resource_budgets/"+policy)
}

func refuseResourceAt(code, domain, address string) error {
	finding := diagnostic.Diagnostic{Code: code, Domain: domain, Address: address, Severity: severityError, Message: "The participant resource operation was refused."}
	return fault.New(fault.Conflict, "runtime-participant-resource-refused", &resourceRefusalError{finding})
}

func resourceRefusalOf(err error) (diagnostic.Diagnostic, bool) {
	var refusal *resourceRefusalError
	if !errors.As(err, &refusal) {
		return diagnostic.Diagnostic{}, false
	}
	return refusal.finding, true
}

// schedulingResourceFailure returns a resource refusal as a failed result on
// the unchanged snapshot. Other errors propagate.
func schedulingResourceFailure(snapshot binding.RuntimeSnapshotV1, err error) (runtimecontract.ApplyResult, error) {
	finding, refused := resourceRefusalOf(err)
	if !refused {
		return runtimecontract.ApplyResult{}, err
	}
	return runtimecontract.ApplyResult{Snapshot: snapshot, Diagnostics: []diagnostic.Diagnostic{finding}, ChangedAddresses: []string{}}, nil
}
