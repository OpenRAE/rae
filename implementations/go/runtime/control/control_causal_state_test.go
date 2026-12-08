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
