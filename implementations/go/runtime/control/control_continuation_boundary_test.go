package control

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeControlContinuationRequiresReadableStorageAndExactSource(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	installContinuationSource(t, owner, store, actor, true)
	baseline := store.snapshot
	histories, _ := baseline.Snapshot.ParticipantControlEvaluationHistory.Value()
	verified, known, err := owner.readVerifiedControlHistory(t.Context(), participant, histories[participant], store.records)
	if err != nil || len(verified) != 1 {
		t.Fatalf("read committed source: %v", err)
	}
	source := verified[0]
	checkControlContinuationStorage(t, owner, store, participant, source, known)
	checkControlContinuationSource(t, owner, participant, source, known)
	if !sameWire(store.snapshot, baseline) || len(store.records) != 1 || len(store.events) != 0 {
		t.Fatal("an unverified continuation changed the committed state")
	}
}

func checkControlContinuationStorage(t *testing.T, owner *runtimeOwner, store *startupStore, participant string,
	source controlEvaluation, known map[string]controlEvaluation) {
	t.Helper()
	outage := errors.New("continuation evidence unavailable")
	for _, unavailable := range []provider.AtomicStore{
		unavailableSnapshotStore{AtomicStore: store, err: outage},
		unavailableEffectsLedger{AtomicStore: store, outage: outage},
	} {
		owner.store = unavailable
		if continuation, err := owner.publishControlContinuation(t.Context(), participant, source, known, nil); !errors.Is(err, outage) || continuation.ID != "" {
			t.Fatalf("continuation with unavailable evidence returned %v", err)
		}
	}
	owner.store = store
	baseline := store.snapshot
	defer func() { store.snapshot = baseline }()
	if err := setField(&store.snapshot.Snapshot.ParticipantControlEvaluationHistory,
		map[string][]map[string]json.RawMessage{participant: {source.row}, "participants.foreign": {source.row}}); err != nil {
		t.Fatal(err)
	}
	if continuation, err := owner.publishControlContinuation(t.Context(), participant, source, known, nil); !errors.Is(err, provider.ErrConflict) || continuation.ID != "" {
		t.Fatalf("continuation with a foreign evaluation returned %v", err)
	}
}

func checkControlContinuationSource(t *testing.T, owner *runtimeOwner, participant string,
	source controlEvaluation, known map[string]controlEvaluation) {
	t.Helper()
	for _, test := range []struct {
		name string
		edit func(*controlEvaluation)
	}{
		{"missing effect plan", func(c *controlEvaluation) { delete(c.row, "effect_plan") }},
		{"malformed effect request", func(c *controlEvaluation) { c.Effects.Requests = []json.RawMessage{json.RawMessage(`null`)} }},
		{"foreign original receipt", func(c *controlEvaluation) { c.Commit.Receipt.Reference = "unrelated-operation" }},
		{"missing stage inputs", func(c *controlEvaluation) { delete(c.row, "invocations") }},
		{"missing commit", func(c *controlEvaluation) { delete(c.row, "commit") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := source
			candidate.row = maps.Clone(source.row)
			test.edit(&candidate)
			if result, err := owner.publishControlContinuation(t.Context(), participant, candidate, known, nil); err == nil || result.ID != "" {
				t.Fatalf("invalid continuation source returned an evaluation: %v", err)
			}
		})
	}
}
