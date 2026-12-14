package provider

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
)

// mixedStageLimit is the most stage reports that one mixed invocation retains.
const mixedStageLimit = 64

// mixedComposition is the phase fold that a mixed invocation commits before its effect.
type mixedComposition struct {
	RunID       string   `json:"run_id"`
	PlanID      string   `json:"plan_id"`
	PlanEntryID string   `json:"plan_entry_id"`
	ProfileID   string   `json:"profile_id"`
	Profile     string   `json:"profile_digest"`
	PhaseID     string   `json:"phase_id"`
	Revision    *int64   `json:"phase_revision"`
	Components  []string `json:"active_component_ids"`
	Allocations []string `json:"active_allocation_ids"`
	Edges       []string `json:"active_edge_ids"`
	HistoryHead string   `json:"history_head"`
}

// mixedBindingContract names the mixed backend execution binding schema.
const mixedBindingContract = "mixed-backend-execution-binding-v1"

// validateMixedInvocation checks the mixed cut and its stage reports.
// The full stage transcript is checked when the runtime settles the invocation.
func validateMixedInvocation(owner *admission.Validator, inv *InvocationState, request []byte) error {
	if inv.MixedBinding == nil {
		if inv.MixedTime != nil || inv.MixedComposition != nil || inv.MixedPostTime != nil || len(inv.MixedReports) != 0 {
			return invalidRecord()
		}
		return nil
	}
	if inv.MixedTime == nil || inv.MixedComposition == nil || len(inv.MixedReports) > mixedStageLimit ||
		localCarrier(owner, mixedBindingContract, inv.MixedBinding) != nil ||
		!mixedRequestJoins(inv.MixedBinding, request) || !validMixedComposition(inv.MixedComposition) {
		return invalidRecord()
	}
	for _, state := range []*binding.TimeRuntimeStateV1{inv.MixedTime, inv.MixedPostTime} {
		if state != nil && localCarrier(owner, "time-runtime-state-v1", state) != nil {
			return invalidRecord()
		}
	}
	return validateMixedReports(owner, inv, request)
}

// mixedRequestJoins requires the request to commit to the exact binding,
// its operation kind, and its installed bridge or transfer service.
func mixedRequestJoins(mixed *binding.MixedBackendExecutionBindingV1, request []byte) bool {
	var subject struct {
		Kind      string `json:"kind"`
		Operation string `json:"operation_kind"`
		Bridge    struct {
			Service string `json:"service_ref"`
		} `json:"bridge"`
		Transfer struct {
			Service string `json:"service_ref"`
		} `json:"transfer"`
	}
	var shape struct {
		Command struct {
			Contract string `json:"contract_id"`
			Artifact string `json:"artifact_id"`
			Digest   string `json:"digest"`
		} `json:"command"`
		Binding struct {
			Backend string `json:"backend_id"`
			Context struct {
				Operation string `json:"operation_kind"`
			} `json:"context"`
		} `json:"binding"`
	}
	document, err := defaultedMixedBinding(mixed)
	if err != nil {
		return false
	}
	raw, err := json.Marshal(document["subject"])
	if err != nil {
		return false
	}
	digest, err := delivery.CanonicalDigest(document)
	if err != nil || json.Unmarshal(raw, &subject) != nil || json.Unmarshal(request, &shape) != nil {
		return false
	}
	id, _ := mixed.BindingId.Value()
	service := subject.Bridge.Service
	if subject.Kind == "handoff" {
		service = subject.Transfer.Service
	}
	return shape.Command.Contract == mixedBindingContract && shape.Command.Artifact == id &&
		shape.Command.Digest == digest && shape.Binding.Context.Operation == subject.Operation &&
		shape.Binding.Backend == service
}

// defaultedMixedBinding gives the binding with its schema defaults. The
// digest covers this form, so an omitted constant default keeps the digest.
func defaultedMixedBinding(mixed *binding.MixedBackendExecutionBindingV1) (map[string]any, error) {
	schemas, err := orderSchemas()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(mixed)
	if err != nil {
		return nil, err
	}
	value, err := schemas.Defaulted(mixedBindingContract, raw, recordLimits())
	if err != nil {
		return nil, err
	}
	document, ok := value.(map[string]any)
	if !ok {
		return nil, ErrConflict
	}
	return document, nil
}

func validMixedComposition(raw json.RawMessage) bool {
	var state mixedComposition
	if len(raw) > 1<<20 || decodeDecisionFields(raw, &state) != nil || state.Revision == nil || *state.Revision < 0 ||
		!validDigest(state.Profile) || len(state.Components) == 0 || len(state.Components) > 64 ||
		len(state.Allocations) == 0 || len(state.Allocations) > 1024 || len(state.Edges) > 1024 {
		return false
	}
	for _, text := range []string{state.RunID, state.PlanID, state.PlanEntryID, state.ProfileID, state.PhaseID, state.HistoryHead} {
		if !validText(text, 256) {
			return false
		}
	}
	for _, members := range [][]string{state.Components, state.Allocations, state.Edges} {
		for _, member := range members {
			if !validText(member, 256) {
				return false
			}
		}
	}
	return true
}

// validateMixedReports requires each report to belong to this invocation.
// A retransmitted stage must keep its exact content.
func validateMixedReports(owner *admission.Validator, inv *InvocationState, request []byte) error {
	projection, err := delivery.ProjectRequest(request)
	if err != nil {
		return invalidRecord()
	}
	requestBinding, _ := inv.Request.Binding.Value()
	seen := make(map[string]binding.MixedBackendStageReportV1, len(inv.MixedReports))
	for _, report := range inv.MixedReports {
		reportBinding, _ := report.Binding.Value()
		digest, _ := report.RequestDigest.Value()
		sequence, _ := report.Sequence.Value()
		if localCarrier(owner, "mixed-backend-stage-report-v1", report) != nil || digest != projection.Digest ||
			!sameOperationBinding(requestBinding, reportBinding) {
			return invalidRecord()
		}
		if prior, found := seen[sequence.String()]; found && !sameWire(prior, report) {
			return invalidRecord()
		}
		seen[sequence.String()] = report
	}
	return nil
}

// mixedInvocationExtends keeps the cut immutable, the post-effect readback
// immutable once set, and the stage reports append-only.
func mixedInvocationExtends(prior, next *InvocationState) bool {
	return sameWire(prior.MixedBinding, next.MixedBinding) && sameWire(prior.MixedTime, next.MixedTime) &&
		sameWire(prior.MixedComposition, next.MixedComposition) &&
		(prior.MixedPostTime == nil || sameWire(prior.MixedPostTime, next.MixedPostTime)) &&
		hasWirePrefix(prior.MixedReports, next.MixedReports)
}
