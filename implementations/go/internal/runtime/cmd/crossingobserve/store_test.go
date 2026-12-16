package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestCrossingObserverFreezesExpectedWitnessBeforeDelegation(t *testing.T) {
	var snapshot binding.RuntimeSnapshotV1
	if err := json.Unmarshal([]byte(`{"schema_version":"runtime-snapshot/v1","entries":{},"metadata":{"nested":{"value":"before"}}}`), &snapshot); err != nil {
		t.Fatal(err)
	}
	audit := provider.AuditEvent{Details: map[string]any{"nested": map[string]any{"value": "before"}}}
	frozenSnapshot, err := observerCopy(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	frozenAudit, err := observerCopy(audit)
	if err != nil {
		t.Fatal(err)
	}
	metadata, _ := snapshot.Metadata.Value()
	copy(metadata["nested"], []byte(`{"value":"after!"}`))
	nested, ok := audit.Details["nested"].(map[string]any)
	if !ok {
		t.Fatal("missing nested audit fixture")
	}
	nested["value"] = "after"
	raw, err := json.Marshal(frozenSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	var detached struct {
		Metadata map[string]map[string]string `json:"metadata"`
	}
	if err = json.Unmarshal(raw, &detached); err != nil {
		t.Fatal(err)
	}
	if detached.Metadata["nested"]["value"] != "before" || observerObject(frozenAudit.Details["nested"])["value"] != "before" {
		t.Fatal("later mutation rewrote an expected witness")
	}
}

type lostCrossingAcknowledgment struct{ provider.AtomicStore }

func (s lostCrossingAcknowledgment) CommitParticipantTransition(ctx context.Context, t provider.Transition) (provider.SnapshotState, error) {
	if _, err := s.AtomicStore.CommitParticipantTransition(ctx, t); err != nil {
		return provider.SnapshotState{}, err
	}
	return provider.SnapshotState{}, errors.New("synthetic lost acknowledgment")
}
func TestCrossingObserverRetainsDurableWitnessAfterLostAcknowledgment(t *testing.T) {
	fixture, err := newObserverFixture(t.Context(), crossingFixtureInput(t), "forbidden", "p0")
	if err != nil {
		t.Fatal(err)
	}
	fixture.store.AtomicStore = lostCrossingAcknowledgment{fixture.store.AtomicStore}
	observed, err := fixture.observe(t.Context(), "forbidden", "p0", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = fixture.close(); err != nil {
		t.Fatal(err)
	}
	observed.finish(t.Context())
	if len(observed.Commits) != 1 || observed.ErrorType != "" || observed.BackendCalls != 0 || !observed.Complete {
		t.Fatalf("durable publication lost after acknowledgment failure: commits=%d error=%s complete=%t", len(observed.Commits), observed.ErrorType, observed.Complete)
	}
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	issues, err := crossingIntegrity(t.Context(), validator, observed)
	if err != nil || len(issues) > 0 {
		t.Fatalf("recovered publication failed admission: %v %v", issues, err)
	}
}
