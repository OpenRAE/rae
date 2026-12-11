package admission

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

type continuationFixtureOwner struct {
	*controlResolutionTestContext

	source []byte
}

func (c continuationFixtureOwner) ControlContinuationSource() ([]byte, []byte) { return c.source, nil }

func TestControlContinuationRequiresTheExactCommittedSource(t *testing.T) {
	owner := boundTestOwner(t)
	original, ctx := controlResolutionFixture(t, owner, "v2", "dependency-chain")
	source := object(original)
	id := stringAt(source, "evaluation_id")
	receipt := map[string]any{"kind": "receipt", "ref": "operation-origin", "revision": "rev1", "digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	commit := object(source["commit"])
	commit["status"], commit["receipt"] = "committed", receipt
	ctx.snapshot.CommitReceipt = controlJSON(t, receipt)
	ctx.snapshot.SafeReferences = append(ctx.snapshot.SafeReferences, ctx.snapshot.CommitReceipt)
	continuation := maps.Clone(source)
	continuation["evaluation_id"] = id + ":continuation"
	continuation["continuation"] = map[string]any{"source_evaluation_id": id, "source_commit_receipt": receipt, "realized_claims": []any{}}
	bound := continuationFixtureOwner{ctx, controlJSON(t, source)}
	limits := ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}
	if _, err := owner.Validate(termParticipantControlEvaluationV2, controlJSON(t, continuation), limits, bound); err != nil {
		t.Fatal(err)
	}
	changed := maps.Clone(source)
	changed["evaluation_id"] = "other-evaluation"
	bound.source = controlJSON(t, changed)
	if _, err := owner.Validate(termParticipantControlEvaluationV2, controlJSON(t, continuation), limits, bound); err == nil {
		t.Fatal("accepted a different committed source")
	}
	var noWitness json.RawMessage = controlJSON(t, continuation)
	if _, err := owner.Validate(termParticipantControlEvaluationV2, noWitness, limits, ctx); err == nil {
		t.Fatal("accepted a continuation without its source")
	}
}
