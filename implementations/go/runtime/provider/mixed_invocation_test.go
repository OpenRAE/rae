package provider_test

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func mixedInvocationFixture(t *testing.T) provider.OperationRecordData {
	t.Helper()
	data := providerTranscriptFixture(t, "mixed-handoff", []string{"mixed-handoff-01", "mixed-handoff-02"}, "")
	inv := data.Invocation
	inv.MixedBinding = new(binding.MixedBackendExecutionBindingV1)
	readInvocationTranscriptFixture(t, "mixed-backend-execution-binding-v1/valid/mixed-handoff.json", inv.MixedBinding)
	for _, name := range []string{"mixed-handoff-01", "mixed-handoff-02", "mixed-handoff-03"} {
		var report binding.MixedBackendStageReportV1
		readInvocationTranscriptFixture(t, "mixed-backend-stage-report-v1/valid/"+name+".json", &report)
		inv.MixedReports = append(inv.MixedReports, report)
	}
	raw, err := os.ReadFile("../../contract/admission/testdata/mixed-stage-resolutions.json")
	if err != nil {
		t.Fatal(err)
	}
	var cuts map[string]struct {
		TimeState        *binding.TimeRuntimeStateV1 `json:"TimeState"`
		PostTimeState    *binding.TimeRuntimeStateV1 `json:"PostTimeState"`
		CompositionState json.RawMessage             `json:"CompositionState"`
	}
	if err = json.Unmarshal(raw, &cuts); err != nil {
		t.Fatal(err)
	}
	cut := cuts["mixed-handoff"]
	inv.MixedTime, inv.MixedPostTime, inv.MixedComposition = cut.TimeState, cut.PostTimeState, cut.CompositionState
	return data
}

func TestMixedInvocationRetainsItsExactCut(t *testing.T) {
	record := makeRecord(t, mixedInvocationFixture(t))
	if got := provider.OperationData(record).Invocation; got.MixedBinding == nil || len(got.MixedReports) != 3 || got.MixedComposition == nil {
		t.Fatalf("mixed cut was not retained: %+v", got)
	}
	restored, err := provider.DecodeOperationRecord(record.JSON())
	if err != nil || !provider.RecordsEqual(record, restored) {
		t.Fatalf("restore = %v", err)
	}
	plain := makeRecord(t, invocationTranscriptFixture(t))
	if strings.Contains(string(plain.JSON()), "Mixed") {
		t.Fatalf("a plain invocation changed its stored form: %s", plain.JSON())
	}
}

func TestMixedInvocationRefusesForeignOrIncompleteEvidence(t *testing.T) {
	var edge binding.MixedBackendExecutionBindingV1
	readInvocationTranscriptFixture(t, "mixed-backend-execution-binding-v1/valid/mixed-edge.json", &edge)
	var foreign binding.MixedBackendStageReportV1
	readInvocationTranscriptFixture(t, "mixed-backend-stage-report-v1/valid/mixed-edge-01.json", &foreign)
	for _, row := range []struct {
		name   string
		change func(*provider.InvocationState) error
	}{
		{"reports without binding", func(inv *provider.InvocationState) error {
			inv.MixedBinding, inv.MixedTime, inv.MixedComposition, inv.MixedPostTime = nil, nil, nil, nil
			return nil
		}},
		{"time without binding", func(inv *provider.InvocationState) error {
			inv.MixedBinding, inv.MixedComposition, inv.MixedPostTime, inv.MixedReports = nil, nil, nil, nil
			return nil
		}},
		{"post-time without binding", func(inv *provider.InvocationState) error {
			inv.MixedBinding, inv.MixedTime, inv.MixedComposition, inv.MixedReports = nil, nil, nil, nil
			return nil
		}},
		{"binding without time", func(inv *provider.InvocationState) error {
			inv.MixedTime = nil
			return nil
		}},
		{"binding without composition", func(inv *provider.InvocationState) error {
			inv.MixedComposition = nil
			return nil
		}},
		{"binding of another subject", func(inv *provider.InvocationState) error {
			inv.MixedBinding = &edge
			return nil
		}},
		{"report of another invocation", func(inv *provider.InvocationState) error {
			inv.MixedReports = append(inv.MixedReports, foreign)
			return nil
		}},
		{"report of another request", func(inv *provider.InvocationState) error {
			return inv.MixedReports[0].RequestDigest.UnmarshalJSON([]byte(`"sha256:` + strings.Repeat("b", 64) + `"`))
		}},
		{"changed duplicate stage", func(inv *provider.InvocationState) error {
			changed := inv.MixedReports[1]
			changed.Sequence = inv.MixedReports[0].Sequence
			inv.MixedReports = append(inv.MixedReports, changed)
			return nil
		}},
		{"report outside its contract", func(inv *provider.InvocationState) error {
			return inv.MixedReports[0].SchemaVersion.UnmarshalJSON([]byte(`"mixed-backend-stage-report/v2"`))
		}},
		{"composition without members", func(inv *provider.InvocationState) error {
			return editMixedJSON(&inv.MixedComposition, "active_component_ids", []string{})
		}},
		{"composition with an unknown field", func(inv *provider.InvocationState) error {
			return editMixedJSON(&inv.MixedComposition, "extra", 1)
		}},
		{"composition with a negative revision", func(inv *provider.InvocationState) error {
			return editMixedJSON(&inv.MixedComposition, "phase_revision", -1)
		}},
		{"time outside its contract", func(inv *provider.InvocationState) error {
			return inv.MixedTime.SchemaVersion.UnmarshalJSON([]byte(`"time-runtime-state/v2"`))
		}},
		{"more than 64 reports", func(inv *provider.InvocationState) error {
			for len(inv.MixedReports) <= 64 {
				inv.MixedReports = append(inv.MixedReports, inv.MixedReports[0])
			}
			return nil
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			data := mixedInvocationFixture(t)
			if err := row.change(data.Invocation); err != nil {
				t.Fatal(err)
			}
			if _, err := provider.NewOperationRecord(data); err == nil {
				t.Fatal("record admitted invalid mixed evidence")
			}
		})
	}
}

func TestMixedInvocationCutIsImmutableAndReportsAppendOnly(t *testing.T) {
	base := mixedInvocationFixture(t)
	base.Invocation.MixedPostTime = nil
	base.Invocation.MixedReports = base.Invocation.MixedReports[:2]
	before := makeRecord(t, base)
	audit := provider.AuditEvent{Action: "operation_invocation"}
	fill := func(record provider.OperationRecord) provider.AuditEvent {
		event := audit
		event.OperationID, _ = record.Receipt().OperationId.Value()
		event.Target = record.AdmissionContext().TargetScope
		event.Identity = record.AdmissionContext().ActorID
		event.Timestamp, _ = record.Status().UpdatedAt.Value()
		return event
	}
	grown := mixedInvocationFixture(t)
	after := makeRecord(t, grown)
	if err := provider.ValidateInvocationTransition(before, after, fill(after)); err != nil {
		t.Fatalf("append and first readback were refused: %v", err)
	}
	for _, row := range []struct {
		name   string
		from   provider.OperationRecord
		change func(*provider.InvocationState) error
	}{
		{"rewritten report", before, func(inv *provider.InvocationState) error {
			inv.MixedReports = inv.MixedReports[1:]
			return nil
		}},
		{"changed time cut", before, func(inv *provider.InvocationState) error {
			return otherMixedTime(&inv.MixedTime)
		}},
		{"changed composition cut", before, func(inv *provider.InvocationState) error {
			return editMixedJSON(&inv.MixedComposition, "history_head", "composition:other")
		}},
		{"dropped binding", before, func(inv *provider.InvocationState) error {
			inv.MixedBinding, inv.MixedTime, inv.MixedComposition, inv.MixedPostTime, inv.MixedReports = nil, nil, nil, nil, nil
			return nil
		}},
		{"replaced readback", after, func(inv *provider.InvocationState) error {
			return otherMixedTime(&inv.MixedPostTime)
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			data := mixedInvocationFixture(t)
			if err := row.change(data.Invocation); err != nil {
				t.Fatal(err)
			}
			next, err := provider.NewOperationRecord(data)
			if err != nil {
				t.Fatalf("record itself is invalid: %v", err)
			}
			if err = provider.ValidateInvocationTransition(row.from, next, fill(next)); !errors.Is(err, provider.ErrConflict) {
				t.Fatalf("transition = %v", err)
			}
		})
	}
}

func editMixedJSON(raw *json.RawMessage, key string, value any) error {
	var document map[string]any
	if err := json.Unmarshal(*raw, &document); err != nil {
		return err
	}
	document[key] = value
	encoded, err := json.Marshal(document)
	*raw = encoded
	return err
}

// otherMixedTime keeps a valid time state but changes its declaration digest.
func otherMixedTime(state **binding.TimeRuntimeStateV1) error {
	raw, err := json.Marshal(*state)
	if err != nil {
		return err
	}
	document := json.RawMessage(raw)
	if err = editMixedJSON(&document, "declaration_digest", "sha256:"+strings.Repeat("c", 64)); err != nil {
		return err
	}
	*state = new(binding.TimeRuntimeStateV1)
	return json.Unmarshal(document, *state)
}

// A mixed lifecycle authorization (participant-action) advances only its
// composition history. A governed action authorization (participant-crossing)
// advances its crossing and composition histories.
func TestMixedAuthorizationAdvancesOnlyItsCompositionHistory(t *testing.T) {
	const mixed = "mixed_composition_history:run.alpha"
	const crossing = "participant_crossing_history:participant.behavior.agent"
	const episode = "participant_episode_history:participant.behavior.agent"
	authorize := func(kind string, decision, result map[string]*string) error {
		input := recordInput(t)
		participant := strings.NewReplacer(`"operation_kind":"provisioning"`, `"operation_kind":"`+kind+`"`,
			`"domain":"provisioning"`, `"domain":"participant"`)
		decode(t, participant.Replace(receipt), &input.Receipt)
		decode(t, participant.Replace(status), &input.Status)
		input.DecisionHistoryHeads, input.ResultHistoryHeads = decision, nil
		claim := makeRecord(t, input)
		input.ResultHistoryHeads = result
		id, _ := claim.Receipt().OperationId.Value()
		stamp, _ := claim.Status().UpdatedAt.Value()
		return provider.ValidateInvocationTransition(claim, makeRecord(t, input), provider.AuditEvent{Timestamp: stamp,
			Action: "authorize_participant_action", Identity: "operator", Target: "target:stub", OperationID: id, Reason: "authorized", Allowed: true})
	}
	const lifecycle, action = "participant-action", "participant-crossing"
	cases := []struct {
		name, kind       string
		decision, result map[string]*string
		allowed          bool
	}{
		{"lifecycle", lifecycle, map[string]*string{mixed: new("phase")}, map[string]*string{mixed: new("attempt")}, true},
		{"action", action, map[string]*string{mixed: new("phase"), crossing: nil}, map[string]*string{mixed: new("attempt"), crossing: new("decision")}, true},
		{"action without crossing", action, map[string]*string{mixed: new("phase")}, map[string]*string{mixed: new("attempt")}, false},
		{"lifecycle with crossing", lifecycle, map[string]*string{mixed: new("phase"), crossing: nil}, map[string]*string{mixed: new("attempt"), crossing: new("decision")}, false},
		{"unchanged", lifecycle, map[string]*string{mixed: new("phase")}, map[string]*string{mixed: new("phase")}, false},
		{"cleared", lifecycle, map[string]*string{mixed: new("phase")}, map[string]*string{mixed: nil}, false},
		{"episode", lifecycle, map[string]*string{mixed: new("phase"), episode: nil}, map[string]*string{mixed: new("attempt"), episode: new("open")}, false},
		{"added", action, map[string]*string{crossing: nil}, map[string]*string{mixed: new("attempt"), crossing: new("decision")}, false},
		{"other kind", "participant-control", map[string]*string{mixed: new("phase")}, map[string]*string{mixed: new("attempt")}, false},
	}
	for _, test := range cases {
		if err := authorize(test.kind, test.decision, test.result); (err == nil) != test.allowed {
			t.Errorf("%s authorization returned %v", test.name, err)
		}
	}
}

// The request digest covers the schema-defaulted binding. A binding stored
// without its constant default fields joins the same request.
func TestMixedInvocationDigestUsesDefaultedBinding(t *testing.T) {
	data := mixedInvocationFixture(t)
	if _, err := provider.NewOperationRecord(data); err != nil {
		t.Fatalf("complete binding: %v", err)
	}
	raw, err := json.Marshal(data.Invocation.MixedBinding)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err = json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	delete(document, "schema_version")
	delete(document, "profile_revision")
	subject := requireType[map[string]any](t, document["subject"])
	delete(subject, "operation_kind")
	delete(requireType[map[string]any](t, subject["time"]), "required_comparison")
	if raw, err = json.Marshal(document); err != nil {
		t.Fatal(err)
	}
	sparse := new(binding.MixedBackendExecutionBindingV1)
	if err = json.Unmarshal(raw, sparse); err != nil {
		t.Fatal(err)
	}
	data.Invocation.MixedBinding = sparse
	if _, err = provider.NewOperationRecord(data); err != nil {
		t.Fatalf("binding without defaults: %v", err)
	}
	subject["transition_id"] = "transition.other"
	if raw, err = json.Marshal(document); err != nil || json.Unmarshal(raw, sparse) != nil {
		t.Fatal("changed binding")
	}
	if _, err = provider.NewOperationRecord(data); err == nil {
		t.Fatal("a changed binding joined the committed request")
	}
}
