package control

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

type controlStageFixture struct {
	ControlResolver

	validator          *admission.Validator
	projection         admission.Fragment
	results            map[string]map[string]any
	calls              []string
	withholdProjection string
	witness            liveControlWitness
}

//nolint:ireturn // Implements the installed control witness protocol.
func (f *controlStageFixture) ValidationContext(context.Context, admission.Fragment) (admission.ControlResolutionContext, error) {
	return f.witness, nil
}

//nolint:ireturn // Implements the installed control projection protocol.
func (f *controlStageFixture) Projection(_ context.Context, _ admission.Fragment, id string, _ []admission.Fragment) (admission.Fragment, error) {
	if id == f.withholdProjection {
		return nil, invalidCommand()
	}
	return f.projection, nil
}

func (f *controlStageFixture) ResolveStage(_ context.Context, invocation admission.Fragment) ([]admission.Fragment, error) {
	call, _ := invocation.Document().(map[string]any)
	ids := controlList(call["requested_slot_ids"])
	if len(ids) != 1 {
		return nil, invalidCommand()
	}
	id, _ := ids[0].(string)
	result := f.results[id]
	if result == nil {
		return nil, invalidCommand()
	}
	f.calls = append(f.calls, id)
	digest, err := commitmentOf(call)
	if err != nil {
		return nil, err
	}
	result["invocation_digest"], result[keyContextDigest] = digest, call[keyContextDigest]
	row, err := admission.AdmitFragment(f.validator, admission.ParticipantControlStageResult, result, snapshotLimits())
	return []admission.Fragment{row}, err
}

func TestRuntimeParticipantControlStagesRespectReferenceDependencies(t *testing.T) {
	owner, _ := emptyOwner(t)
	for _, row := range []struct {
		name, withhold string
		calls          []string
		want           string
	}{
		{"ready", "", []string{"fact", "assessment", "rule"}, "eligible"},
		{"unavailable middle stage", "assessment", []string{"fact"}, "failed"},
	} {
		t.Run(row.name, func(t *testing.T) {
			stage, resolver, cut := controlReferenceStages(t, owner)
			resolver.withholdProjection = row.withhold
			results, err := owner.evaluateControlStages(t.Context(), &stage)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(row.calls, resolver.calls) {
				t.Fatalf("provider calls %v, want %v", resolver.calls, row.calls)
			}
			built, err := buildControlV2(stage, cut, results, policyPermit)
			if err != nil || built.disposition != row.want {
				t.Fatalf("composition %q, want %q (%v)", built.disposition, row.want, err)
			}
			checkStageEvaluationCommit(t, owner, built, stage, resolver, cut)
			checkRuntimeControlStageCut(t, owner, stage, resolver, cut, built.disposition)
		})
	}
}

func TestRuntimeControlPredecessorContentChangesParentDecision(t *testing.T) {
	for _, test := range []struct {
		name, state, disposition string
		tokens                   []any
		calls                    int
		revision                 int64
	}{
		{"empty tokens", stateSucceeded, controlEligible, []any{}, 1, 3},
		{"worked example", stateFailed, policyDeny, []any{"worked-example"}, 0, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
			owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
			resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{retainMonitorResult: true})
			controlChild(resolver.results["fact"], keyPayload)["tokens"] = test.tokens
			resolver.beforeProjection = resolver.projectContentDecision
			close(resolver.release)
			receipt, err := owner.Submit(t.Context(), identity, request)
			if err != nil {
				t.Fatal(err)
			}
			checkGovernedCut(t, backend, receipt, "", test.state, test.calls, test.revision)
			evaluation := committedGovernedEvaluation(t, owner, test.disposition)
			results := controlIndexedRows(evaluation["results"], keySlotID)
			if !slices.Equal(resolver.calls, []string{"fact", "assessment", "rule", "monitor"}) ||
				!sameWire(controlChild(results["fact"], keyPayload)["tokens"], test.tokens) {
				t.Fatalf("provider calls %v or retained tokens differed from the request", resolver.calls)
			}
		})
	}
}

func (f *liveAdviceFixture) projectContentDecision(_ admission.Fragment, id string, predecessors []admission.Fragment) error {
	if id != "assessment" && id != "rule" {
		return nil
	}
	if len(predecessors) != 1 {
		return invalidCommand()
	}
	result, _ := predecessors[0].Document().(map[string]any)
	input := controlChild(result, keyPayload)
	output := controlChild(f.results[id], keyPayload)
	if id == "assessment" {
		if input[keyKind] != "ifc-fact" {
			return invalidCommand()
		}
		output["assessment"], output["score"] = "positive", json.Number("0")
		if len(controlList(input["tokens"])) != 0 {
			output["assessment"], output["score"] = "negative", json.Number("1")
		}
		return nil
	}
	if input[keyKind] != "advisory" {
		return invalidCommand()
	}
	output[keyDisposition] = policyPermit
	if input["assessment"] == "negative" {
		output[keyDisposition] = policyDeny
	}
	return nil
}

func checkRuntimeControlStageCut(t *testing.T, owner *runtimeOwner, stage controlStageCut, resolver *controlStageFixture, cut CrossingCut, expected string) {
	t.Helper()
	request, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlRequest, stage.document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	support := make([]admission.Fragment, 0, len(stage.support))
	for _, row := range stage.support {
		value, admitErr := admission.AdmitFragment(owner.validator, admission.ParticipantControlSupport, row, snapshotLimits())
		if admitErr != nil {
			t.Fatal(admitErr)
		}
		support = append(support, value)
	}
	resolver.witness.snapshot.ResolvedResults = stageWitnessIndex(marshalStageOutput(stage.outputs), keySlotID)
	sink := controlText(controlChild(stage.document, keyContext), "sink_ref")
	resolution := ControlResolution{Request: request, Support: support, IncumbentGateDisposition: policyPermit, IncumbentGateEvidence: resolver.projection}
	baseline, err := owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	result, err := owner.liveControlV2(t.Context(), stage.installed, baseline.Snapshot, cut, sink, resolution)
	if err != nil || result.disposition != expected {
		t.Fatalf("live control evaluation %q, want %q (%v)", result.disposition, expected, err)
	}
}

func marshalStageOutput(outputs map[string]controlStageOutput) []any {
	rows := make([]any, 0, len(outputs))
	for _, output := range outputs {
		rows = append(rows, output.result)
	}
	return rows
}

func checkStageEvaluationCommit(t *testing.T, owner *runtimeOwner, built controlV2Record, stage controlStageCut, resolver *controlStageFixture, cut CrossingCut) {
	t.Helper()
	if err := owner.validator.CheckModelFragment(controlEvaluationV2, "#", marshalControlWitness(built.document), snapshotLimits()); err != nil {
		t.Fatalf("built evaluation failed published model checks: %v", err)
	}
	commit := controlChild(built.document, "commit")
	if commit[keyStatus] != "committed" || controlChild(commit, "receipt")["ref"] != interruptedID {
		t.Fatal("evaluation does not bind the operation")
	}
	resolver.witness = controlStageWitness(t, built, cut)
	admitted, err := owner.admitLiveControlV2(t.Context(), stage, built)
	if err != nil || admitted.disposition != built.disposition || len(admitted.row) == 0 {
		t.Fatalf("stage evaluation failed admission with exact independent evidence: %v", err)
	}
	delete(resolver.witness.snapshot.ResolvedResults, "fact")
	if _, err := owner.admitLiveControlV2(t.Context(), stage, built); err == nil {
		t.Fatal("a stage result without its independent resolution was admitted")
	}
}

func controlStageWitness(t *testing.T, built controlV2Record, cut CrossingCut) liveControlWitness {
	t.Helper()
	doc, err := transportObject(json.RawMessage(marshalControlWitness(built.document)))
	if err != nil {
		t.Fatal(err)
	}
	request := controlChild(doc, keyRequest)
	applicability := controlChild(request, "applicability")
	witness := admission.ControlResolutionSnapshot{
		AdmittedRequest: marshalControlWitness(request), AdmittedCrossing: marshalControlWitness(controlChild(request, keyContext)["crossing"]),
		IncumbentGateDisposition: policyPermit, InstalledBindings: stageWitnessIndex(controlChild(request, "selection")["bindings"], keyInstanceID),
		ResolvedResults: stageWitnessIndex(doc["results"], keySlotID), ResolvedCoverage: stageWitnessIndex(applicability["coverage"], "obligation_id"),
		ResolvedSupport: map[[2]string][]byte{},
	}
	for _, entry := range controlList(doc[keySupport]) {
		item, _ := entry.(map[string]any)
		witness.ResolvedSupport[[2]string{controlText(item, "obligation_id"), controlText(item, keyInstanceID)}] = marshalControlWitness(item)
	}
	collectControlWitnessRefs(&witness.SafeReferences, doc)
	crossing, err := transportObject(cut.Decision)
	if err != nil {
		t.Fatal(err)
	}
	event := controlChild(crossing, "occurrence")
	return liveControlWitness{snapshot: witness, crossingHistoryContext: crossingHistoryContext{
		history: [][]byte{marshalControlWitness(crossing)}, subjects: [][]byte{marshalControlWitness(event[keySubject])},
		policies: [][]byte{marshalControlWitness(event["policy"])},
	}}
}

func stageWitnessIndex(value any, key string) map[string][]byte {
	out := map[string][]byte{}
	for id, item := range controlIndexedRows(value, key) {
		out[id] = marshalControlWitness(item)
	}
	return out
}
func controlReferenceStages(t *testing.T, owner *runtimeOwner) (controlStageCut, *controlStageFixture, CrossingCut) {
	t.Helper()
	return controlStageReference(t, owner, "dependency-chain")
}

func controlStageReference(t *testing.T, owner *runtimeOwner, name string) (controlStageCut, *controlStageFixture, CrossingCut) {
	t.Helper()
	var raw json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v2/valid/"+name+".json", &raw)
	reference, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	document := controlChild(reference, "request")
	selection := controlChild(document, "selection")
	current := controlChild(document, "context")
	heads := map[string]*string{crossingHistory + ":" + controlText(current, keyParticipantAddress): new("prior-crossing")}
	refs, err := controlHistoryHeadRefs(heads)
	if err != nil {
		t.Fatal(err)
	}
	current["expected_history_heads"] = []any{witnessReference("history", refs[0], controlWitnessDigest)}
	support := bindStageReferenceCut(t, document, reference)
	request, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlRequest, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	projection, err := admission.AdmitFragment(owner.validator, admission.ControlArtifactReference, map[string]any{
		keyKind: "projection", "ref": "input-projection", "revision": "rev1", keyDigest: controlWitnessDigest}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string]ControlStageBinding{}
	slots := controlIndexedRows(selection["slots"], "slot_id")
	for id := range slots {
		settings[id] = ControlStageBinding{UnavailableProjection: projection}
	}
	resolver := &controlStageFixture{validator: owner.validator, projection: projection, results: controlIndexedRows(reference["results"], "slot_id")}
	selectionProof, err := owner.validator.Validate(controlSelectionV2, marshalControlWitness(selection), snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	install := ControlInstallation{Selection: selectionProof, ResolverV2: resolver, Stages: settings,
		ProvidersV2: map[string]backend.ParticipantControlProviderV2{"influence": resolver, "other": resolver}}
	digest, err := commitmentOf(current)
	if err != nil {
		t.Fatal(err)
	}
	stage := controlStageCut{installed: install, request: request, document: document, contextDigest: digest, slots: slots,
		bindings: controlIndexedRows(selection["bindings"], "instance_id"), providerStates: controlIndexedRows(current["provider_states"], "instance_id"),
		required: controlStringSet(controlChild(document, "applicability")["required_slot_ids"]), support: support,
		outputs: map[string]controlStageOutput{}, resultIDs: map[string]bool{}}
	if !controlStageSupportBindsRequest(&stage) {
		t.Fatal("reference support did not bind stage requests")
	}
	var decision binding.ParticipantCrossingOccurrenceV1
	readMaterializationFixture(t, "../../contract/admission/testdata/control-resolution-crossing.json", &decision)
	intent := CrossingIntent{ParticipantAddress: controlText(current, keyParticipantAddress), EpisodeID: controlText(current, keyEpisodeID),
		Direction: controlText(current, keyDirection), AudienceScopeRef: controlText(current, "audience_ref"), ControllerRef: controlText(current, keyControllerRef)}
	return stage, resolver, CrossingCut{Intent: intent, Decision: &decision, Record: pendingStore(t, stateRunning).records[interruptedID], ExpectedHistoryHeads: heads}
}

func bindStageReferenceCut(t *testing.T, request, reference map[string]any) []any {
	t.Helper()
	digest, err := commitmentOf(request[keyContext])
	if err != nil {
		t.Fatal(err)
	}
	controlChild(request, "applicability")[keyContextDigest] = digest
	rows := controlList(reference[keySupport])
	for _, entry := range rows {
		row, _ := entry.(map[string]any)
		controlChild(row, "effective_support")[keyContextDigest] = digest
	}
	return rows
}
