package main

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/conformance/realization"
)

func TestFormalParticipantReferencePairsExecuteNativeChecks(t *testing.T) {
	data, err := formalDecodeModel(formalParticipantInputs)
	if err != nil {
		t.Fatal(err)
	}
	rows := formalObject(data["obligations"])
	if len(rows) != 7 {
		t.Fatalf("obligations=%d", len(rows))
	}
	for id, raw := range rows {
		t.Run(id, func(t *testing.T) { checkFormalParticipantPair(t, id, formalObject(raw)) })
	}
}

func TestFormalScriptedEvidenceRejectsFalseRealizationFlags(t *testing.T) {
	data, err := formalDecodeModel(formalParticipantInputs)
	if err != nil {
		t.Fatal(err)
	}
	row := formalObject(formalObject(data["obligations"])["realization-profile-honesty"])
	selection, err := formalHonestyTarget(row)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := selection.target.Realize(t.Context(), []byte(selection.source), selection.backend)
	if err != nil {
		t.Fatal(err)
	}
	plan := observed.Plan.Provisioning()
	request := realization.Request{ProbeDigest: selection.probe, Plan: &plan, EnvelopeDigest: selection.envelope, ConfigurationDigest: selection.configuration, ObserverVersion: "1.0.0"}
	harness := &formalScriptedHarness{}
	good, err := harness.Execute(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if err = formalCheckScriptedEvidence(request, good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*realization.Evidence){
		"not-accepted":        func(e *realization.Evidence) { e.Accepted = false },
		"no-driver":           func(e *realization.Evidence) { e.DriverInvoked = false },
		"no-native-mutation":  func(e *realization.Evidence) { e.NativeMutated = false },
		"portable-noop":       func(e *realization.Evidence) { e.PortableAfter = e.PortableBefore },
		"native-noop":         func(e *realization.Evidence) { e.NativeAfter = e.NativeBefore },
		"missing-cleanup":     func(e *realization.Evidence) { e.CleanupVerified = false },
		"residual-state":      func(e *realization.Evidence) { e.ResidualState = []string{"provision.node.vm"} },
		"missing-observation": func(e *realization.Evidence) { e.Observations = nil },
	} {
		t.Run(name, func(t *testing.T) {
			changed := good
			change(&changed)
			if formalCheckScriptedEvidence(request, changed) == nil {
				t.Fatal("false realization evidence admitted")
			}
		})
	}
}

func checkFormalParticipantPair(t *testing.T, id string, row map[string]any) {
	t.Helper()
	request := &formalParticipantInput{ID: id, Positive: formalStringField(row, "positive_test_ref"), Negative: formalStringField(row, "negative_test_ref")}
	got, err := observeFormalParticipant(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(got.Result)
	if err != nil {
		t.Fatal(err)
	}
	result, err := formalDecodeModel(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if result["positive_outcome"] != "passed" || result["negative_outcome"] != "passed" || result["claim_scope"] == "" {
		t.Fatal("incomplete native observation")
	}
	request.Negative = "unknown-reference"
	if _, err := observeFormalParticipant(t.Context(), request); err == nil {
		t.Fatal("unmapped reference accepted")
	}
}
