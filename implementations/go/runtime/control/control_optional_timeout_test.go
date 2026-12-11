package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestRuntimeOptionalControlTimeoutPreservesCommittedParent(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
	owner.supervision.Admission = time.Second
	resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{})
	release := sync.OnceFunc(func() { close(resolver.release) })
	defer release()

	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, component, receipt, "", stateSucceeded, 1, 3)
	select {
	case <-resolver.entered:
	default:
		t.Fatal("optional monitor never entered its callback")
	}
	if owner.adapter.PendingCalls() != 1 {
		t.Fatal("parent did not settle with its optional provider still running")
	}
	store := owner.store
	before, err := store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	history, _ := before.Snapshot.ParticipantControlEvaluationHistory.Value()
	rows := history[governedTestParticipant]
	if len(rows) != 1 {
		t.Fatalf("committed %d evaluation rows, want 1", len(rows))
	}
	row, err := transportObject(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	loss := controlIndexedRows(row["lost_advice"], keySlotID)["monitor"]
	results := controlIndexedRows(row["results"], keySlotID)
	if controlChild(row, "composition")[keyDisposition] != controlEligible || loss[keyReason] != stateFailed ||
		results["monitor"][keyPayload] != nil || results["rule"][keyStatus] != controlResolved {
		t.Fatal("timeout did not retain the mandatory decision and unavailable optional result")
	}
	records, err := store.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	audit, err := store.ReadAudit(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	release()
	drained, err := owner.adapter.Drain(t.Context(), time.Second)
	if err != nil || !drained {
		t.Fatalf("late provider did not finish: %v", err)
	}
	after, err := store.LoadSnapshotState(t.Context())
	if err != nil || !sameWire(after, before) || component.calls != 1 {
		t.Fatalf("late optional result changed the committed action or snapshot: %v", err)
	}
	checkRefusedGovernedLedger(t, store, records, audit)
}

type liveAdviceOptions struct {
	monitorCollides, monitorDeclaredFirst bool
	retainMonitorResult                   bool
	stateProposals                        map[string]string
	mutateMonitorInvocation               bool
	configureStages                       func(*controlStageCut, *controlStageFixture)
}

type liveAdviceFixture struct {
	*controlStageFixture

	request                   map[string]any
	support                   []any
	stages                    map[string]ControlStageBinding
	entered                   chan struct{}
	release                   chan struct{}
	mu                        sync.Mutex
	resolvedRows              map[string][]byte
	witness                   liveControlWitness
	collision                 bool
	retainResult              bool
	mutateCall                bool
	editedResult              atomic.Bool
	withholdProposalAuthority bool
	checkSupport              func(context.Context) (bool, error)
	monitorBeforeReturn       func(context.Context) error
	monitorResult             func([]admission.Fragment) ([]admission.Fragment, error)
	beforeProjection          func(admission.Fragment, string, []admission.Fragment) error
	beforeRequestAdmission    func(map[string]any)
}

func installLiveAdviceFixture(t *testing.T, owner *runtimeOwner, options liveAdviceOptions) *liveAdviceFixture {
	t.Helper()
	stage, fixture, _ := controlStageReference(t, owner, "optional-failure")
	context := controlChild(stage.document, keyContext)
	coordinates := map[string]any{keyParticipantAddress: governedTestParticipant, keyEpisodeID: "episode:governed",
		keyDirection: ingressDirection, "sink_ref": "action-argument", "phase_ref": context["phase_ref"]}
	maps.Copy(context, coordinates)
	context["audience_ref"], context[keyControllerRef] = "audience:red", "controller:red"
	coordinates[keySubjectKind] = "participant-action-admission"
	selection := controlChild(stage.document, "selection")
	if options.monitorDeclaredFirst {
		slots := controlList(selection["slots"])
		last := len(slots) - 1
		selection["slots"] = append([]any{slots[last]}, slots[:last]...)
	}
	for _, row := range stage.bindings {
		row["applicability"] = []any{coordinates}
	}
	for slot, ref := range options.stateProposals {
		fixture.results[slot]["next_provider_state"] = witnessReference("provider-state", ref, controlWitnessDigest)
		setting := stage.installed.Stages[slot]
		setting.CommitOn = new(evaluationDomain)
		stage.installed.Stages[slot] = setting
	}
	if options.configureStages != nil {
		options.configureStages(&stage, fixture)
	}
	selected, err := owner.validator.Validate(controlSelectionV2, marshalControlWitness(selection), snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := commitmentOf(selection)
	if err != nil {
		t.Fatal(err)
	}
	controlChild(stage.document, "applicability")["selection_digest"] = digest
	monitor := fixture.results["monitor"]
	monitor[keyStatus], monitor[keyPayload] = controlResolved, fixture.results["assessment"][keyPayload]
	resolver := &liveAdviceFixture{controlStageFixture: fixture, request: stage.document, support: stage.support, stages: stage.installed.Stages,
		resolvedRows: make(map[string][]byte), collision: options.monitorCollides, retainResult: options.retainMonitorResult,
		mutateCall: options.mutateMonitorInvocation}
	if options.monitorCollides {
		monitor[keyResultID] = fixture.results["fact"][keyResultID]
		monitor["next_provider_state"] = witnessReference("provider-state", "state-tentative", controlWitnessDigest)
		setting := stage.installed.Stages["monitor"]
		setting.CommitOn = new(evaluationDomain)
		stage.installed.Stages["monitor"] = setting
	} else {
		resolver.entered, resolver.release = make(chan struct{}), make(chan struct{})
	}
	stage.installed.Selection, stage.installed.ResolverV2 = selected, resolver
	stage.installed.ProvidersV2 = map[string]backend.ParticipantControlProviderV2{"influence": resolver, "other": resolver}
	stage.installed.ContractDigests = map[string]string{controlSelectionV2: controlSelectionV2Digest, controlEvaluationV2: controlEvaluationV2Digest}
	installed, err := NewParticipantControlBinding(stage.installed)
	if err != nil {
		t.Fatal(err)
	}
	owner.participantControl, _ = installed.(*participantControlInstallation)
	return resolver
}

func (f *liveAdviceFixture) Resolve(_ context.Context, runtimeRequest map[string]any) (*ControlResolution, error) {
	cut, _ := runtimeRequest["crossing"].(CrossingCut)
	crossing, err := transportObject(cut.Decision)
	if err != nil {
		return nil, err
	}
	occurrence := controlChild(crossing, "occurrence")
	context := controlChild(f.request, keyContext)
	subject := maps.Clone(controlChild(occurrence, keySubject))
	context[keySubject], context["policy"] = subject, occurrence["policy"]
	controlChild(context, "state_cut")["cut_ref"] = controlChild(occurrence, "policy")["decision_cut_ref"]
	context["authority"] = witnessReference("authority", cut.Intent.AuthorityBasisRefs[0], controlWitnessDigest)
	hash, err := commitmentOf(crossing)
	if err != nil {
		return nil, err
	}
	context["crossing"] = witnessReference("crossing", crossing["event_id"], hash)
	if _, ok := subject["subject_revision"]; !ok {
		subject["subject_revision"] = nil
	}
	heads, _ := runtimeRequest["expected_history_head_refs"].([]string)
	headRefs := make([]any, 0, len(heads))
	for _, head := range heads {
		headRefs = append(headRefs, witnessReference("history", head, controlWitnessDigest))
	}
	context["expected_history_heads"] = headRefs
	if f.beforeRequestAdmission != nil {
		f.beforeRequestAdmission(f.request)
	}
	hash, err = commitmentOf(context)
	if err != nil {
		return nil, err
	}
	applicability := controlChild(f.request, "applicability")
	applicability[keyContextDigest] = hash
	request, err := admission.AdmitFragment(f.validator, admission.ParticipantControlRequest, f.request, snapshotLimits())
	if err != nil {
		return nil, err
	}
	resolution := &ControlResolution{Request: request, IncumbentGateDisposition: policyPermit, IncumbentGateEvidence: f.projection}
	witness := admission.ControlResolutionSnapshot{
		AdmittedRequest: marshalControlWitness(f.request), AdmittedCrossing: marshalControlWitness(context["crossing"]),
		IncumbentGateDisposition: policyPermit, InstalledBindings: stageWitnessIndex(controlChild(f.request, "selection")["bindings"], keyInstanceID),
		ResolvedCoverage: stageWitnessIndex(applicability["coverage"], "obligation_id"), ResolvedSupport: make(map[[2]string][]byte),
		AuthorizedStateProposals: make(map[string][]byte),
	}
	for _, entry := range f.support {
		row, _ := entry.(map[string]any)
		controlChild(row, "effective_support")[keyContextDigest] = hash
		value, err := admission.AdmitFragment(f.validator, admission.ParticipantControlSupport, row, snapshotLimits())
		if err != nil {
			return nil, err
		}
		resolution.Support = append(resolution.Support, value)
		witness.ResolvedSupport[[2]string{controlText(row, "obligation_id"), controlText(row, keyInstanceID)}] = marshalControlWitness(row)
	}
	for _, object := range []any{f.request, f.support, f.projection.Document()} {
		collectControlWitnessRefs(&witness.SafeReferences, object)
	}
	for _, ref := range slices.Concat(cut.Intent.RequiredEvidenceRefs, cut.Intent.EvidenceRefs) {
		witness.SafeReferences = append(witness.SafeReferences, marshalControlWitness(witnessReference("evidence", ref, controlWitnessDigest)))
	}
	for _, ref := range cut.Intent.AuthorityBasisRefs {
		witness.SafeReferences = append(witness.SafeReferences, marshalControlWitness(witnessReference("authority", ref, controlWitnessDigest)))
	}
	history, _ := cut.NextSnapshot.ParticipantCrossingHistory.Value()
	var records [][]byte
	for _, row := range history[cut.Intent.ParticipantAddress] {
		records = append(records, marshalControlWitness(row))
	}
	f.witness = liveControlWitness{snapshot: witness, crossingHistoryContext: crossingHistoryContext{
		history: records, subjects: [][]byte{marshalControlWitness(subject)},
		policies: [][]byte{marshalControlWitness(occurrence["policy"])},
	}}
	return resolution, nil
}

//nolint:ireturn // Implements the installed control projection protocol.
func (f *liveAdviceFixture) Projection(ctx context.Context, request admission.Fragment, id string, predecessors []admission.Fragment) (admission.Fragment, error) {
	if f.beforeProjection != nil {
		if err := f.beforeProjection(request, id, predecessors); err != nil {
			return nil, err
		}
	}
	return f.controlStageFixture.Projection(ctx, request, id, predecessors)
}

func (f *liveAdviceFixture) ResolveStage(ctx context.Context, invocation admission.Fragment) ([]admission.Fragment, error) {
	call, _ := invocation.Document().(map[string]any)
	slot, _ := controlList(call["requested_slot_ids"])[0].(string)
	fixture := f.results[slot]
	fixture[keyBindingDigest] = call[keyBindingDigest]
	result, err := f.controlStageFixture.ResolveStage(ctx, invocation)
	if err != nil {
		return nil, err
	}
	trusted, _ := result[0].Document().(map[string]any)
	if slot == "monitor" {
		trusted, err = f.monitorWitness(call, trusted)
		if err != nil {
			return nil, err
		}
	}
	f.mu.Lock()
	f.resolvedRows[slot] = marshalControlWitness(trusted)
	collectControlWitnessRefs(&f.witness.snapshot.SafeReferences, trusted)
	commitOn := f.stages[slot].CommitOn
	if trusted["next_provider_state"] != nil && commitOn != nil &&
		(*commitOn == evaluationDomain || controlChild(trusted, keyPayload)[keyDisposition] == policyPermit) {
		proposal := stateProposalWitness(call, trusted, *commitOn)
		f.witness.snapshot.AuthorizedStateProposals[controlText(call, keyInvocationID)] = marshalControlWitness(proposal)
		collectControlWitnessRefs(&f.witness.snapshot.SafeReferences, proposal)
	}
	f.mu.Unlock()
	if slot == "monitor" {
		return f.finishMonitorStage(ctx, call, result)
	}
	return result, nil
}

func (f *liveAdviceFixture) finishMonitorStage(ctx context.Context, call map[string]any, result []admission.Fragment) ([]admission.Fragment, error) {
	if f.release != nil {
		close(f.entered)
		<-f.release
	}
	if f.monitorBeforeReturn != nil {
		if err := f.monitorBeforeReturn(ctx); err != nil {
			return nil, err
		}
	}
	if f.mutateCall {
		return f.resultForEditedInvocation(call, result[0])
	}
	if f.monitorResult != nil {
		return f.monitorResult(result)
	}
	return result, nil
}

func (f *liveAdviceFixture) resultForEditedInvocation(call map[string]any, original admission.Fragment) ([]admission.Fragment, error) {
	controlChild(controlChild(call, "state_input"), "state")["ref"] = "private-mutated-state"
	digest, err := commitmentOf(call)
	if err != nil {
		return nil, err
	}
	result, _ := original.Document().(map[string]any)
	result["invocation_digest"] = digest
	edited, err := admission.AdmitFragment(f.validator, admission.ParticipantControlStageResult, result, snapshotLimits())
	if err != nil {
		return nil, err
	}
	f.editedResult.Store(true)
	return []admission.Fragment{edited}, nil
}

func stateProposalWitness(call, result map[string]any, commitOn string) map[string]any {
	state := controlChild(call, "state_input")
	return map[string]any{keyInvocationID: call[keyInvocationID], "scope": state["scope"], "before": state["state"],
		"after": result["next_provider_state"], "commit_on": commitOn, "predecessor_invocation_id": state["predecessor_invocation_id"]}
}

func (f *liveAdviceFixture) monitorWitness(call, returned map[string]any) (map[string]any, error) {
	if f.retainResult {
		return returned, nil
	}
	if !f.collision {
		binding := controlIndexedRows(controlChild(f.request, "selection")["bindings"], keyInstanceID)[controlText(call, keyInstanceID)]
		return controlAbsentStage(call, "monitor", binding, stateFailed)
	}
	hash, err := commitmentOf(call)
	if err != nil {
		return nil, err
	}
	returned[keyResultID], returned[keyStatus] = "lost:"+hash+":0", stateFailed
	returned[keyPayload], returned["next_provider_state"] = nil, nil
	return returned, nil
}

//nolint:ireturn // Implements the installed control witness protocol.
func (f *liveAdviceFixture) ValidationContext(ctx context.Context, _ admission.Fragment) (admission.ControlResolutionContext, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	witness := f.witness
	witness.snapshot.ResolvedResults = maps.Clone(f.resolvedRows)
	if f.withholdProposalAuthority {
		witness.snapshot.AuthorizedStateProposals = nil
	}
	if check := f.checkSupport; check != nil {
		return liveSupportProbe{ControlResolutionContext: witness, check: func() (bool, error) { return check(ctx) }}, nil
	}
	return witness, nil
}

type liveSupportProbe struct {
	admission.ControlResolutionContext

	check func() (bool, error)
}

func (p liveSupportProbe) ControlSatisfiedSupport(_ json.RawMessage) (bool, error) {
	return p.check()
}
