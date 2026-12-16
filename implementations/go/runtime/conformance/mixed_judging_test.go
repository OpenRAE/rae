package conformance

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func TestMixedRefusalRequiresBackendAdmissionCause(t *testing.T) {
	c := mixedCatalog()[7]
	facts := mixedEdgeFacts{read: mixedOperationRead{accepted: new(false), refusal: fault.Authorization}}
	m := newMixedMeasurement()
	m.calls = map[string]int{"bridge.check_operation": 1}
	judgeMixedEdge(c, m, facts)
	if len(m.failures) == 0 {
		t.Fatal("an unrelated authorization refusal passed as backend admission refusal")
	}
	m = newMixedMeasurement()
	m.calls = map[string]int{"bridge.check_operation": 1}
	facts.read.refusal = 0
	facts.read.codes = []string{"runtime.control-plane.backend-admission-refused"}
	judgeMixedEdge(c, m, facts)
	if len(m.failures) != 0 {
		t.Fatal(m.failures)
	}
	m = newMixedMeasurement()
	m.calls = map[string]int{"bridge.check_operation": 1, callBridgeStart: 1}
	judgeMixedEdge(c, m, facts)
	if len(m.failures) == 0 {
		t.Fatal("a backend call after admission refusal passed")
	}
}
func TestMixedNominalStateAloneCannotProveExecution(t *testing.T) {
	m := newMixedMeasurement()
	judgeMixedEdge(mixedCatalog()[0], m, mixedEdgeFacts{read: mixedOperationRead{state: stateSucceeded, accepted: new(true)}})
	if len(m.failures) == 0 {
		t.Fatal("a state label without stage evidence passed")
	}
}
