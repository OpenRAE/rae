package conformance

import (
	"context"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type mixedOperationRead struct {
	id, state, invocation, command, backend string
	accepted, reserved                      *bool
	codes, responses                        []string
	reports                                 []map[string]any
	postTime, residual                      bool
	refusal                                 fault.Category
}

func (read mixedOperationRead) stages() []string {
	out := []string{}
	for _, report := range read.reports {
		out = append(out, stringValue(mapValue(report, "stage"), "stage"))
	}
	return out
}
func (read mixedOperationRead) stage(kind string) map[string]any {
	for _, report := range read.reports {
		stage := mapValue(report, "stage")
		if stage["stage"] == kind {
			return stage
		}
	}
	return nil
}
func mixedRead(ctx context.Context, owner *probeOwner, identity control.Identity, receipt binding.OperationReceiptV1, callErr error) (mixedOperationRead, error) {
	out := mixedOperationRead{}
	if callErr != nil {
		kind, known := fault.CategoryOf(callErr)
		if !known {
			return out, callErr
		}
		out.refusal = kind
		return out, nil
	}
	out.id, _ = receipt.OperationId.Value()
	if accepted, present := receipt.Accepted.Value(); present {
		out.accepted = new(accepted)
	}
	for _, d := range objectRows(listValue(document(receipt), "diagnostics")) {
		out.codes = append(out.codes, stringValue(d, "code"))
	}
	records, err := owner.store.LoadRecords(ctx)
	if err != nil {
		return out, err
	}
	record := records[out.id]
	if record == nil {
		return out, nil
	}
	status, err := owner.plane.Operation(ctx, identity, out.id)
	if err != nil {
		return out, err
	}
	out.state = stringValue(document(status), "state")
	out.codes = nil
	for _, d := range objectRows(listValue(document(status), "diagnostics")) {
		out.codes = append(out.codes, stringValue(d, "code"))
	}
	return mixedInvocationRead(out, provider.OperationData(record).Invocation), nil
}

func mixedInvocationRead(out mixedOperationRead, invocation *provider.InvocationState) mixedOperationRead {
	if invocation == nil {
		return out
	}
	out.reserved = new(invocation.Reserved)
	out.postTime = invocation.MixedPostTime != nil
	request := document(invocation.Request)
	coordinates := mapValue(request, "binding")
	out.invocation = stringValue(coordinates, "invocation_id")
	out.backend = stringValue(coordinates, "backend_id")
	out.command = stringValue(mapValue(request, "command"), "digest")
	for _, report := range invocation.MixedReports {
		out.reports = append(out.reports, document(report))
	}
	for _, response := range invocation.Responses {
		message := mapValue(document(response), "message")
		kind := stringValue(message, "kind")
		detail := stringValue(message, "disposition")
		if detail == "" {
			detail = stringValue(message, "proposed_state")
		}
		label := kind
		if detail != "" {
			label += ":" + detail
		}
		out.responses = append(out.responses, label)
		if kind == "outcome" && mapValue(message, "effects")["residual_state"] != nil {
			out.residual = true
		}
	}
	return out
}
func mixedRunID(input control.MixedRuntimeInstallation) string {
	entry := mapValue(mapValue(document(input.Plan), "entries"), input.PlanEntryID)
	return stringValue(entry, "run_id")
}
func mixedHistory(snapshot map[string]any, run string) []map[string]any {
	rows, _ := mapValue(snapshot, "mixed_composition_history")[run].([]any)
	return objectRows(rows)
}
func mixedCut(snapshot map[string]any, run string) map[string]any {
	return mapValue(mapValue(snapshot, "mixed_composition_states"), run)
}
func mixedProbedInstallation(configuration MixedConfiguration, subject string) (string, control.MixedBackendInstallation, bool) {
	var key string
	var selected control.MixedBackendInstallation
	count := 0
	for id, installation := range configuration.Installation.Backends {
		bound := mapValue(document(installation.Binding), "subject")
		obligation := stringValue(bound, "edge_id")
		if subject == mixedHandoffSubject {
			obligation = stringValue(bound, "transition_id")
		}
		if bound["kind"] == subject && obligation == configuration.Obligation {
			key = id
			selected = installation
			count++
		}
	}
	return key, selected, count == 1
}
func (r *Runner) openMixed(ctx context.Context, configuration MixedConfiguration, counts, componentCounts *callCounts, after func()) (*probeOwner, error) {
	instrumented, err := r.instrumentMixed(configuration, counts, componentCounts, after)
	if err != nil {
		return nil, err
	}
	installed, err := control.NewMixedRuntimeBinding(instrumented)
	if err != nil {
		return nil, err
	}
	options := configuration.Runtime
	run := mixedRunID(instrumented)
	if run == "" {
		return nil, invalid()
	}
	scope := "run:" + run
	if options.RunScope != "" && options.RunScope != scope {
		return nil, invalid()
	}
	options.RunScope = scope
	options.MixedRuntime = installed
	return openProbe(ctx, configuration.Target, options, componentCounts)
}
func prepareMixed(ctx context.Context, owner *probeOwner, configuration MixedConfiguration, edge bool) error {
	service, ok := owner.plane.(control.MixedRuntimeService)
	if !ok {
		return invalid()
	}
	receipt, err := service.ApplyMixedRuntime(ctx, configuration.Identity, control.MixedRuntimeRequest{Action: "activate", IdempotencyKey: nonce() + ":activate"})
	if err != nil {
		return err
	}
	_, state, err := operationState(ctx, owner.plane, configuration.Identity, receipt)
	if err != nil {
		return err
	}
	if state != stateSucceeded {
		return invalid()
	}
	if edge {
		snapshot, err := owner.plane.Snapshot(ctx, configuration.Identity)
		if err != nil {
			return err
		}
		rows, _ := mapValue(snapshotDocument(snapshot.Snapshot), "participant_episode_history")[configuration.Participant].([]any)
		if len(rows) == 0 {
			return owner.initialize(ctx, configuration.Identity, configuration.Participant, configuration.Episode)
		}
	}
	return nil
}
func mixedKinds(events []map[string]any, operation string) []string {
	out := []string{}
	prefix := "composition:" + operation + ":"
	for _, event := range events {
		if strings.HasPrefix(stringValue(event, "event_id"), prefix) {
			out = append(out, stringValue(event, "event_kind"))
		}
	}
	return out
}
func mixedEffectCount(calls map[string]int) int {
	total := 0
	for label, count := range calls {
		_, suffix, ok := strings.Cut(label, ".")
		if ok && slices.Contains([]string{"grant", "start_operation", "stage_reports", "read_stage"}, suffix) {
			total += count
		}
	}
	return total
}
