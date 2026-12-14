package main

import (
	"context"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance/realization"
)

func TestFormalParticipantAdaptersRejectAlteredControlFixtures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, obligation, field string
		value                   any
	}{
		{"visibility-timeline", "hidden-vs-visible-projection", "positive_sdl", "name: minimal\n"},
		{"visibility-syntax", "hidden-vs-visible-projection", "positive_sdl", "name: [\n"},
		{"action-classes", "fail-closed-action-applicability", "positive_sdl", "name: minimal\n"},
		{"action-result", "fail-closed-action-applicability", "negative_result", nil},
		{"snapshot-shape", "shared-state-effects", "positive_snapshot", true},
		{"event-shape", "evidence-labeled-attribution", "positive_event", nil},
		{"missing-strong-controls", "evidence-labeled-attribution", "strong_support_classes", []any{}},
		{"outcome-joins", "participant-local-outcome-separation", "positive_sdl", "name: minimal\n"},
		{"outcome-history", "participant-local-outcome-separation", "history_without_interpretation", nil},
		{"backend-shape", "realization-profile-honesty", "backend_manifest", true},
		{"envelope-shape", "realization-profile-honesty", "realization_envelope", true},
		{"backend-binding", "realization-profile-honesty", "backend_manifest", map[string]any{}},
		{"realization-syntax", "realization-profile-honesty", "positive_sdl", "name: [\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data, err := formalDecodeModel(formalParticipantInputs)
			if err != nil {
				t.Fatal(err)
			}
			row := formalObject(formalObject(data["obligations"])[test.obligation])
			row[test.field] = test.value
			owner, err := admission.New()
			if err != nil {
				t.Fatal(err)
			}
			if err = alteredFormalParticipantProbe(t.Context(), owner, test.obligation, row); err == nil {
				t.Fatal("an altered control fixture produced a passing observation")
			}
		})
	}
}

func alteredFormalParticipantProbe(ctx context.Context, owner *admission.Validator, id string, row map[string]any) error {
	switch id {
	case "hidden-vs-visible-projection":
		return formalHiddenProbe(ctx, row)
	case "fail-closed-action-applicability":
		return formalActionProbe(ctx, owner, row)
	case "shared-state-effects":
		return formalSharedStateProbe(owner, row)
	case "evidence-labeled-attribution":
		return formalAttributionProbe(row)
	case "participant-local-outcome-separation":
		return formalOutcomeProbe(ctx, owner, row)
	default:
		return formalRealizationProbe(ctx, row)
	}
}

func TestFormalParticipantCancellationCannotProducePassingEvidence(t *testing.T) {
	t.Parallel()
	data, err := formalDecodeModel(formalParticipantInputs)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for id, raw := range formalObject(data["obligations"]) {
		row := formalObject(raw)
		input := &formalParticipantInput{ID: id, Positive: formalStringField(row, "positive_test_ref"), Negative: formalStringField(row, "negative_test_ref")}
		if got, observeErr := observeFormalParticipant(ctx, input); observeErr == nil || got.Result != nil {
			t.Errorf("cancelled obligation %s returned evidence: %+v, %v", id, got, observeErr)
		}
	}
	harness := &formalScriptedHarness{}
	if _, err = harness.Execute(ctx, realization.Request{}); err == nil || len(harness.calls) != 0 {
		t.Fatal("cancelled scripted probe was executed")
	}
	if _, err = harness.Execute(t.Context(), realization.Request{}); err == nil {
		t.Fatal("positive scripted probe without a plan was executed")
	}
}
