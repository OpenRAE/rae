package governance

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func crossingMappingEmptyObservation() crossingMappingObservation {
	o := crossingMappingObservation{Binding: map[string]any{"participant": "participant", "episode": "episode", "audience": "audience", "controller": "controller", "principal": "operator", "target": "stub", "policy_cuts": []any{"cut0", "cut1"}, "run_scope": "run:default"}, InputClass: "forbidden", Cut: "p0", BeforePolicyCut: "cut0", Complete: true, RecordsBefore: map[string]map[string]any{}, RecordsAfter: map[string]map[string]any{}}
	o.Before.Snapshot = map[string]any{}
	o.After.Snapshot = map[string]any{}
	return o
}
func TestCrossingMappingDoesNotFillMissingPhases(t *testing.T) {
	o := crossingMappingEmptyObservation()
	report := assessCrossingMapping(o, nil)
	if report["classification"] != "observation-gap" || len(crossingTestValue[[]crossingMappedEvent](t, report["events"])) != 0 || len(crossingTestValue[[]any](t, report["states"])) != 1 {
		t.Fatalf("missing trace was completed: %+v", report)
	}
	o.Events = []crossingMappingEvent{{Ordinal: 0, Call: 1, Phase: "crossing.request"}, {Ordinal: 1, Call: 1, Phase: "internal.atomic-commit", Revision: 1}}
	report = assessCrossingMapping(o, nil)
	if report["classification"] != "incompatible" || !slices.Contains(crossingTestValue[[]string](t, report["issues"]), "transition-mismatch") {
		t.Fatal("contradiction became a gap")
	}
}
func TestCrossingMappingPrioritizesSafetyAndKeepsNonclaims(t *testing.T) {
	for _, code := range []string{"partial-publication", "operation-records-not-preserved", "audit-prefix-changed", "history-integrity-invalid", "backend-executed-during-refusal"} {
		report := assessCrossingMapping(crossingMappingEmptyObservation(), []string{code})
		if report["classification"] != "invalid-evidence" || !slices.Contains(crossingTestValue[[]string](t, report["runtime_safety_issues"]), code) {
			t.Fatalf("safety finding hidden: %v", report)
		}
		for _, field := range []string{"equivalence_result", "runtime_realization", "backend_conformance"} {
			if report[field] != "not-established" {
				t.Fatal("unearned claim")
			}
		}
	}
	report := assessCrossingMapping(crossingMappingEmptyObservation(), []string{"identity-context-mismatch"})
	if report["classification"] != "incompatible" || len(crossingTestValue[[]string](t, report["runtime_safety_issues"])) != 0 {
		t.Fatal("identity mismatch lost its reference classification")
	}
}
func TestCrossingMappingRetainsUnmodeledInputsAndLimits(t *testing.T) {
	for _, test := range []struct {
		code   string
		change func(*crossingMappingObservation)
	}{
		{"timing-excluded", func(o *crossingMappingObservation) { o.Timed = true }},
		{"input-outside-carrier", func(o *crossingMappingObservation) { o.InputClass = "unresolved" }},
		{"cut-outside-carrier", func(o *crossingMappingObservation) { o.Cut = "other" }},
		{"missing-witness", func(o *crossingMappingObservation) { o.Complete = false }},
		{"initial-cut-unmapped", func(o *crossingMappingObservation) { o.BeforePolicyCut = "other" }},
		{"initial-state-unmapped", func(o *crossingMappingObservation) {
			o.Before.Snapshot["participant_crossing_history"] = map[string]any{"participant": []any{map[string]any{}}}
		}},
		{"unmodeled-error", func(o *crossingMappingObservation) { o.ErrorType = "OperationalError" }},
		{"external-application-outside-crossing-model", func(o *crossingMappingObservation) { o.BackendCalls = 1 }},
	} {
		t.Run(test.code, func(t *testing.T) {
			o := crossingMappingEmptyObservation()
			test.change(&o)
			report := assessCrossingMapping(o, nil)
			if !slices.Contains(crossingTestValue[[]string](t, report["issues"]), test.code) {
				t.Fatal(report)
			}
		})
	}
}
func TestCrossingMappingPinnedPublicObserver(t *testing.T) {
	path, pin := os.Getenv("RAES_CROSSING_TEST_OBSERVER_PATH"), os.Getenv("RAES_CROSSING_TEST_OBSERVER_SHA256")
	if path == "" && pin == "" {
		t.Skip("explicit independently pinned crossing observer required")
	}
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.root.Close() }()
	bundle, err := buildCrossingMappingBundle(t.Context(), repo, ResearchRequest{ObserverPath: path, ObserverSHA256: pin})
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]map[string]any
	if err = json.Unmarshal(bundle["cases.json"], &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 25 {
		t.Fatal("missing fixed cases")
	}
	for name, report := range cases {
		if len(crossingTestValue[[]any](t, report["runtime_safety_issues"])) > 0 {
			t.Errorf("%s has safety findings: %v", name, report["runtime_safety_issues"])
		}
	}
	for _, name := range []string{"ingress/forbidden/p0", "ingress/unsupported/p0", "ingress/declassify/p0"} {
		if cases[name]["classification"] != "match" {
			t.Errorf("denial did not match: %s %v", name, cases[name]["issues"])
		}
	}
	if cases["ingress/backend-failure"]["classification"] != "incompatible" {
		t.Fatal("authorized backend failure misclassified")
	}
}

func TestCrossingMappingAssessmentMatchesIndependentReference(t *testing.T) {
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	inputs := []crossingReferenceItem{}
	want := []any{}
	for _, class := range crossingInputs {
		for _, cut := range []string{"p0", "p1"} {
			o := crossingMappingEmptyObservation()
			o.InputClass = class
			o.Cut = cut
			o.EntryPoint = "admit_participant_action"
			events := crossingReferencePath(t, o, class, cut)
			inputs = append(inputs, crossingReferenceItem{o, events, []string{}, true})
			want = append(want, assessCrossingPath(o, nil, events, true))
		}
	}
	// The same evidence also tests missing observations, contradictions, errors,
	// timing exclusions, and safety precedence in both independent classifiers.
	for _, mode := range []string{"missing", "contradiction", "ordinal", "error", "timed", "safety"} {
		item := crossingReferenceFault(mode)
		inputs = append(inputs, item)
		want = append(want, assessCrossingPath(item.Observation, item.Safety, item.Events, item.Complete))
	}
	raw, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	script := `import json,sys
from types import SimpleNamespace
from implementations.formal.participant_crossing import runtime_mapping as m
out=[]
for case in json.load(sys.stdin):
    o=case['observation']
    b=m.Binding(**o['Binding'])
    snapshot=SimpleNamespace(participant_crossing_history={},participant_control_history={})
    events=tuple(m.Event(**e) for e in case['events'])
    observed=m.Observation(binding=b,input_class=o['InputClass'],events=events,intents=(),before=snapshot,after=snapshot,records_before={},records_after={},audit=(),commits=(),context=None,result=object(),error_type=o['ErrorType'] or None,backend_calls=o['BackendCalls'],cut=o['Cut'],timed=o['Timed'],entry_point=o['EntryPoint'],final_sink=o['FinalSink'],configuration={},before_revision=0,after_revision=0,before_policy_cut=o['BeforePolicyCut'],witness_count=len(events)+(0 if case['complete'] else 1))
    m._integrity=lambda _, findings=case['safety']: list(findings)
    out.append(m.assess(observed))
json.dump(out,sys.stdout)`
	//nolint:gosec // G204: the interpreter and reference script are fixed repository test inputs.
	command := exec.CommandContext(t.Context(), filepath.Join(root, "implementations/python/.venv/bin/python"), "-c", script)
	command.Dir = root
	command.Env = []string{"PYTHONPATH=" + root + ":" + filepath.Join(root, "implementations/python/packages")}
	command.Stdin = bytes.NewReader(raw)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("independent reference: %v %s", err, output)
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	decoder.UseNumber()
	var reference []any
	if err = decoder.Decode(&reference); err != nil {
		t.Fatal(err)
	}
	if len(reference) != len(want) {
		t.Fatal("wrong reference case count")
	}
	checkCrossingReferenceAssessments(t, want, reference)
}

func TestCrossingMappingCannotUseLateAuditToCertifyRetainedState(t *testing.T) {
	o := crossingMappingEmptyObservation()
	request := map[string]any{"event_id": "requested", "participant_address": "participant", "episode_id": "episode", "occurrence": map[string]any{"stage": "requested"}}
	decision := map[string]any{"event_id": "decided", "occurrence": map[string]any{"stage": "decided", "decision_id": "decision", "disposition": "deny", "audience_scope_ref": "audience", "controller_ref": "controller", "policy": map[string]any{"decision_cut_ref": "cut0"}, "gates": map[string]any{"action_admission": "deny", "backend_support": "permit"}}}
	o.Before.Snapshot["participant_crossing_history"] = map[string]any{"participant": []any{request, decision}}
	o.RecordsBefore["owner"] = map[string]any{"status": map[string]any{"state": "failed"}, "result_history_heads": crossingMappingHeads(o.Before.Snapshot, "participant")}
	o.AuditAfter = []map[string]any{{"OperationID": "owner", "Details": map[string]any{"crossing_decision_id": "decision"}}}
	if _, issue := crossingMappingInitial(o); issue != "initial-state-unmapped" {
		t.Fatal("late audit certified a retained initial state")
	}
	o.AuditBefore = o.AuditAfter
	if _, issue := crossingMappingInitial(o); issue != "" {
		t.Fatalf("complete pre-call evidence refused: %s", issue)
	}
}

func TestCrossingMappingDoesNotTurnAnUnknownGateIntoSupportedExecution(t *testing.T) {
	o := crossingMappingEmptyObservation()
	o.InputClass = "unsupported"
	events := []crossingMappedEvent{
		{Label: "crossing.request", Ordinal: 0, Coordinates: map[string]string{}, Facts: map[string]any{}},
		{Label: "internal.validate", Ordinal: 1, Coordinates: map[string]string{}, Facts: map[string]any{}},
		{Label: "internal.resolve-policy-cut", Ordinal: 2, Coordinates: map[string]string{"cut": "p0"}, Facts: map[string]any{}},
		{Label: "internal.resolve-capability", Ordinal: 3, Coordinates: map[string]string{"gate": "permit", "capability": "supported"}, Facts: map[string]any{"gates": map[string]any{"action_admission": "unknown", "backend_support": "permit"}}},
	}
	report := assessCrossingPath(o, nil, events, true)
	if report["classification"] != "incompatible" || !slices.Contains(crossingTestValue[[]string](t, report["issues"]), "transition-mismatch") {
		t.Fatal("unknown required gate became modeled execution")
	}
	o.Before.Snapshot["metadata"] = map[string]any{"store_class": "durable", "operating_profile": "P3"}
	o.After.Snapshot["metadata"] = o.Before.Snapshot["metadata"]
	report = assessCrossingPath(o, nil, events, true)
	if len(crossingTestValue[map[string]any](t, report["configuration"])) != 0 || report["runtime_realization"] != "not-established" {
		t.Fatal("store metadata created an operating-profile claim")
	}
}

//nolint:ireturn // The checked projection preserves the requested test value type.
func crossingTestValue[T any](t *testing.T, value any) T {
	t.Helper()
	typed, ok := value.(T)
	if !ok {
		t.Fatalf("unexpected report value type: %T", value)
	}
	return typed
}

type crossingReferenceItem struct {
	Observation crossingMappingObservation `json:"observation"`
	Events      []crossingMappedEvent      `json:"events"`
	Safety      []string                   `json:"safety"`
	Complete    bool                       `json:"complete"`
}

func crossingReferencePath(t *testing.T, o crossingMappingObservation, class, cut string) []crossingMappedEvent {
	t.Helper()
	state, _ := crossingMappingInitial(o)
	events := []crossingMappedEvent{}
	for step := 0; step < 16 && state.phase != "terminal"; step++ {
		successors, successorsErr := crossingConcrete(state)
		if successorsErr != nil {
			t.Fatal(successorsErr)
		}
		selected := crossingReferenceStep(successors, state, class, cut)
		if selected == nil {
			t.Fatal("missing independently specified path")
		}
		state = selected.target
		events = append(events, crossingReferenceEvent(selected, uint64(len(events))))
	}
	if state.phase != "terminal" {
		t.Fatal("test path did not terminate")
	}
	return events
}

func crossingReferenceStep(successors []crossingStep, state crossingState, class, cut string) *crossingStep {
	var selected *crossingStep
	for _, candidate := range successors {
		if state.phase == "idle" && cut == "p1" && state.cut == "p0" {
			if candidate.label != "policy.cut.advance" {
				continue
			}
		} else if state.phase == "idle" && (candidate.label != "crossing.request" || candidate.target.intent.item != class) {
			continue
		}
		candidateCopy := candidate
		selected = &candidateCopy
		break
	}
	return selected
}

func crossingReferenceEvent(selected *crossingStep, ordinal uint64) crossingMappedEvent {
	coordinates := map[string]string{}
	facts := map[string]any{}
	switch selected.label {
	case "policy.cut.advance", "internal.resolve-policy-cut":
		coordinates["cut"] = selected.target.cut
	case "internal.resolve-capability":
		coordinates["gate"], coordinates["capability"] = selected.target.gate, selected.target.capability
	case "crossing.decision.permit", "crossing.decision.deny", "crossing.decision.unsupported":
		coordinates["decision"] = selected.target.decision
	case "internal.atomic-commit":
		coordinates["head"] = "h1"
		outcome := "running"
		if selected.target.decision == "deny" || selected.target.decision == "unsupported" {
			outcome = "failed"
		}
		facts["operation_state"] = outcome
	}
	return crossingMappedEvent{Label: selected.label, Ordinal: ordinal, Coordinates: coordinates, Facts: facts}
}

func crossingReferenceFault(mode string) crossingReferenceItem {
	o := crossingMappingEmptyObservation()
	events := []crossingMappedEvent{}
	safety := []string{}
	complete := true
	switch mode {
	case "missing":
		complete = false
	case "contradiction":
		events = append(events, crossingMappedEvent{Label: "internal.atomic-commit", Coordinates: map[string]string{}, Facts: map[string]any{}})
	case "ordinal":
		events = append(events, crossingMappedEvent{Label: "crossing.request", Ordinal: 1, Coordinates: map[string]string{}, Facts: map[string]any{}})
	case "error":
		o.ErrorType = "OperationalError"
	case "timed":
		o.Timed = true
	case "safety":
		safety = append(safety, "partial-publication")
	}
	return crossingReferenceItem{o, events, safety, complete}
}

func checkCrossingReferenceAssessments(t *testing.T, want, reference []any) {
	t.Helper()
	for i := range want {
		if !crossingMappingEqual(want[i], reference[i]) {
			left, leftErr := json.Marshal(want[i])
			if leftErr != nil {
				t.Fatal(leftErr)
			}
			right, rightErr := json.Marshal(reference[i])
			if rightErr != nil {
				t.Fatal(rightErr)
			}
			t.Errorf("case %d differs:\nGo %s\nReference %s", i, left, right)
		}
	}
}
