package control

import (
	"encoding/json"
	"maps"
	"testing"
)

func TestRuntimeControlCausalBudgetFollowsTheRootAcrossParticipants(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	_, retained := installContinuationSource(t, owner, store, actor, false)
	request, err := transportObject(retained.Request)
	if err != nil {
		t.Fatal(err)
	}
	scope := controlChild(request, keyContext)
	const peer = "participants.peer"
	next, err := controlContinuationCurrent(store.snapshot, scope)
	if err != nil {
		t.Fatal(err)
	}
	next, err = transportObject(json.RawMessage(marshalControlWitness(next)))
	if err != nil {
		t.Fatal(err)
	}
	next[keyParticipantAddress], next["attempt"] = peer, json.Number("2")
	checkControlCausalCut(t, next)
	if !liveControlAttemptAvailable(store.snapshot.Snapshot, peer, next, false) {
		t.Fatal("peer could not carry the full causal cut")
	}
	checkControlCausalRefusals(t, store, peer, next)
}

func TestRuntimeControlRetainsCommittedSpendingWithoutClaims(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, _, backend := prepareGovernedTestAction(t, owner, "", nil)
	resolver := installV1IngressFactOnly(t, owner, policyPermit)
	controlChild(resolver.request, keyContext)["effects_consumed"] = json.Number("2")
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, backend, receipt, "", stateSucceeded, 1, 3)
	checkV1FactOnlyComposition(t, owner, controlEligible)

	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	admitted, err := transportObject(histories[governedTestParticipant][0][keyRequest])
	if err != nil {
		t.Fatal(err)
	}
	cut, err := controlContinuationCurrent(snapshot, controlChild(admitted, keyContext))
	if err != nil || len(controlList(cut["prior_effect_claims"])) != 0 || controlInteger(cut["effects_consumed"]) != 2 {
		t.Fatalf("committed spending did not survive with no claims: %v", err)
	}
	cut["attempt"] = json.Number("2")
	if !liveControlAttemptAvailable(snapshot.Snapshot, governedTestParticipant, cut, false) {
		t.Fatal("fresh attempt with the full retained spending was refused")
	}
	cut["effects_consumed"] = json.Number("0")
	if liveControlAttemptAvailable(snapshot.Snapshot, governedTestParticipant, cut, false) {
		t.Fatal("fresh attempt restored already spent capacity")
	}
}

func TestRuntimeControlIncompleteEvaluationsConsumeOnlyTheirAttempt(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	_, evaluation := installContinuationSource(t, owner, store, actor, false)
	histories, _ := store.snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	request, err := transportObject(evaluation.Request)
	if err != nil {
		t.Fatal(err)
	}
	current := controlChild(request, keyContext)
	for _, status := range []string{"prepared", "rejected"} {
		t.Run(status, func(t *testing.T) {
			incomplete := evaluation
			incomplete.Commit.Status = status
			row := maps.Clone(histories[participant][0])
			row["commit"] = marshalControlWitness(map[string]any{"status": status, "receipt": nil, "dispatchable_effect_ids": []string{}})
			snapshot := store.snapshot.Snapshot
			if err := setField(&snapshot.ParticipantControlEvaluationHistory, map[string][]map[string]json.RawMessage{participant: {row}}); err != nil {
				t.Fatal(err)
			}
			if len(controlEvaluationRequests(incomplete)) != 0 || liveControlAttemptAvailable(snapshot, participant, current, true) {
				t.Fatal("an incomplete evaluation dispatched an effect or allowed its attempt to be reused")
			}
			next := maps.Clone(current)
			next["attempt"] = json.Number("2")
			if !liveControlAttemptAvailable(snapshot, participant, next, true) {
				t.Fatal("an incomplete evaluation spent the root's effect budget")
			}
		})
	}
}

func checkControlCausalCut(t *testing.T, next map[string]any) {
	t.Helper()
	claims := controlIndexedRows(next["prior_effect_claims"], keyEffectID)
	firings := controlIndexedRows(next["rule_firings"], "rule_id")
	if len(claims) != 1 || claims["effect-1"] == nil || len(firings) != 1 || firings["hint-followup"] == nil ||
		controlInteger(next["effects_consumed"]) != 1 {
		t.Fatalf("retained cut did not include its single claim and firing: %+v", next)
	}
}

func checkControlCausalRefusals(t *testing.T, store *startupStore, peer string, next map[string]any) {
	t.Helper()
	for _, row := range []struct {
		name, field string
		value       any
	}{
		{"reused attempt", "attempt", json.Number("1")},
		{"omitted spending", "effects_consumed", json.Number("0")},
		{"omitted claim", "prior_effect_claims", []any{}},
		{"omitted firing", "rule_firings", []any{}},
		{"changed claim", "prior_effect_claims", []any{differentCausalClaim(next)}},
	} {
		t.Run(row.name, func(t *testing.T) {
			stale := maps.Clone(next)
			stale[row.field] = row.value
			if liveControlAttemptAvailable(store.snapshot.Snapshot, peer, stale, false) {
				t.Fatalf("accepted stale causal %s", row.field)
			}
			stale["trigger_root"], stale["attempt"] = "root-unrelated", json.Number("1")
			if !liveControlAttemptAvailable(store.snapshot.Snapshot, peer, stale, false) {
				t.Fatalf("charged an independent causal root for %s", row.field)
			}
		})
	}
}

func differentCausalClaim(next map[string]any) map[string]any {
	claim := maps.Clone(controlIndexedRows(next["prior_effect_claims"], keyEffectID)["effect-1"])
	claim["content_digest"] = controlWitnessDigest
	return claim
}
