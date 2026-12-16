package conformance

import (
	"encoding/json"
	"slices"
	"strconv"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

func (r *Runner) episodeCase(target Target, model processor.RuntimeModel, snapshot *binding.RuntimeSnapshotV1) (portable.Case, error) {
	result := episodeNotApplicable()
	capability := mapValue(mapValue(manifestDocument(target), "capabilities"), "participant_runtime")
	versions, _ := target.Manifest.SupportedContractVersions.Value()
	if model == nil || capability == nil || !slices.Contains(versions, "participant-episode-state-envelope-v1") || !slices.Contains(versions, "participant-episode-history-event-stream-v1") {
		return result, nil
	}
	governing, err := episodeGoverning(model)
	if err != nil {
		return result, err
	}
	if len(governing) == 0 {
		return result, nil
	}
	result.FiniteScope = "Supplied recorded history and compiled model; episode contracts declared by target " + targetName(target) + "."
	result.Outcome = portable.OutcomeFailed
	history := map[string]any{}
	if snapshot != nil {
		history = mapValue(snapshotDocument(*snapshot), "participant_episode_history")
	}
	if snapshot == nil || episodeHistoryMissing(governing, history) {
		appendFailure(&result, "conformance.participant-episode-evidence-missing", result.Name)
	} else {
		ds, err := r.episodeHistoryDiagnostics(*snapshot, governing, history)
		if err != nil {
			return result, err
		}
		result.Diagnostics = append(result.Diagnostics, ds...)
	}
	result.Valid = !errorsPresent(result.Diagnostics)
	result.Passed = result.Valid
	if snapshot == nil {
		result.Outcome = portable.OutcomeUnsupported
	} else if result.Passed {
		result.Outcome = portable.OutcomePassed
	}
	return result, nil
}
func episodePolicyAllows(policy, event map[string]any) bool {
	reason := stringValue(event, "terminal_reason")
	if reason != "" && reason != "interrupted" && !slices.ContainsFunc(objectRows(listValue(policy, "conditions")), func(condition map[string]any) bool { return condition["terminal_reason"] == reason }) {
		return false
	}
	action := stringValue(event, "control_action")
	return !slices.Contains([]string{executionReset, episodeRestart}, action) || slices.Contains(stringsOf(listValue(policy, "reset_control_actions")), action)
}

func episodeGoverning(model processor.RuntimeModel) (map[string][]map[string]any, error) {
	governing := map[string][]map[string]any{}
	for _, resource := range model.View().ParticipantResources {
		if resource.Kind != "participant-episode-policy" {
			continue
		}
		var policy map[string]any
		if json.Unmarshal(resource.Payload.JSON(), &policy) != nil {
			return nil, invalid()
		}
		for _, participant := range stringsOf(listValue(policy, "participant_addresses")) {
			governing[participant] = append(governing[participant], policy)
		}
	}
	return governing, nil
}

func episodeHistoryMissing(governing map[string][]map[string]any, history map[string]any) bool {
	for participant := range governing {
		events, _ := history[participant].([]any)
		if len(events) == 0 {
			return true
		}
	}
	return false
}
func (r *Runner) episodeHistoryDiagnostics(snapshot binding.RuntimeSnapshotV1, governing map[string][]map[string]any, history map[string]any) ([]diagnostic.Diagnostic, error) {
	raw, err := admittedBytes(snapshot)
	if err != nil {
		return nil, err
	}
	checked, err := r.checker.CheckContract("runtime-snapshot-v1", raw, nil)
	if err != nil {
		return nil, err
	}
	var ds []diagnostic.Diagnostic
	if errorsPresent(checked) {
		ds = append(ds, failed("conformance.participant-episode-snapshot-invalid", "participant-episode-structure"))
	}
	participants := make([]string, 0, len(governing))
	for participant := range governing {
		participants = append(participants, participant)
	}
	slices.Sort(participants)
	for _, participant := range participants {
		address := "runtime.snapshot.participant-episode-history." + participant
		if len(governing[participant]) != 1 {
			ds = append(ds, failed("conformance.participant-episode-structure-invalid", address))
			continue
		}
		events, _ := history[participant].([]any)
		ds = append(ds, episodePolicyDiagnostics(governing[participant][0], events, address)...)
	}
	return ds, nil
}
func episodePolicyDiagnostics(policy map[string]any, events []any, address string) []diagnostic.Diagnostic {
	var ds []diagnostic.Diagnostic
	for index, event := range events {
		record, ok := event.(map[string]any)
		if ok && !episodePolicyAllows(policy, record) {
			ds = append(ds, failed("conformance.participant-episode-structure-invalid", address+"["+strconv.Itoa(index)+"]"))
		}
	}
	return ds
}
