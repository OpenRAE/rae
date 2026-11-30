package control

import (
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeExperimentJournalKeepsDecisionIdentity(t *testing.T) {
	owner, _ := emptyOwner(t)
	program, err := owner.runGuaranteeDecision()
	if err != nil {
		t.Fatal(err)
	}
	if err = owner.claimRuntimeDecision(t.Context(), program); err != nil {
		t.Fatal(err)
	}
	journal := experimentJournal{owner}
	const row = `{"schema_version":"runtime-experiment-cancel/v1","experiment_id":"experiment-1","actor_id":`
	first, err := experiment.DecodeDecision([]byte(row + `"actor-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	created, err := journal.Claim(t.Context(), first)
	if err != nil || !created {
		t.Fatalf("first journal claim = %v, %v", created, err)
	}
	created, err = journal.Claim(t.Context(), first)
	if err != nil || created {
		t.Fatalf("replay journal claim = %v, %v", created, err)
	}
	substituted, err := experiment.DecodeDecision([]byte(row + `"actor-2"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, claimErr := journal.Claim(t.Context(), substituted); !errors.Is(claimErr, provider.ErrConflict) {
		t.Fatalf("actor substitution = %v", claimErr)
	}
	decisions, err := journal.Load(t.Context())
	if err != nil || len(decisions) != 1 || decisions[0].ID() != first.ID() {
		t.Fatalf("journal read = %v, %v", decisions, err)
	}
}
