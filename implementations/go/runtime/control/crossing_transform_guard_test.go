package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestCrossingViewCarrierPreservesEachPublishedForm(t *testing.T) {
	for _, row := range []struct{ contract, fixture string }{
		{statusViewContract, "participant-status-view-v1/valid/running-episode.json"},
		{contextViewContract, "participant-context-view-v1/valid/network-posture-context.json"},
		{historyViewContract, "participant-history-view-v1/valid/truncated-history.json"},
		{injectDeliveryContract, "participant-inject-delivery-v1/valid/basic.json"},
	} {
		t.Run(row.contract, func(t *testing.T) {
			var payload json.RawMessage
			loadInjectFixture(t, row.fixture, &payload)
			view, err := crossingViewCarrier(participantProjection{Contract: row.contract, Payload: payload})
			if err != nil {
				t.Fatal(err)
			}
			carrier, err := view.single(row.contract)
			if err != nil || !sameCarrier(carrier, payload) {
				t.Fatalf("view changed its published content: %v", err)
			}
			if released, selectErr := view.single("unrelated-contract"); selectErr == nil || released != nil {
				t.Fatal("view was released under another contract")
			}
		})
	}
}

type unboundViewTransformer struct {
	crossingFixture

	view    CrossingView
	failure error
}

func (f *unboundViewTransformer) TransformView(context.Context, CrossingIntent, admission.Fragment, CrossingView) (CrossingView, error) {
	return f.view, f.failure
}

func TestRuntimeCrossingViewRejectsUnboundTransformations(t *testing.T) {
	owner, store := emptyOwner(t)
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	doc, err := transportObject(view)
	if err != nil {
		t.Fatal(err)
	}
	participant, _ := view.ParticipantAddress.Value()
	episode, _ := doc[keyEpisodeID].(string)
	viewID, _ := view.ViewId.Value()
	subject, err := crossingSubject(owner, statusViewContract, viewID, participant, episode, doc)
	if err != nil {
		t.Fatal(err)
	}
	cut := CrossingCut{Intent: CrossingIntent{ParticipantAddress: participant, EpisodeID: episode}, GovernedSubject: subject}
	original := participantProjection{Contract: statusViewContract, Payload: marshalControlWitness(view)}
	before := store.snapshot
	for _, row := range []struct{ name, field string }{
		{"foreign participant", keyParticipantAddress},
		{"foreign episode", keyEpisodeID},
		{"foreign snapshot", "source_snapshot_ref"},
		{"uncommitted view", "view_id"},
		{"missing required identity", ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			changed, copyErr := transportObject(view)
			if copyErr != nil {
				t.Fatal(copyErr)
			}
			if row.field == "" {
				delete(changed, "view_id")
			} else {
				changed[row.field] = "foreign-reference"
			}
			governed := unverifiedStatusFixture(t, changed)
			owner.crossing = &unboundViewTransformer{view: CrossingView{Status: &governed}}
			result, transformErr := owner.transformCrossingView(t.Context(), cut, original)
			if transformErr == nil || result.Payload != nil || !sameWire(before, store.snapshot) {
				t.Fatalf("unbound transformed view was released: %v", transformErr)
			}
		})
	}
}

func unverifiedStatusFixture(t *testing.T, document map[string]any) binding.ParticipantStatusViewV1 {
	t.Helper()
	var view binding.ParticipantStatusViewV1
	if err := encodeTo(document, &view); err != nil {
		t.Fatal(err)
	}
	return view
}

func TestRuntimeCrossingViewRejectsUnavailableProviderContent(t *testing.T) {
	owner, store := emptyOwner(t)
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	original := participantProjection{Contract: statusViewContract, Payload: marshalControlWitness(view)}
	before := store.snapshot
	for _, row := range []struct {
		name    string
		view    CrossingView
		failure error
	}{
		{name: "provider failure", failure: errors.New("private transformation failure")},
		{name: "no carrier"},
		{name: "wrong carrier", view: CrossingView{History: &binding.ParticipantHistoryViewV1{}}},
		{name: "ambiguous carrier", view: CrossingView{Status: &view, Context: &binding.ParticipantContextViewV1{}}},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner.crossing = &unboundViewTransformer{view: row.view, failure: row.failure}
			result, transformErr := owner.transformCrossingView(t.Context(), CrossingCut{}, original)
			if transformErr == nil || result.Payload != nil || !sameWire(before, store.snapshot) {
				t.Fatalf("unverified provider result was released: %v", transformErr)
			}
		})
	}
}

func TestCrossingViewCarrierRejectsMalformedAndUnknownForms(t *testing.T) {
	for _, view := range []participantProjection{
		{Contract: statusViewContract, Payload: json.RawMessage(`{"view_id":`)},
		{Contract: "unrecognized-contract", Payload: json.RawMessage(`{}`)},
	} {
		if carrier, err := crossingViewCarrier(view); err == nil || carrier != (CrossingView{}) {
			t.Fatalf("unverified projection yielded a carrier: %v", err)
		}
	}
}
