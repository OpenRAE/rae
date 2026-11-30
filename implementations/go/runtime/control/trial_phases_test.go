package control

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeTrialPhaseRetentionIsAtomicAndIdempotent(t *testing.T) {
	owner, store := emptyOwner(t)
	store.acknowledge = false
	key, err := commitmentOf([]string{"attempt-1", "capture"})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	effect := effectRequest{
		kind: "composition-phase", domain: "orchestration", key: "trial-phase:" + strings.TrimPrefix(key, "sha256:"),
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("trial capture"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			calls++
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		},
		trial: func(applied runtimecontract.ApplyResult) (json.RawMessage, error) {
			payload, encodeErr := encodeTrialObservation(TrialCaptureObservation{Complete: true})
			if encodeErr != nil {
				return nil, encodeErr
			}
			return json.Marshal(trialPhaseRow{"raes-trial-phase-observation/v1", "attempt-1", "capture", payload, applied.Snapshot})
		},
	}
	identity := startupIdentity("operator")
	receipt, _, err := owner.submitEffect(t.Context(), identity, effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	evidence := provider.OperationData(store.records[id]).TrialObservation
	observation, err := trialPhaseObservation(owner, evidence, "attempt-1", "capture")
	if err != nil || observation.Kind != "capture" || !observation.Complete || store.snapshot.Revision != 13 {
		t.Fatalf("committed trial capture = %+v at revision %d, %v", observation, store.snapshot.Revision, err)
	}
	if _, _, err := owner.submitEffect(t.Context(), identity, effect); err != nil || calls != 1 || store.snapshot.Revision != 13 {
		t.Fatalf("retry repeated the trial phase: %v", err)
	}
}
