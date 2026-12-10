package store

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeDecisionBatch(t *testing.T) {
	t.Run("memory", func(t *testing.T) { checkDecisionBatch(t, NewMemory()) })
	t.Run("sqlite", func(t *testing.T) { checkDecisionBatch(t, openTestSQLite(t)) })
	t.Run("postgresql", func(t *testing.T) { checkDecisionBatch(t, postgresFixture(t, postgresConfig(t))) })
}

//nolint:ireturn // Exercised through the production store contract.
func openTestSQLite(t *testing.T) DurableStore {
	t.Helper()
	ledger, err := NewSQLite(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lease, err := ledger.Acquire(t.Context(), ledgerTestTarget)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := errors.Join(ledger.Close(), lease.Close()); err != nil {
			t.Error(err)
		}
	})
	return ledger
}

func checkDecisionBatch(t *testing.T, ledger provider.AtomicStore) {
	t.Helper()
	if err := ledger.AdmitRuntime(t.Context(), ledgerTestTarget, ledgerTestRun); err != nil {
		t.Fatal(err)
	}
	first := batchFixtureDecision(t, "first", "worker")
	second := batchFixtureDecision(t, "second", "worker")
	third := batchFixtureDecision(t, "third", "worker")
	changed := batchFixtureDecision(t, "second", "changed")
	pair := []provider.RuntimeDecision{first, second}
	if wrote, err := ClaimRuntimeDecisions(t.Context(), ledger, pair, nil); err != nil || !wrote {
		t.Fatalf("initial cut: %t, %v", wrote, err)
	}
	if wrote, err := ClaimRuntimeDecisions(t.Context(), ledger, pair, nil); err != nil || wrote {
		t.Fatalf("exact replay: %t, %v", wrote, err)
	}
	if wrote, err := ClaimRuntimeDecisions(t.Context(), ledger, []provider.RuntimeDecision{third}, nil); !errors.Is(err, provider.ErrConflict) || wrote {
		t.Fatalf("stale set: %t, %v", wrote, err)
	}
	if wrote, err := ClaimRuntimeDecisions(t.Context(), ledger, []provider.RuntimeDecision{third, changed}, []string{first.ID(), second.ID()}); err == nil || wrote {
		t.Fatalf("changed decision: %t, %v", wrote, err)
	}
	if retained, err := ledger.LoadRuntimeDecisions(t.Context()); err != nil || len(retained) != 2 {
		t.Fatalf("conflict left %d decisions: %v", len(retained), err)
	}
	checkDecisionCutBounds(t, ledger, pair)
	checkConcurrentDecisionCut(t, ledger)
}

func checkDecisionCutBounds(t *testing.T, ledger provider.AtomicStore, prior []provider.RuntimeDecision) {
	t.Helper()
	for _, invalid := range [][]provider.RuntimeDecision{nil, {prior[0], prior[0]}, make([]provider.RuntimeDecision, 65)} {
		if wrote, err := ClaimRuntimeDecisions(t.Context(), ledger, invalid, nil); err == nil || wrote {
			t.Fatalf("invalid decision cut with %d entries: %t, %v", len(invalid), wrote, err)
		}
	}
	maximum := make([]provider.RuntimeDecision, 64)
	for i := range maximum {
		maximum[i] = batchFixtureDecision(t, "maximum-"+strconv.Itoa(i), "worker")
	}
	wrote, err := ClaimRuntimeDecisions(t.Context(), ledger, maximum, []string{prior[0].ID(), prior[1].ID()})
	if err != nil || !wrote {
		t.Fatalf("maximum decision cut: %t, %v", wrote, err)
	}
}

func checkConcurrentDecisionCut(t *testing.T, ledger provider.AtomicStore) {
	t.Helper()
	retained, err := ledger.LoadRuntimeDecisions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(retained))
	for _, value := range retained {
		ids = append(ids, value.ID())
	}
	started := make(chan struct{})
	outcomes := make(chan error, 2)
	for _, suffix := range []string{"left", "right"} {
		candidate := batchFixtureDecision(t, "competing-"+suffix, "worker")
		go func() {
			<-started
			wrote, err := ClaimRuntimeDecisions(t.Context(), ledger, []provider.RuntimeDecision{candidate}, ids)
			if err == nil && !wrote {
				err = errors.New("competing decision was reported as replay")
			}
			outcomes <- err
		}()
	}
	close(started)
	first, second := <-outcomes, <-outcomes
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), provider.ErrConflict) {
		t.Fatalf("expected one committed cut and one conflict, got %v and %v", first, second)
	}
}

//nolint:ireturn // A runtime decision is a sealed provider interface.
func batchFixtureDecision(t *testing.T, id, worker string) provider.RuntimeDecision {
	t.Helper()
	sha := digest.SHA256([]byte("fixture"))
	decision, err := provider.NewSequenceDecision(provider.SequenceDecision{ActorID: "operator", AuthorizationScope: []string{"role:operator"}, Reference: execution.RuntimeSequenceReference{
		SchemaVersion: "raes-runtime-sequence/v1", EngineID: sha, Kind: "run", ExecutionID: id, ScopeID: ledgerTestRun, RequestDigest: sha, WorkerID: worker, StateQueue: "state", ActivityBudget: time.Second, PollInterval: time.Second,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return decision
}
