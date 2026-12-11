package control

import (
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeInjectProjectionBindsTheDeliveredItemToTheAdmittedCut(t *testing.T) {
	owner, store := emptyOwner(t)
	var content binding.ParticipantInjectDeliveryV1
	loadInjectFixture(t, "participant-inject-delivery-v1/valid/basic.json", &content)
	application, correlation := deliveryProjectionCoordinates(t, content)
	var evidence map[string]any
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-crossing-evidence-v1/valid/example.json", &evidence)
	proof, err := admission.AdmitFragment(owner.validator, admission.ParticipantCrossingEvidence, evidence, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	resolve := InjectResolution{Content: content, Evidence: proof, Cut: LiveCut{RequestRef: "delivery-request-1", EffectiveOrder: 6}}
	spec := injectDeliverySpec{Participant: "participant.behavior.reader", Audience: "audience.participant.red-agent",
		Projection: "disclosure.briefing", Observation: "participant.observation-boundary.reader",
		ResultItem: "content.item.result", Requirements: []string{"evidence-requirement:crossing-decision"}}
	intent, raw, err := owner.admitDeliveryProjection(store.snapshot, application, spec, correlation, resolve)
	if err != nil || len(raw) == 0 || intent.EffectiveOrder != 6 || intent.AudienceScopeRef != spec.Audience ||
		intent.ActionOrProjectionRef != spec.Projection || intent.ParticipantAddress != spec.Participant {
		t.Fatalf("delivery projection failed to retain the selected coordinates: %+v, %v", intent, err)
	}
	checkRefusedDeliveryProjection(t, owner, store.snapshot, application, spec, correlation, resolve)
}

func TestRuntimeInjectProjectionCommitsDeliveryWithThePinnedPolicy(t *testing.T) {
	owner, store := emptyOwner(t)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery")
	baseline := store.snapshot
	actor := startupIdentity("operator")
	var content binding.ParticipantInjectDeliveryV1
	loadInjectFixture(t, "participant-inject-delivery-v1/valid/basic.json", &content)
	projection := prepareCrossingDeliveryFixture(t, owner, baseline, &content)
	intent := projection.intent
	claim, err := owner.projectionClaim(actor, intent, "deliver-pinned-result")
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := owner.projectionCandidate(claim, baseline, intent.ParticipantAddress)
	if err != nil {
		t.Fatal(err)
	}
	spec := &injectDeliverySpec{Policy: "policy:other", PolicyRevision: "1"}
	if _, _, rejected := owner.deliverCrossingProjection(t.Context(), actor, baseline, intent, candidate, projection.projection, spec); !errors.Is(rejected, provider.ErrConflict) ||
		store.snapshot.Revision != baseline.Revision {
		t.Fatalf("delivery used an unpinned crossing policy: %v", rejected)
	}
	spec.Policy = "policy:delivery"
	got, receipt, err := owner.deliverCrossingProjection(t.Context(), actor, baseline, intent, candidate, projection.projection, spec)
	if err != nil || !sameCarrier(json.RawMessage(got), content) || store.snapshot.Revision != baseline.Revision+1 {
		t.Fatalf("delivery did not commit its verified projection: %v", err)
	}
	histories, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	if len(histories[intent.ParticipantAddress]) != 4 {
		t.Fatalf("delivery committed %d crossing events", len(histories[intent.ParticipantAddress]))
	}
	replayed, replay, err := owner.deliverCrossingProjection(t.Context(), actor, store.snapshot, intent, candidate, projection.projection, spec)
	if err != nil || !sameWire(receipt, replay) || !sameCarrier(json.RawMessage(replayed), content) ||
		store.snapshot.Revision != baseline.Revision+1 {
		t.Fatalf("delivery replay made a second commit: %v", err)
	}
}

type crossingDeliveryFixture struct {
	intent     CrossingIntent
	projection participantProjection
}

func prepareCrossingDeliveryFixture(t *testing.T, owner *runtimeOwner, baseline provider.SnapshotState,
	content *binding.ParticipantInjectDeliveryV1) crossingDeliveryFixture {
	t.Helper()
	policy, err := admission.AdmitFragment(owner.validator, admission.CrossingPolicy, map[string]any{
		"policy_id": "policy:delivery", "policy_revision": "1", "policy_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"policy_decision_ref": "policy-decision:delivery", "decision_cut_ref": "policy-cut:delivery", "effective_order": json.Number("1"),
		"valid_from_order": json.Number("1"), "valid_until_order": json.Number("50"),
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	owner.crossing = &crossingFixture{policy: policy}
	application, _ := content.Application.Value()
	if updateErr := setField(&application.ExpectedSnapshotRevision, baseline.Revision); updateErr != nil {
		t.Fatal(updateErr)
	}
	if updateErr := setField(&content.Application, application); updateErr != nil {
		t.Fatal(updateErr)
	}
	if updateErr := setField(&content.SourceSnapshotRef, "runtime.snapshot.revision."+strconv.FormatInt(baseline.Revision, 10)); updateErr != nil {
		t.Fatal(updateErr)
	}
	body, err := transportObject(content)
	if err != nil {
		t.Fatal(err)
	}
	participant, _ := content.ParticipantAddress.Value()
	episode, _ := content.EpisodeId.Value()
	view, _ := content.ViewId.Value()
	subject, err := crossingSubject(owner, injectDeliveryContract, view, participant, episode, body)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := projectionIntent(baseline.Snapshot, participant, episode, "disclosure.briefing", subject, CrossingEvidence{
		AudienceScopeRef: "audience:reader", AuthorizationScope: "scope:reader", RequiredEvidenceRefs: []string{"requirement:crossing-review"},
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		ObjectMarkingRefs: []string{"marking:reader"}, LossAndLimitations: []string{"limitation:bounded-disclosure"},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	return crossingDeliveryFixture{intent, participantProjection{Contract: injectDeliveryContract, Payload: raw}}
}

func deliveryProjectionCoordinates(t *testing.T, content binding.ParticipantInjectDeliveryV1) (
	binding.ParticipantInjectApplicationV1, binding.InjectOccurrenceCorrelationV1) {
	t.Helper()
	fromContent, _ := content.Application.Value()
	fromCorrelation, _ := content.Correlation.Value()
	var application binding.ParticipantInjectApplicationV1
	if err := encodeTo(fromContent, &application); err != nil {
		t.Fatal(err)
	}
	var correlation binding.InjectOccurrenceCorrelationV1
	if err := encodeTo(fromCorrelation, &correlation); err != nil {
		t.Fatal(err)
	}
	return application, correlation
}

func checkRefusedDeliveryProjection(t *testing.T, owner *runtimeOwner, baseline provider.SnapshotState,
	application binding.ParticipantInjectApplicationV1, spec injectDeliverySpec, correlation binding.InjectOccurrenceCorrelationV1, resolved InjectResolution) {
	t.Helper()
	for _, row := range []struct {
		name   string
		mutate func(*injectDeliverySpec, *InjectResolution)
	}{
		{"unlinked result item", func(s *injectDeliverySpec, _ *InjectResolution) { s.ResultItem = "content.other" }},
		{"alternate projection", func(s *injectDeliverySpec, _ *InjectResolution) { s.Projection = "disclosure.other" }},
		{"alternate audience", func(s *injectDeliverySpec, _ *InjectResolution) { s.Audience = "audience.other" }},
		{"missing requirement", func(s *injectDeliverySpec, _ *InjectResolution) {
			s.Requirements = []string{"evidence-requirement:other"}
		}},
		{"foreign request", func(_ *injectDeliverySpec, r *InjectResolution) { r.Cut.RequestRef = "other-request" }},
		{"invalid effective order", func(_ *injectDeliverySpec, r *InjectResolution) { r.Cut.EffectiveOrder = -1 }},
	} {
		t.Run(row.name, func(t *testing.T) {
			changedSpec, changedResult := spec, resolved
			row.mutate(&changedSpec, &changedResult)
			if _, body, err := owner.admitDeliveryProjection(baseline, application, changedSpec, correlation, changedResult); body != nil || !errors.Is(err, provider.ErrConflict) {
				t.Fatalf("delivery escaped its admitted cut: %v", err)
			}
		})
	}
}

func TestRuntimeInjectDeliveryControlPinsTheAcceptedOccurrence(t *testing.T) {
	var raw json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-occurrence-v2/valid/accepted-handoff.json", &raw)
	var event binding.ParticipantControlOccurrenceV2
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	snapshot, application := deliveryControlFixture(t, event, raw)
	selected, retained, err := deliveryControlOccurrence(snapshot, application)
	if err != nil || !sameCarrier(event, selected) || !sameCarrier(retained, raw) {
		t.Fatalf("delivery lost the retained authority occurrence: %v", err)
	}
	claim, _ := selected.Occurrence.Value()
	var detail deliveryControlDetail
	if err := json.Unmarshal(claim, &detail); err != nil {
		t.Fatal(err)
	}
	evidence, _ := selected.EvidenceRefs.Value()
	spec := &injectControlSpec{Transition: detail.Transition, Controller: detail.Controller,
		ScopeAddresses: detail.Scopes, EvidenceRefs: evidence}
	if _, refs, err := checkedDeliveryControlDetail(selected, detail.Kind, spec); err != nil || len(refs) != len(evidence) {
		t.Fatalf("the accepted occurrence did not satisfy its authority requirement: %v", err)
	}
	spec.ScopeAddresses = []string{"provision.node.other"}
	if _, _, err := checkedDeliveryControlDetail(selected, detail.Kind, spec); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("the occurrence granted unrelated scope: %v", err)
	}
	if err := setField(&application.EpisodeId, "another-episode"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := deliveryControlOccurrence(snapshot, application); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("a control occurrence from a different episode was accepted: %v", err)
	}
}

func deliveryControlFixture(t *testing.T, event binding.ParticipantControlOccurrenceV2, raw json.RawMessage) (
	binding.RuntimeSnapshotV1, binding.ParticipantInjectApplicationV1) {
	t.Helper()
	id, _ := event.EventId.Value()
	participant, _ := event.ParticipantAddress.Value()
	episode, _ := event.EpisodeId.Value()
	digest, err := commitmentOf(raw)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot binding.RuntimeSnapshotV1
	if err := setField(&snapshot.ParticipantControlHistory, map[string][]json.RawMessage{participant: {raw}}); err != nil {
		t.Fatal(err)
	}
	var application binding.ParticipantInjectApplicationV1
	if err := encodeTo(map[string]any{"participant_address": participant, "episode_id": episode,
		"control": map[string]any{"event_id": id, "occurrence_revision": 1, "digest": digest}}, &application); err != nil {
		t.Fatal(err)
	}
	return snapshot, application
}
