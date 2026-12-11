package processor

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const oldExposureAuthorization = "exposure-authorizations.previous-cut"

func TestDecisionExposureBindsEvidenceFromTheCompleteObservedResult(t *testing.T) {
	event := participantHistoryEvent{
		Type: termObservationEmitted, Participant: decisionFixtureParticipant, Episode: "episode:one", Instance: "attempt:one",
		Boundary: new(decisionFixtureBoundary), Actor: new("operator"),
		details: participantHistoryDetails{evidence: []string{"evidence:observation"}},
		Result: &participantActionResult{EvidenceRefs: []string{"evidence:result"},
			Preconditions: []participantResultPrecondition{{EvidenceRefs: []string{"evidence:precondition"}}},
			Effects:       []participantResultEffect{{EvidenceRefs: []string{"evidence:effect"}}}},
		Attributions: []participantAttributionEdge{{Evidence: []string{"evidence:attribution"}}},
	}
	projection := decisionProjection{scope: DecisionExposureScope{ObservationOrder: 0}, boundary: decisionFixtureBoundary}
	ref := "participant-observation:" + decisionFixtureParticipant + ":episode:one:attempt:one"
	realization := map[string]any{"delivery_order": json.Number("0"), "observation_ref": ref, "occurrence_ref": ref + ":order-0",
		"provenance_refs": []any{"operator"}}
	evidence := []any{"evidence:attribution", "evidence:effect", "evidence:precondition", "evidence:result", "evidence:observation"}
	realization["evidence_refs"] = evidence
	if !projection.historyBindsExposure(realization, []participantHistoryEvent{event}) {
		t.Fatal("complete observed evidence did not authenticate the retained delivery")
	}
	for i := range evidence {
		missing := append([]any{}, evidence[:i]...)
		realization["evidence_refs"] = append(missing, evidence[i+1:]...)
		if projection.historyBindsExposure(realization, []participantHistoryEvent{event}) {
			t.Fatalf("omitted evidence %q authenticated the delivery", evidence[i])
		}
	}
	realization["evidence_refs"] = []any{"evidence:foreign"}
	if projection.historyBindsExposure(realization, []participantHistoryEvent{event}) {
		t.Fatal("foreign evidence authenticated the observed delivery")
	}
	realization["evidence_refs"] = evidence
	for _, order := range []json.Number{"-1", "1"} {
		realization["delivery_order"] = order
		if projection.historyBindsExposure(realization, []participantHistoryEvent{event}) {
			t.Fatal("unretained delivery order authenticated the observation")
		}
	}
}

type historicalExposureAuthority struct {
	decisionFixtureAuthority

	oldBinding json.RawMessage
	expire     bool
	orders     []int64
}

func (f *historicalExposureAuthority) ResolveDecisionExposurePolicy(ctx context.Context, scope DecisionExposureScope) (DecisionExposurePolicy, error) {
	out, err := f.decisionFixtureAuthority.ResolveDecisionExposurePolicy(ctx, scope)
	f.orders = append(f.orders, scope.ObservationOrder)
	if scope.ProjectionPolicyRevision == "previous" {
		out.EffectiveThroughOrder = new(int64(1))
	} else {
		out.EffectiveFromOrder = 2
	}
	return out, err
}

func (f *historicalExposureAuthority) ResolveDecisionExposure(ctx context.Context, query DecisionExposureQuery) (DecisionExposureAuthorization, error) {
	authorization, err := f.decisionFixtureAuthority.ResolveDecisionExposure(ctx, query)
	if query.AuthorizationRecordRef == oldExposureAuthorization {
		authorization.Binding = f.oldBinding
		authorization.EffectiveThroughOrder = new(int64(1))
		if f.expire {
			authorization.EffectiveThroughOrder = new(int64(0))
		}
	}
	return authorization, err
}

func TestParticipantDecisionExposureAuthenticatesHistoricalDelivery(t *testing.T) {
	request, snapshot, app, owner := historicalExposureFixture(t)
	model := decisionFixtureModel("selection-shapes.scan.v1")
	answer, err := ProjectParticipantDecisionSurfaceV1(t.Context(), owner, model, snapshot, request, app)
	if err != nil || string(rawJSON(answer)) != string(rawJSON(request)) || len(app.orders) != 2 || app.orders[0] != 2 || app.orders[1] != 1 {
		t.Fatalf("historical exposure did not resolve each policy at its own cut: %v, orders %v", err, app.orders)
	}

	app.expire = true
	if _, err := ProjectParticipantDecisionSurfaceV1(t.Context(), owner, model, snapshot, request, app); err == nil {
		t.Fatal("accepted a delivery authorization that had expired at delivery")
	}
	app.expire = false
	snapshot = historicalExposureHistory(t, "evidence.unrelated")
	if _, err := ProjectParticipantDecisionSurfaceV1(t.Context(), owner, model, snapshot, request, app); err == nil {
		t.Fatal("accepted exposure evidence from another occurrence")
	}
}

func historicalExposureFixture(t *testing.T) (binding.ParticipantDecisionSurfaceV1, binding.RuntimeSnapshotV1, *historicalExposureAuthority, *admission.Validator) {
	t.Helper()
	raw, err := os.ReadFile("../../../contracts/fixtures/control-plane/participant-decision-surface-v1/valid/human-candidate.json")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := decisionObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	expected["observation_order"], expected["observation_point"] = json.Number("2"), "behavior-history:2"
	evidence, _ := expected["evidence_refs"].([]any)
	provenance, _ := expected["provenance_refs"].([]any)
	expected["evidence_refs"], expected["provenance_refs"] = append(evidence, "evidence.delivery"), append(provenance, "operator")
	base, owner := decisionFixtureV1Exposure(t, expected)
	rows, _ := expected["exposure_bindings"].([]map[string]any)
	for _, bindingRow := range rows {
		if bindingRow["item_ref"] != decisionFixtureAction {
			continue
		}
		old, err := decisionObject(rawJSON(bindingRow))
		if err != nil {
			t.Fatal(err)
		}
		old["authorization_record_ref"], old["projection_policy_revision"] = oldExposureAuthorization, "previous"
		old["observation_order"], old["observation_point"] = json.Number("1"), "behavior-history:1"
		observed := "participant-observation:" + decisionFixtureParticipant + ":episode-1:attempt-1"
		bindingRow["realization"] = map[string]any{"item_ref": decisionFixtureAction, "occurrence_ref": observed + ":order-1",
			"observation_ref": observed, "delivery_order": json.Number("1"), "authorization_record_ref": oldExposureAuthorization,
			"delivery_basis_ref": "delivery:observed", "evidence_refs": []string{"evidence.delivery"},
			"provenance_refs": []string{"operator"}, "limitations": []string{"recorded observation"}}
		base.items[decisionFixtureAction] = rawJSON(bindingRow)
		var request binding.ParticipantDecisionSurfaceV1
		if err := json.Unmarshal(rawJSON(expected), &request); err != nil {
			t.Fatal(err)
		}
		return request, historicalExposureHistory(t, "evidence.delivery"), &historicalExposureAuthority{decisionFixtureAuthority: base, oldBinding: rawJSON(old)}, owner
	}
	t.Fatal("fixture lacks an action exposure")
	return binding.ParticipantDecisionSurfaceV1{}, binding.RuntimeSnapshotV1{}, nil, nil
}

func historicalExposureHistory(t *testing.T, evidence string) binding.RuntimeSnapshotV1 {
	t.Helper()
	base := map[string]any{"timestamp": "2026-01-01T00:00:00Z", "participant_address": decisionFixtureParticipant,
		"episode_id": "episode-1", "action_contract_address": decisionFixtureAction, "actor_provenance": "operator"}
	row := func(kind, instance string) map[string]any {
		result := maps.Clone(base)
		result["event_type"], result["action_instance_id"] = kind, instance
		return result
	}
	observation := row(termObservationEmitted, "attempt-1")
	observation["observation_boundary_address"], observation["observation_status"] = decisionFixtureBoundary, "terminal"
	observation["post_state_digest"] = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	observation["details"] = map[string]any{"evidence_refs": []string{evidence}}
	events := []map[string]any{row(termActionAttempted, "attempt-1"), observation, row(termActionAttempted, "attempt-2")}
	var snapshot binding.RuntimeSnapshotV1
	raw := rawJSON(map[string]any{"participant_behavior_history": map[string]any{decisionFixtureParticipant: events}})
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}
