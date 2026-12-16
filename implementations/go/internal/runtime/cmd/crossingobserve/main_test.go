package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func crossingFixtureInput(t *testing.T) observerInput {
	t.Helper()
	root, err := filepath.Abs("../../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	raw := readCrossingFixture(t, root, "implementations/go/processor/testdata/compiled-participant-reference-2.json")
	var rows []struct {
		Name   string          `json:"name"`
		Source json.RawMessage `json:"source"`
	}
	if err = json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	var source json.RawMessage
	for _, row := range rows {
		if row.Name == "participant_behavior_runtime_carries_act607_authority_scope_metadata" {
			source = append(json.RawMessage{}, row.Source...)
		}
	}
	implementation := readCrossingFixture(t, root, "implementations/go/contract/runtime/testdata/participant-binding.json")
	if source == nil {
		t.Fatal("fixed native fixture is missing")
	}
	decision := readCrossingFixture(t, root, "implementations/go/contract/admission/testdata/participant-decision-runtime-reference.json")
	flow := readCrossingFixture(t, root, "implementations/go/contract/admission/testdata/flow-resolution.json")
	controlRaw := readCrossingFixture(t, root, "contracts/fixtures/participant-runtime/participant-control-evaluation-v2/valid/dependency-chain.json")
	controlRowsRaw := readCrossingFixture(t, root, "implementations/go/processor/testdata/compiled-participant-reference-7.json")
	if err = json.Unmarshal(controlRowsRaw, &rows); err != nil {
		t.Fatal(err)
	}
	var controlSource json.RawMessage
	for _, row := range rows {
		if row.Name == "a_rev1_binding_joins_the_source_controller_and_compiles_to_a_typed_control_child" {
			controlSource = row.Source
		}
	}
	return observerInput{Scenario: source, Implementation: implementation, Decision: decision, Flow: flow, Control: controlRaw, ControlScenario: controlSource}
}

func TestCrossingObserverRejectsMalformedRequestsWithoutPayloadDisclosure(t *testing.T) {
	for _, raw := range []string{`{}`, `{"version":1,"version":1,"operation":"observe-crossing-cases","input":{}}`, `{"version":1,"operation":"command:private","input":{}}`, `{"version":1,"operation":"observe-crossing-cases","input":{},"extra":"private"}`} {
		var stdout, stderr bytes.Buffer
		if code := run(t.Context(), bytes.NewBufferString(raw), &stdout, &stderr); code == 0 || stdout.Len() != 0 || bytes.Contains(stderr.Bytes(), []byte("private")) {
			t.Fatal("malformed request was admitted or disclosed")
		}
	}
}

func TestCrossingObserverIngressUsesPublicAdmissionAndRetainsEvidence(t *testing.T) {
	input := crossingFixtureInput(t)
	for _, item := range []string{"plain", "forbidden", "unsupported"} {
		t.Run(item, func(t *testing.T) { checkObserverIngress(t, input, item) })
	}
}

func TestCrossingObserverRunsAllDeclaredCasesAtTheirOwners(t *testing.T) {
	observed, err := observeCrossingCases(t.Context(), crossingFixtureInput(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(observed) != 25 {
		t.Fatalf("observed %d cases, want the complete 25-case inventory", len(observed))
	}
	for name, row := range observed {
		if !row.Complete {
			t.Fatalf("case %s returned incomplete apparatus evidence", name)
		}
	}
	for _, name := range []string{"ingress/transform/p0", "ingress/transform/p1", "ingress/declassify/p1"} {
		if observed[name].BackendCalls != 1 {
			t.Fatalf("%s did not dispatch the governed action", name)
		}
	}
	for _, name := range []string{"replay/same-cut/retry", "replay/later-cut/retry", "replay/changed-input/retry"} {
		if observed[name].BackendCalls != 0 {
			t.Fatal("retry repeated an effect")
		}
	}
}

func TestCrossingObserverV2RunsPublicSelectionWithIdentityAndEpochChecks(t *testing.T) {
	input := crossingFixtureInput(t)
	for _, mode := range []string{"valid", "missing-identity", "wrong-participant", "stale-epoch"} {
		t.Run(mode, func(t *testing.T) { checkObserverV2(t, input, mode) })
	}
}

func TestCrossingObserverFinalSinkUsesAdmittedRelation(t *testing.T) {
	for _, mode := range []string{"permit", "deny"} {
		t.Run(mode, func(t *testing.T) { checkObserverFinalSink(t, mode) })
	}
}

func TestCrossingObserverProviderSeparatesParentAndEffectOwner(t *testing.T) {
	fixture, err := newObserverFixture(t.Context(), crossingFixtureInput(t), "provider", "p0")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := fixture.observe(t.Context(), "plain", "p0", false)
	if err != nil {
		_ = fixture.close()
		t.Fatal(err)
	}
	owner, err := fixture.observeEffects(t.Context())
	closeErr := fixture.close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	parent.finish(t.Context())
	owner.finish(t.Context())
	if parent.BackendCalls != 0 {
		t.Fatal("denied parent reached backend")
	}
	if observerEvaluations(parent) == 0 {
		t.Fatalf("parent has no admitted provider evaluation: error=%s intents=%+v events=%v audit=%+v", parent.ErrorType, parent.Intents, parent.Events, parent.AuditAfter)
	}
	if observerControls(owner) == 0 {
		t.Fatalf("independent effect did not reach its control owner: error=%s audits=%v", owner.ErrorType, owner.AuditAfter)
	}
	phases := map[string]bool{}
	for _, event := range owner.Events {
		phases[event.Phase] = true
	}
	for _, phase := range []string{"crossing.request", "internal.validate", "internal.resolve-policy-cut", "internal.resolve-capability", "internal.prepare-record", "internal.atomic-commit"} {
		if !phases[phase] {
			t.Fatalf("owner did not expose actual phase %s: complete=%v events=%v", phase, owner.Complete, owner.Events)
		}
	}
}

func observerEvaluations(o *crossingObservation) int {
	rows, _ := o.After.Snapshot.ParticipantControlEvaluationHistory.Value()
	return len(rows[observerParticipant])
}
func observerControls(o *crossingObservation) int {
	rows, _ := o.After.Snapshot.ParticipantControlHistory.Value()
	return len(rows[observerParticipant])
}

type observerNoAudience struct{ observerIdentity }

func (observerNoAudience) ParticipantAudienceSubjects() []control.ParticipantAudienceBinding {
	return nil
}

func TestCrossingObserverMixedAdmissionRetainsIndependentRefusalChecks(t *testing.T) {
	input := crossingFixtureInput(t)
	for _, mode := range []string{"missing-identity", "wrong-participant", "missing-audience", "linked-selection"} {
		t.Run(mode, func(t *testing.T) { checkObserverMixedRefusal(t, input, mode) })
	}
}

func TestCrossingObserverHandoffCarrierPassesPublicAdmission(t *testing.T) {
	operation, err := (&observerControlResolver{}).EffectOperation(t.Context(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if operation == nil || admission.CheckFragment(operation.Intent, admission.ParticipantControlIntent) != nil {
		t.Fatal("handoff owner received no admitted intent")
	}
}

func TestCrossingObserverMixedParentAndOwnerReplayDoNotRepeatEffects(t *testing.T) {
	fixture, err := newObserverFixture(t.Context(), crossingFixtureInput(t), "provider", "p0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fixture.close() }()
	parent, err := fixture.observe(t.Context(), "plain", "p0", false)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := fixture.observe(t.Context(), "plain", "p0", false)
	if err != nil {
		t.Fatal(err)
	}
	if !sameObserverValue(parent.Receipt, retry.Receipt) || len(retry.Commits) != 0 || retry.BackendCalls != 0 || !sameObserverValue(retry.Before, retry.After) {
		t.Fatal("parent retry repeated publication or dispatch")
	}
	owner, err := fixture.observeEffects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	replay, err := fixture.observeEffects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !sameObserverValue(owner.Result, replay.Result) || len(replay.Commits) != 0 || !sameObserverValue(replay.Before, replay.After) {
		t.Fatal("effect retry repeated its owner transition")
	}
}
func checkObserverIngress(t *testing.T, input observerInput, item string) {
	t.Helper()

	fixture, err := newObserverFixture(t.Context(), input, item, "p0")
	if err != nil {
		t.Fatal(err)
	}
	observation, err := fixture.observe(t.Context(), item, "p0", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = fixture.plane.Close(); err != nil {
		t.Fatal(err)
	}
	observation.finish(t.Context())
	if !observation.Complete || len(observation.Events) == 0 || observation.Before.Revision >= observation.After.Revision {
		t.Fatalf("missing fresh observation: %+v", observation)
	}
	if item == "plain" && observation.BackendCalls != 1 {
		t.Fatal("authorized action not executed")
	}
	if item != "plain" && observation.BackendCalls != 0 {
		t.Fatal("refused crossing executed backend")
	}
	if len(observation.Commits) == 0 || len(observation.RecordsAfter) <= len(observation.RecordsBefore) {
		t.Fatal("missing owned publication witnesses")
	}
}
func checkObserverV2(t *testing.T, input observerInput, mode string) {
	t.Helper()

	fixture, err := newObserverFixture(t.Context(), input, "v2/"+mode, "p0")
	if err != nil {
		t.Fatal(err)
	}
	observation, err := fixture.observeV2(t.Context(), mode)
	closeErr := fixture.close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	observation.finish(t.Context())
	if !observation.Complete {
		t.Fatal("v2 observation did not settle")
	}
	if mode == "valid" && observation.ErrorType != "" {
		t.Fatalf("valid selection refused: %s", observation.ErrorType)
	}
	if mode != "valid" && observation.ErrorType == "" {
		t.Fatal("invalid identity or epoch admitted")
	}
}
func checkObserverFinalSink(t *testing.T, mode string) {
	t.Helper()

	fixture, err := newObserverFixture(t.Context(), crossingFixtureInput(t), "egress/"+mode, "p0")
	if err != nil {
		t.Fatal(err)
	}
	observed, err := fixture.observeEgress(t.Context())
	closeErr := fixture.close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	observed.finish(t.Context())
	if mode == "permit" && observed.ErrorType != "" {
		t.Fatalf("admitted sink refused: %s", observed.ErrorType)
	}
	if mode == "deny" && observed.ErrorType != "AuthorizationError" {
		t.Fatalf("denied sink was released: %s", observed.ErrorType)
	}
	if mode == "permit" {
		requireProjectionFacts(t, observed)
	}
	if !observed.Complete {
		t.Fatal("incomplete trace")
	}
}
func checkObserverMixedRefusal(t *testing.T, input observerInput, mode string) {
	t.Helper()

	fixture, err := newObserverFixture(t.Context(), input, "provider", "p0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fixture.close() }()
	action := fixture.action
	var identity control.Identity = fixture.identity
	switch mode {
	case "missing-identity":
		identity = nil
	case "wrong-participant":
		identity = observerIdentity{participant: "participant.foreign"}
	case "missing-audience":
		identity = observerNoAudience{fixture.identity}
	case "linked-selection":
		action = observerSelectedAction(t, input, action)
	}
	command, err := control.GovernedParticipantActionCommand(action, observerEvidence())
	if err != nil {
		t.Fatal(err)
	}
	observed, err := fixture.capture(t.Context(), "plain", "p0", "admit_participant_action", func(ctx context.Context) (binding.OperationReceiptV1, error) {
		return fixture.plane.Submit(ctx, identity, control.Request{Command: command, IdempotencyKey: "refusal"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if observed.ErrorType == "" || observed.BackendCalls != 0 || len(observed.Intents) != 0 || len(observed.Commits) != 0 || !sameObserverValue(observed.Before, observed.After) || len(observed.RecordsBefore) != len(observed.RecordsAfter) {
		t.Fatalf("invalid mixed action reached policy or publication: %s", mode)
	}
}

//nolint:gosec // G304: callers supply fixed repository fixture paths.
func readCrossingFixture(t *testing.T, root, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func requireProjectionFacts(t *testing.T, observed *crossingObservation) {
	t.Helper()
	phases := map[string]int{}
	for _, event := range observed.Events {
		phases[event.Phase]++
	}
	before, _ := observed.Before.Snapshot.ParticipantCrossingHistory.Value()
	after, _ := observed.After.Snapshot.ParticipantCrossingHistory.Value()
	stages := map[string]int{}
	for _, row := range after[observerParticipant][len(before[observerParticipant]):] {
		raw, _ := row.Occurrence.Value()
		var occurrence struct {
			Stage string `json:"stage"`
		}
		if checkErr := json.Unmarshal(raw, &occurrence); checkErr != nil {
			t.Fatal(checkErr)
		}
		stages[occurrence.Stage]++
	}
	if phases["crossing.delivery"] != stages["delivered"] || phases["crossing.observation"] != stages["observed"] {
		t.Fatal("projection trace differs from retained delivery and observation facts")
	}
}

//nolint:ireturn // The test uses the runtime contract-owned sealed action.
func observerSelectedAction(t *testing.T, input observerInput, action runtimecontract.ParticipantActionRequest) runtimecontract.ParticipantActionRequest {
	t.Helper()
	var reference observerDecision
	if err := json.Unmarshal(input.Decision, &reference); err != nil {
		t.Fatal(err)
	}
	validator, validatorErr := admission.New()
	if validatorErr != nil {
		t.Fatal(validatorErr)
	}
	selected, validatorErr := admission.AdmitFragment(validator, admission.ValidatedActionSelection, reference.Resolved, observerLimits())
	if validatorErr != nil {
		t.Fatal(validatorErr)
	}
	bound, validatorErr := runtimecontract.ParticipantActionInputFor(action)
	if validatorErr != nil {
		t.Fatal(validatorErr)
	}
	bound.ValidatedSelection = selected
	action, validatorErr = runtimecontract.BindParticipantAction(bound)
	if validatorErr != nil {
		t.Fatal(validatorErr)
	}
	return action
}
