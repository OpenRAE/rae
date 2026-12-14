package conformance

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

type mixedMeasurement struct {
	calls, expected         map[string]int
	counts, componentCounts *callCounts
	read                    mixedOperationRead
	declaration             binding.MixedBackendExecutionBindingV1
	configuration           MixedConfiguration
	failures, limitations   []string
	unrealized              bool
	cleanup                 bool
	requested               *binding.TimeRuntimeStateV1
	key                     string
}

func newMixedMeasurement() *mixedMeasurement {
	return &mixedMeasurement{calls: map[string]int{}, expected: map[string]int{}, counts: newCounts(), componentCounts: newCounts(), cleanup: true}
}
func (m *mixedMeasurement) check(condition bool, failure string) {
	if !condition {
		m.failures = append(m.failures, failure)
	}
}
func (m *mixedMeasurement) expect(expected map[string]int, observed map[string]int) {
	m.expected = maps.Clone(expected)
	for label, count := range expected {
		m.check(observed[label] == count, "execution-count")
	}
}

type mixedEdgeFacts struct {
	read                           mixedOperationRead
	appended                       []map[string]any
	behaviorDelta, componentAdmits int
	committed                      map[string]any
	order                          []string
	replay                         *mixedOperationRead
	replayCalls                    map[string]int
}

func judgeMixedEdge(c mixedCaseDef, m *mixedMeasurement, f mixedEdgeFacts) {
	m.read = f.read
	read := f.read
	kinds := mixedKinds(f.appended, read.id)
	m.check(f.componentAdmits == 0, "component-dispatch-bypass")
	if c.expectedState != "" {
		m.check(read.state == c.expectedState, "operation-state")
	}
	if c.id == "edge-refused-before-claim" {
		m.check(read.accepted != nil && !*read.accepted, "refusal-not-observed")
		m.check(slices.Contains(read.codes, "runtime.control-plane.backend-admission-refused"), "unrelated-refusal")
		m.check(m.calls["bridge.check_operation"] >= 1, "admission-not-checked")
		m.expect(map[string]int{callCoordinatorGrant: 0, callBridgeStart: 0}, m.calls)
		m.check(len(kinds) == 0, "audit-only-refusal-appended-facts")
		return
	}
	m.check(read.accepted != nil && *read.accepted, "operation-not-accepted")
	switch {
	case c.timeVariant != conditionNominal:
		m.check(slices.Equal(read.stages(), []string{stageTimeGrant}), "incomparable-stage-leak")
		m.check(read.stage(stageTimeGrant)["comparison"] == timeIncomparable, "grant-comparison")
		m.expect(map[string]int{callCoordinatorGrant: 1, callBridgeStart: 0}, m.calls)
	case c.id == "edge-refused-after-time-grant":
		m.check(slices.Equal(read.stages(), []string{stageTimeGrant}), "withdrawn-stage-leak")
		m.check(m.calls["bridge.check_operation"] >= 2, "willingness-not-rechecked")
		m.check(read.reserved != nil && !*read.reserved, "cancelled-reservation-retained")
		m.expect(map[string]int{callCoordinatorGrant: 1, callBridgeStart: 0}, m.calls)
	case c.id == "edge-start-refused":
		m.check(slices.Equal(read.stages(), []string{stageTimeGrant}), "refused-start-stage-leak")
		m.check(slices.Contains(read.responses, "acknowledgement:refused"), "refused-acknowledgement-missing")
		m.check(read.reserved != nil && *read.reserved, "consumed-grant-released")
		m.expect(map[string]int{callCoordinatorGrant: 1, callBridgeStart: 1}, m.calls)
	case c.id == mixedEdgePartialExecution:
		execution := read.stage(stageExecution)
		m.check(slices.Contains([]string{"partial", "unknown"}, stringValue(execution, "status")), "partial-execution-hidden")
		m.check(read.residual, "partial-residual-missing")
		m.check(read.reserved != nil && *read.reserved, "partial-reservation-released")
		m.expect(map[string]int{callCoordinatorGrant: 1, callBridgeStart: 1}, m.calls)
	case c.id == "edge-missing-delivery":
		m.check(slices.Equal(read.stages(), []string{stageTimeGrant, stageExecution}), "delivery-evidence-missing")
		m.check(read.stage(stageExecution)["status"] == stateSucceeded, "execution-not-retained")
		m.check(read.reserved != nil && *read.reserved, "unresolved-reservation-released")
		m.expect(map[string]int{callCoordinatorGrant: 1, callBridgeStart: 1}, m.calls)
	default:
		judgeMixedExecution(m, f, kinds)
	}
	if c.expectedState != stateSucceeded && c.id != mixedEdgePartialExecution {
		m.check(!slices.Contains(kinds, stageDelivery) && !slices.Contains(kinds, "observation"), "unproven-delivery-published")
	}
}
func judgeMixedExecution(m *mixedMeasurement, f mixedEdgeFacts, kinds []string) {
	read := f.read
	subject := mapValue(document(m.declaration), "subject")
	required := []string{stageTimeGrant, stageExecution, stageDelivery}
	if subject[keyObservationReader] != nil {
		required = append(required, "observation")
	} else {
		m.limitations = append(m.limitations, "The binding declares no observation reader; no observation is claimed.")
	}
	m.check(slices.Equal(read.stages(), required), "stage-inventory")
	comparison, err := mixedCutComparison(m.configuration, mapValue(subject, "time"), f.committed)
	m.check(err == nil && comparison == "ordered", "nominal-cut-not-ordered")
	m.check(read.stage(stageTimeGrant)["comparison"] == comparison && comparison != "", "grant-disagrees-with-mapping")
	m.check(read.stage(stageExecution)["status"] == stateSucceeded, "execution-not-succeeded")
	m.check(read.stage(stageDelivery)["destination_component_id"] == subject["owner_component_id"] && subject["owner_component_id"] != nil, "destination-owner")
	m.check(read.postTime, "post-invocation-time-missing")
	m.check(read.reserved != nil && !*read.reserved, "settled-reservation-retained")
	m.check(read.backend == stringValue(mapValue(subject, "bridge"), "service_ref"), "unpinned-bridge")
	bindingDigest, err := mixedBindingDigest(m.declaration)
	m.check(err == nil && read.command == bindingDigest, "request-binding-commitment")
	judgeMixedChain(m, f.order, subject)
	judgeMixedAllocation(m, f, kinds, subject)
	m.check(f.behaviorDelta >= 1, "participant-history-missing")
	m.check(f.replay != nil && f.replay.id == read.id, "replay-not-exact")
	m.check(mixedEffectCount(f.replayCalls) == 0, "replay-called-service")
}
func judgeMixedChain(m *mixedMeasurement, order []string, subject map[string]any) {
	labels := []string{callCoordinatorGrant, callBridgeStart, "bridge.stage_reports", "delivery-reader.read_stage"}
	previous := -1
	expected := map[string]int{}
	for _, label := range labels {
		position := slices.Index(order, label)
		m.check(position >= 0 && position >= previous, "stage-call-order")
		previous = position
		expected[label] = 1
	}
	if subject[keyObservationReader] != nil {
		expected["observation-reader.read_stage"] = 1
	}
	m.expect(expected, m.calls)
}
func judgeMixedAllocation(m *mixedMeasurement, f mixedEdgeFacts, kinds []string, subject map[string]any) {
	allocation := mapValue(mapValue(document(json.RawMessage(m.configuration.Installation.Profile.JSON())), "allocations"), stringValue(subject, "owner_allocation_id"))
	m.check(allocation != nil && allocation["provider_component_id"] == subject["owner_component_id"], "unadmitted-action-allocation")
	attempts := []map[string]any{}
	for _, event := range f.appended {
		if event["event_id"] == "composition:"+f.read.id+":attempt" {
			attempts = append(attempts, event)
		}
	}
	m.check(len(attempts) == 1, "committed-attempt-count")
	if len(attempts) == 1 {
		attempt := attempts[0]
		for _, field := range [][2]string{{"component_id", "owner_component_id"}, {"allocation_id", "owner_allocation_id"}, {"edge_id", "edge_id"}} {
			m.check(attempt[field[0]] == subject[field[1]], "attempt-allocation-coordinate")
		}
		m.check(attempt["mapping_ref"] == mapValue(subject, "time")["mapping_ref"], "attempt-mapping-coordinate")
		loss := stringValue(mapValue(subject, "mapping_loss"), "limitation_ref")
		m.check(slices.Equal(stringsOf(listValue(attempt, "mapping_loss_refs")), []string{loss}), "attempt-mapping-loss")
	}
	m.limitations = append(m.limitations, "Declared mapping loss: "+stringValue(mapValue(subject, "mapping_loss"), "limitation_ref")+".")
	for _, kind := range []string{stageDelivery, "observation"} {
		if kind == stageDelivery || subject[keyObservationReader] != nil {
			m.check(slices.Contains(kinds, kind), "stage-fact-missing")
		}
	}
}
