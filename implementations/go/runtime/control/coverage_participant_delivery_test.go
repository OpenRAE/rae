package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type participantDeliveryUnavailable struct{}

func (participantDeliveryUnavailable) ResolveDelivery(context.Context, admission.Fragment, binding.ParticipantInjectApplicationV1,
	binding.InjectOccurrenceCorrelationV1, binding.RuntimeSnapshotV1) (InjectResolution, error) {
	return InjectResolution{}, errors.New("delivery resolver unavailable")
}

func TestParticipantDeliveryRefusesUnverifiedContentAndRecovers(t *testing.T) {
	owner, store, actor, application, resolver := participantScheduledDelivery(t)
	before, records, events := store.snapshot, len(store.records), len(store.events)
	checkDeliveryBeforeResolver(t, owner, store, actor, application)
	owner.delivery.resolver = participantDeliveryUnavailable{}
	receipt, err := owner.DeliverParticipantInject(t.Context(), actor, application)
	checkDeliveryRefused(t, receipt, err, fault.Conflict, "runtime-inject-delivery-unavailable")

	owner.delivery.resolver = resolver
	original := resolver.content
	if updateErr := setField(&resolver.content.ViewId, ""); updateErr != nil {
		t.Fatal(updateErr)
	}
	receipt, err = owner.DeliverParticipantInject(t.Context(), actor, application)
	checkDeliveryRefused(t, receipt, err, fault.InvalidInput, "runtime-command-invalid")
	if !sameWire(store.snapshot, before) || len(store.records) != records || len(store.events) != events {
		t.Fatal("delivery refusal changed the snapshot or operation history")
	}

	resolver.content = original
	receipt, err = owner.DeliverParticipantInject(t.Context(), actor, application)
	if err != nil {
		t.Fatalf("delivery could not recover with a verified resolver: %v", err)
	}
	id, _ := receipt.OperationId.Value()
	delivered, err := owner.InjectDelivery(t.Context(), actor, id)
	if err != nil || delivered == nil || store.snapshot.Revision != before.Revision+1 {
		t.Fatalf("verified delivery was not published exactly once: %v", err)
	}
	owner.delivery = nil
	if delivered, err := owner.InjectDelivery(t.Context(), actor, id); err == nil || delivered != nil {
		t.Fatalf("readback remained visible after delivery authority was removed: %v", err)
	}
}

func participantScheduledDelivery(t *testing.T) (*runtimeOwner, *startupStore, crossingIdentity, binding.ParticipantInjectApplicationV1, *directedDeliveryFixture) {
	t.Helper()
	owner, store, plan := participantDeliveryPlannerFixture(t)
	actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{directedParticipant, directedAudience}}}
	world := submitDirectedWorldFixture(t, owner, store, plan, actor)
	application, _, resolver := installScheduledDeliveryFixture(t, owner, store, plan, actor, world)
	return owner, store, actor, application, resolver
}

//nolint:ireturn // Planner fixtures use the sealed execution plan.
func participantDeliveryPlannerFixture(t *testing.T) (*runtimeOwner, *startupStore, planning.ExecutionPlan) {
	t.Helper()
	source, err := os.ReadFile("../../../../contracts/fixtures/sdl/participant-inject-delivery-v1/valid/participant-directed.yaml")
	if err != nil {
		t.Fatal(err)
	}
	authored := strings.NewReplacer(
		"    environment: [set-exercise-banner]", "    source: {name: operator-notice, version: \"*\"}",
		"    resources: {ram: 1 gib, cpu: 1}", "    resources: {ram: 1 gib, cpu: 1}\n    roles: {operator: {username: operator}}\n    injects: {briefing-inject: operator}",
	).Replace(string(source))
	return plannerRuntimeConfigured(t, authored, func(manifest *binding.BackendManifestV2, components *Components, _ *planning.Options) {
		configureDirectedDeliveryPlanner(t, manifest, components)
	})
}

func checkDeliveryBeforeResolver(t *testing.T, owner *runtimeOwner, store *startupStore, actor crossingIdentity, application binding.ParticipantInjectApplicationV1) {
	t.Helper()
	receipt, err := owner.DeliverParticipantInject(t.Context(), participantProjectionViewer{actor}, application)
	checkDeliveryRefused(t, receipt, err, fault.Authorization, "runtime-participant-audience-forbidden")
	unavailable := errors.New("participant snapshot unavailable")
	owner.store = participantProjectionStore{store, unavailable}
	receipt, err = owner.DeliverParticipantInject(t.Context(), actor, application)
	owner.store = store
	if !errors.Is(err, unavailable) || receipt.OperationId.Present() {
		t.Fatalf("delivery continued after losing the snapshot: %v", err)
	}
	foreign := application
	if updateErr := setField(&foreign.DeliveryAddress, "participant.behavior-specification.foreign.inject-delivery.notice"); updateErr != nil {
		t.Fatal(updateErr)
	}
	receipt, err = owner.DeliverParticipantInject(t.Context(), actor, foreign)
	if !errors.Is(err, provider.ErrConflict) || receipt.OperationId.Present() {
		t.Fatalf("a noncompiled delivery reached the resolver: %v", err)
	}
	foreign = application
	if updateErr := setField(&foreign.EpisodeId, "foreign-episode"); updateErr != nil {
		t.Fatal(updateErr)
	}
	receipt, err = owner.DeliverParticipantInject(t.Context(), actor, foreign)
	if !errors.Is(err, provider.ErrConflict) || receipt.OperationId.Present() {
		t.Fatalf("delivery crossed into another episode: %v", err)
	}
}

func checkDeliveryRefused(t *testing.T, receipt binding.ParticipantInjectDeliveryReceiptV1, err error, category fault.Category, code string) {
	t.Helper()
	var got *fault.Error
	if !errors.As(err, &got) || got.Category() != category || got.Code() != code || receipt.OperationId.Present() {
		t.Fatalf("invalid delivery returned a receipt or wrong error: %v", err)
	}
}

func TestParticipantDeliveryCannotBorrowAnotherControlOccurrence(t *testing.T) {
	var raw json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-occurrence-v2/valid/accepted-handoff.json", &raw)
	var event binding.ParticipantControlOccurrenceV2
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	snapshot, application := deliveryControlFixture(t, event, raw)
	participant, _ := event.ParticipantAddress.Value()
	for _, row := range []struct {
		name       string
		occurrence json.RawMessage
		accepted   bool
	}{
		{"matching accepted occurrence", raw, true},
		{"wrong occurrence ID", json.RawMessage(`{"event_id":"other-occurrence"}`), false},
		{"unreadable occurrence", json.RawMessage(`1`), false},
		{"missing occurrence", nil, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			verifyParticipantDeliveryOccurrence(t, snapshot, application, participant, row.occurrence, event, row.accepted)
		})
	}
	application.Control = binding.ParticipantInjectApplicationV1{}.Control
	if _, retained, err := deliveryControlOccurrence(snapshot, application); !errors.Is(err, provider.ErrConflict) || retained != nil {
		t.Fatalf("a reference-free delivery borrowed an occurrence: %v", err)
	}
}

func verifyParticipantDeliveryOccurrence(t *testing.T, cut binding.RuntimeSnapshotV1, application binding.ParticipantInjectApplicationV1,
	participant string, occurrence json.RawMessage, event binding.ParticipantControlOccurrenceV2, accepted bool) {
	t.Helper()
	events := make([]json.RawMessage, 0, 1)
	if occurrence != nil {
		events = append(events, occurrence)
	}
	if err := setField(&cut.ParticipantControlHistory, map[string][]json.RawMessage{participant: events}); err != nil {
		t.Fatal(err)
	}
	result, retained, err := deliveryControlOccurrence(cut, application)
	if !accepted {
		if err == nil || retained != nil || result.EventId.Present() {
			t.Fatalf("unrelated journal entry returned authority: %v", err)
		}
		return
	}
	if err != nil || !sameCarrier(occurrence, retained) || !sameWire(event, result) {
		t.Fatalf("exact occurrence did not return its retained proof: %v", err)
	}
}
