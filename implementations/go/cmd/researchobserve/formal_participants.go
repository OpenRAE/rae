package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const (
	formalWallClock          = "wall-clock"
	formalScanActionContract = "participant.action-contract.scan"
	formalPrivateAnswerKey   = "content.private-answer-key"
)

const formalParticipantOp = "observe-formal-participant"
const realizationPassed = "passed"

// Fixed input fixtures and reference identities; these are never outcome labels.
//
//go:embed formal_participant_inputs.json
var formalParticipantInputs []byte

type formalParticipantInput struct {
	ID       string `json:"obligation_id"`
	Positive string `json:"positive_test_ref"`
	Negative string `json:"negative_test_ref"`
}

func parseFormalParticipant(fields map[string]json.RawMessage) (*formalParticipantInput, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	var input formalParticipantInput
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err = d.Decode(&input); err != nil || len(fields) != 3 {
		return nil, errors.New("invalid participant probe selector")
	}
	return &input, nil
}
func observeFormalParticipant(ctx context.Context, input *formalParticipantInput) (observationOutput, error) {
	out := observationOutput{Version: 1, Operation: formalParticipantOp}
	data, err := formalDecodeModel(formalParticipantInputs)
	if err != nil {
		return out, err
	}
	obligations, _ := data["obligations"].(map[string]any)
	row, _ := obligations[input.ID].(map[string]any)
	if row == nil || row["positive_test_ref"] != input.Positive || row["negative_test_ref"] != input.Negative {
		return out, errors.New("unknown participant reference pair")
	}
	owner, err := admission.New()
	if err != nil {
		return out, err
	}
	scope := "finite native participant contract and compilation controls"
	switch input.ID {
	case "hidden-vs-visible-projection":
		err = formalHiddenProbe(ctx, row)
	case "fail-closed-action-applicability":
		err = formalActionProbe(ctx, owner, row)
	case "shared-state-effects":
		err = formalSharedStateProbe(owner, row)
		scope = "constructed snapshot model and schema; no live publication claim"
	case "evidence-labeled-attribution":
		err = formalAttributionProbe(row)
	case "participant-local-outcome-separation":
		err = formalOutcomeProbe(ctx, owner, row)
	case "ordering-before-causality":
		err = formalOrderingProbe(ctx)
		scope = "finite test-local ordering oracle; no production enforcement claim"
	case "realization-profile-honesty":
		err = formalRealizationProbe(ctx, row)
		scope = "scripted realization harness and finite report admission; no live backend claim"
	default:
		err = errors.New("unknown participant obligation")
	}
	if err != nil {
		return out, err
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	out.Result = map[string]any{"positive_outcome": realizationPassed, "negative_outcome": realizationPassed, "claim_scope": scope}
	return out, nil
}

//nolint:ireturn // Only native owner-issued compilation handles cross this private adapter.
func formalCompileProbe(ctx context.Context, text string) (processor.Compilation, error) {
	scenario, err := sdl.ParseWithContext(ctx, []byte(text), sdl.DefaultParseOptions())
	if err != nil {
		return nil, err
	}
	model, err := processor.Compile(scenario, nil)
	if err != nil {
		return nil, err
	}
	for _, row := range model.Diagnostics() {
		if row.Severity == "error" {
			return nil, errors.New("participant fixture compilation failed")
		}
	}
	return model, nil
}
func formalObject(value any) map[string]any { row, _ := value.(map[string]any); return row }
func formalArray(value any) []any           { rows, _ := value.([]any); return rows }
func formalStringField(row map[string]any, name string) string {
	value, _ := row[name].(string)
	return value
}
func formalHasText(values any, text string) bool {
	for _, v := range formalArray(values) {
		if v == text {
			return true
		}
	}
	return false
}
func formalRequire(condition bool) error {
	if !condition {
		return errors.New("native participant observation differs from its reference assertion")
	}
	return nil
}
func formalHiddenProbe(ctx context.Context, row map[string]any) error {
	model, err := formalCompileProbe(ctx, formalStringField(row, "positive_sdl"))
	if err != nil {
		return err
	}
	boundary := formalObject(formalObject(model.Document()["observation_boundaries"])["participant.observation-boundary.red-view"])
	transitions := formalArray(boundary["view_transitions"])
	timeline := formalArray(boundary["view_relation_timeline"])
	if len(transitions) < 2 || len(timeline) < 3 {
		return errors.New("native visibility timeline is incomplete")
	}
	if err = formalRequire(!formalHasText(boundary["observable_refs"], formalPrivateAnswerKey) && len(formalArray(boundary["disclosed_refs"])) == 0 && formalObject(transitions[1])["transition_kind"] == "disclosure" && formalObject(formalObject(timeline[2])["view_relation"])[formalPrivateAnswerKey] == "disclosed" && formalHasText(formalObject(timeline[2])["disclosed_refs"], formalPrivateAnswerKey)); err != nil {
		return err
	}
	_, err = sdl.ParseWithContext(ctx, []byte(formalStringField(row, "negative_sdl")), sdl.DefaultParseOptions())
	return formalRequire(err != nil)
}
func formalActionProbe(ctx context.Context, owner *admission.Validator, row map[string]any) error {
	model, err := formalCompileProbe(ctx, formalStringField(row, "positive_sdl"))
	if err != nil {
		return err
	}
	contract := formalObject(formalObject(model.Document()["action_contracts"])[formalScanActionContract])
	for field, want := range map[string][]string{
		"precondition_classes": {"authority", "target", "realization"},
		"effect_classes":       {"intended_effect", "side_effect", "observation_effect", "visibility_effect", "evidence_effect", "no_effect"},
		"failure_classes":      {"precondition_unsatisfied", "unsupported_action", "target_unavailable", "timeout", "backend_error", "unknown"},
	} {
		got := formalArray(contract[field])
		if len(got) != len(want) {
			return fmt.Errorf("formal compiled %s count differs", field)
		}
		for i, v := range want {
			if got[i] != v {
				return fmt.Errorf("formal compiled %s order differs", field)
			}
		}
	}
	mappings := formalArray(contract["backend_failure_mappings"])
	if err = formalRequire(len(mappings) == 2 && formalObject(mappings[0])["backend_error_code"] == "backend.timeout" && formalObject(mappings[0])["failure_class"] == "timeout" && formalObject(mappings[1])["backend_error_code"] == "backend.not-supported" && formalObject(mappings[1])["failure_class"] == "unsupported_action"); err != nil {
		return errors.New("formal backend failure mappings differ from reference order")
	}
	fragment, err := admission.AdmitFragment(owner, admission.ParticipantActionResult, row["negative_result"], ingress.Limits{MaxBytes: 512 << 10, MaxDepth: 128})
	if err != nil {
		return err
	}
	_, err = processor.ParticipantActionResultViolations(model.Model(), formalScanActionContract, fragment)
	if err == nil {
		return errors.New("formal unresolved success was accepted")
	}
	return nil
}
func formalSharedStateProbe(owner *admission.Validator, row map[string]any) error {
	raw, err := json.Marshal(row["positive_snapshot"])
	if err != nil {
		return err
	}
	if err = owner.CheckPortable("runtime-snapshot-v1", raw, ingress.Limits{MaxBytes: 512 << 10, MaxDepth: 128}); err != nil {
		return err
	}
	snapshot := formalObject(row["positive_snapshot"])
	joint := formalObject(formalObject(snapshot["joint_action_records"])["joint-red-blue-0001"])
	clock := formalObject(formalObject(snapshot["time_management_contexts"])["tm-red-blue-0001"])
	if err = formalRequire(joint["conflict_policy"] == "serialize" && clock["mode"] == "backend_serialized"); err != nil {
		return err
	}
	raw, err = json.Marshal(row["negative_joint"])
	if err != nil {
		return err
	}
	err = owner.CheckPortable("participant-joint-action-record-v1", raw, ingress.Limits{MaxBytes: 512 << 10, MaxDepth: 128})
	return formalRequire(err != nil)
}
func formalAttributionProbe(row map[string]any) error {
	raw, err := json.Marshal(row["positive_event"])
	if err != nil {
		return err
	}
	if err = processor.CheckParticipantHistoryEvent(raw); err != nil {
		return err
	}
	original, err := formalDecodeModel(raw)
	if err != nil {
		return err
	}
	edges := formalArray(original["attribution_edges"])
	if err = formalRequire(len(edges) == 1 && formalObject(edges[0])["support_class"] == "observation_support"); err != nil {
		return err
	}
	return formalStrongAttributionControls(raw, formalArray(row["strong_support_classes"]))
}
func formalStrongAttributionControls(raw []byte, supports []any) error {
	if len(supports) < 2 {
		return formalRequire(false)
	}
	for _, support := range supports {
		event, err := formalDecodeModel(raw)
		if err != nil {
			return err
		}
		edge := formalObject(formalArray(event["attribution_edges"])[0])
		edge["support_class"] = support
		formalObject(edge["ordering_basis"])["basis_kind"] = "timestamp_adjacency"
		changed, err := json.Marshal(event)
		if err != nil {
			return err
		}
		if processor.CheckParticipantHistoryEvent(changed) == nil {
			return formalRequire(false)
		}
	}
	return nil
}
func formalOutcomeProbe(ctx context.Context, owner *admission.Validator, row map[string]any) error {
	model, err := formalCompileProbe(ctx, formalStringField(row, "positive_sdl"))
	if err != nil {
		return err
	}
	rule := formalObject(formalObject(model.Document()["outcome_interpretation_rules"])["participant.outcome-interpretation-rule.scan-evidence-objective"])
	for field, want := range map[string][]string{
		"source_refs":   {formalScanActionContract, "evidence.alert", "scaffold.standard"},
		"target_refs":   {"evaluation.objective.exfil-objective", "evaluation.evaluation.exfil-eval", "orchestration.workflow.response-flow", "reward.scan-learning"},
		"target_layers": {"objective_result", "evaluation_result", "workflow_result", "reward_signal"},
	} {
		got := formalArray(rule[field])
		if len(got) != len(want) {
			return formalRequire(false)
		}
		for i, v := range want {
			if got[i] != v {
				return formalRequire(false)
			}
		}
	}
	fragment, err := admission.AdmitFragment(owner, admission.RealizationValue, row["history_without_interpretation"], ingress.Limits{MaxBytes: 512 << 10, MaxDepth: 128})
	if err != nil {
		return err
	}
	findings, err := processor.ParticipantBehaviorHistoryViolations(model.Model(), "", fragment, nil)
	if err != nil {
		return err
	}
	return formalRequire(len(findings) == 0)
}

// This is the reference's test-local predicate, with exhaustive declared
// order-strength and basis combinations. It makes no runtime enforcement claim.
func formalOrderingProbe(ctx context.Context) error {
	supported := [][2]string{{"display", formalWallClock}, {"causal", "logical-clock"}, {"simultaneous", "scheduler"}, {"serializable", "backend-serialized"}, {"time-management", "logical-clock"}}
	for _, claim := range supported {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !formalOrderDiscipline(claim[0], claim[1]) {
			return formalRequire(false)
		}
	}

	for _, strength := range []string{"causal", "simultaneous", "serializable", "time-management"} {
		if formalOrderDiscipline(strength, formalWallClock) || formalOrderDiscipline(strength, "") {
			return formalRequire(false)
		}
	}
	return formalRequire(!formalOrderDiscipline("display", ""))
}
func formalOrderDiscipline(strength, basis string) bool {
	return basis != "" && (basis != formalWallClock || strength == "display")
}
