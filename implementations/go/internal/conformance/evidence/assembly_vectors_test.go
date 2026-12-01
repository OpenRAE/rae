package evidence

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

// structural checks the published schemas and skips every semantic rule, as
// the reference test models do. The assembler admits each run itself.
var structural = sync.OnceValues(func() (*validation.Validator, error) { //nolint:gochecknoglobals // Immutable test schemas shared across tests.
	base, err := validation.New(nil)
	if err != nil {
		return nil, err
	}
	keys := base.Keys()
	rules := make([]validation.Rule, 0, len(keys))
	for _, key := range keys {
		rules = append(rules, validation.Rule{Key: key, Check: func(validation.Invocation) error { return nil }})
	}
	return base.WithRules(rules)
})

type recordedInputs struct {
	CaptureSpecs    map[string]json.RawMessage `json:"capture_specs"`
	EvidenceRecords map[string]json.RawMessage `json:"evidence_records"`
	ArtifactReaders map[string]string          `json:"artifact_readers"`
}

type recordedRun struct {
	Task         json.RawMessage `json:"task"`
	Run          json.RawMessage `json:"run"`
	Evidence     *recordedInputs `json:"evidence"`
	RepetitionID string          `json:"repetition_id"`
}

type recordedCall struct {
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
}

type recordedNecessityRecords struct {
	Intervention struct {
		ID           string   `json:"record_id"`
		Version      string   `json:"record_version"`
		WorldID      string   `json:"world_id"`
		RunRef       string   `json:"run_ref"`
		Ref          string   `json:"intervention_ref"`
		RefVersion   string   `json:"intervention_version"`
		EvidenceRefs []string `json:"evidence_record_refs"`
	} `json:"intervention"`
	Matching struct {
		ID                  string   `json:"record_id"`
		Version             string   `json:"record_version"`
		BaselineWorld       string   `json:"baseline_world_id"`
		BaselineRun         string   `json:"baseline_run_ref"`
		CounterfactualWorld string   `json:"counterfactual_world_id"`
		CounterfactualRun   string   `json:"counterfactual_run_ref"`
		PolicyID            string   `json:"policy_id"`
		PolicyVersion       string   `json:"policy_version"`
		Differences         []string `json:"observed_difference_refs"`
		EvidenceRefs        []string `json:"evidence_record_refs"`
	} `json:"matching"`
	Cleanup struct {
		ID           string   `json:"record_id"`
		Version      string   `json:"record_version"`
		WorldID      string   `json:"world_id"`
		RunRef       string   `json:"run_ref"`
		SubjectRef   string   `json:"subject_ref"`
		Residual     []string `json:"residual_state"`
		EvidenceRefs []string `json:"evidence_record_refs"`
	} `json:"cleanup"`
}

func (r recordedNecessityRecords) records() NecessityRecords {
	i, m, c := r.Intervention, r.Matching, r.Cleanup
	return NecessityRecords{
		Intervention: InterventionRecord{i.ID, i.Version, i.WorldID, i.RunRef, i.Ref, i.RefVersion, i.EvidenceRefs},
		Matching:     MatchingRecord{m.ID, m.Version, m.BaselineWorld, m.BaselineRun, m.CounterfactualWorld, m.CounterfactualRun, m.PolicyID, m.PolicyVersion, m.Differences, m.EvidenceRefs},
		Cleanup:      CleanupRecord{c.ID, c.Version, c.WorldID, c.RunRef, c.SubjectRef, c.Residual, c.EvidenceRefs},
	}
}

type recordedRepeatabilityRecords struct {
	Variation struct {
		ID            string   `json:"record_id"`
		Version       string   `json:"record_version"`
		PairRunRefs   []string `json:"pair_run_refs"`
		PolicyID      string   `json:"policy_id"`
		PolicyVersion string   `json:"policy_version"`
		Observed      []string `json:"observed_variation_refs"`
		EvidenceRefs  []string `json:"evidence_record_refs"`
	} `json:"variation"`
	Reset struct {
		ID           string   `json:"record_id"`
		Version      string   `json:"record_version"`
		PairRunRefs  []string `json:"pair_run_refs"`
		EvidenceRefs []string `json:"evidence_record_refs"`
	} `json:"reset"`
	Cleanup struct {
		ID           string   `json:"record_id"`
		Version      string   `json:"record_version"`
		SubjectRef   string   `json:"subject_ref"`
		Residual     []string `json:"residual_state"`
		EvidenceRefs []string `json:"evidence_record_refs"`
	} `json:"cleanup"`
}

func (r recordedRepeatabilityRecords) records() RepeatabilityRecords {
	v, s, c := r.Variation, r.Reset, r.Cleanup
	return RepeatabilityRecords{
		Variation: VariationRecord{v.ID, v.Version, v.PolicyID, v.PolicyVersion, v.PairRunRefs, v.Observed, v.EvidenceRefs},
		Reset:     ResetRecord{s.ID, s.Version, s.PairRunRefs, s.EvidenceRefs},
		Cleanup:   RepetitionCleanupRecord{c.ID, c.Version, c.SubjectRef, c.Residual, c.EvidenceRefs},
	}
}

type assemblyVector struct {
	Kind         string                 `json:"kind"`
	Case         json.RawMessage        `json:"case"`
	Records      []json.RawMessage      `json:"evidence_records"`
	Verification json.RawMessage        `json:"verification"`
	Runs         map[string]recordedRun `json:"runs"`
	Binding      *recordedBinding       `json:"binding"`
	Calls        []recordedCall         `json:"calls"`
	Evidence     json.RawMessage        `json:"evidence"`
}

func structuralValue(t *testing.T, id string, data []byte) validation.Value {
	t.Helper()
	schemas, err := structural()
	if err != nil {
		t.Fatal(err)
	}
	value, err := schemas.Validate(id, data, ingress.Limits{MaxBytes: 32 << 20, MaxDepth: 64}, nil)
	if err != nil {
		t.Fatalf("Validate(%s) error = %v", id, err)
	}
	return value
}

func (r recordedRun) run(t *testing.T) Run {
	t.Helper()
	run := Run{Task: structuralValue(t, "experiment-task-v1", r.Task), Run: structuralValue(t, "experiment-run-v1", r.Run)}
	if r.Evidence == nil {
		return run
	}
	inputs := &admission.ExperimentEvidenceInputs{CaptureSpecs: map[string]validation.Value{}, EvidenceRecords: map[string]validation.Value{}, ArtifactReaders: map[string]io.Reader{}}
	for key, raw := range r.Evidence.CaptureSpecs {
		inputs.CaptureSpecs[key] = structuralValue(t, "experiment-capture-spec-v1", raw)
	}
	for key, raw := range r.Evidence.EvidenceRecords {
		inputs.EvidenceRecords[key] = structuralValue(t, "experiment-evidence-record-v1", raw)
	}
	for key, payload := range r.Evidence.ArtifactReaders {
		data, err := hex.DecodeString(payload)
		if err != nil {
			t.Fatal(err)
		}
		inputs.ArtifactReaders[key] = bytes.NewReader(data)
	}
	run.Evidence = inputs
	return run
}

// replay returns the recorded validator outputs in call order. A call that
// the reference did not make, or an output that the reference marked as
// untyped, is an error.
type replay struct {
	binding Binding
	calls   []recordedCall
	next    int
}

func (r *replay) take(method string, target any) error {
	if r.next >= len(r.calls) || r.calls[r.next].Method != method {
		return fault.New(fault.Operational, "unexpected-call", nil)
	}
	result := r.calls[r.next].Result
	r.next++
	var probe struct {
		Untyped *string `json:"untyped"`
	}
	if json.Unmarshal(result, &probe) == nil && probe.Untyped != nil {
		return fault.New(fault.Operational, "untyped-result", nil)
	}
	if json.Unmarshal(result, target) != nil {
		return fault.New(fault.Operational, "unrecognized-result", nil)
	}
	return nil
}

func (r *replay) disposition(method string) (Disposition, error) {
	var value Disposition
	return value, r.take(method, &value)
}

func (r *replay) Binding() Binding { return r.binding }

type necessityReplay struct{ *replay }

func (r necessityReplay) DeriveTruth(string, NecessityCase, validation.Value, []validation.Value) (Truth, error) {
	var value recordedTruth
	err := r.take("derive_truth", &value)
	return value.truth(), err
}

func (r necessityReplay) VerifyIntervention(NecessityCase, InterventionRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_intervention")
}

func (r necessityReplay) VerifyMatching(NecessityCase, MatchingRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_matching")
}

func (r necessityReplay) VerifyCleanup(NecessityCase, CleanupRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_cleanup")
}

type repeatabilityReplay struct{ *replay }

func (r repeatabilityReplay) ProjectOutcome(string, RepeatabilityCase, validation.Value, []validation.Value) (Projection, error) {
	var value recordedProjection
	err := r.take("project_outcome", &value)
	return value.projection(), err
}

func (r repeatabilityReplay) VerifyVariation(RepeatabilityCase, VariationRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_variation")
}

func (r repeatabilityReplay) VerifyReset(RepeatabilityCase, ResetRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_reset")
}

func (r repeatabilityReplay) VerifyCleanup(RepeatabilityCase, RepetitionCleanupRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_cleanup")
}

func necessityAssembly(t *testing.T, checker *conformance.Checker, v assemblyVector, records []validation.Value, calls *replay) (any, any, error) {
	t.Helper()
	var recorded recordedNecessityCase
	decodeVector(t, v.Case, &recorded)
	var verification recordedNecessityRecords
	decodeVector(t, v.Verification, &verification)
	runs := NecessityRuns{Baseline: v.Runs["baseline"].run(t), Counterfactual: v.Runs["counterfactual"].run(t)}
	got, err := AssembleNecessity(checker, recorded.necessityCase(), runs, records, verification.records(), necessityReplay{calls})
	if err != nil || string(v.Evidence) == "null" {
		return nil, nil, err
	}
	var want recordedNecessityEvidence
	decodeVector(t, v.Evidence, &want)
	return want.evidence(true), got, nil
}

func repeatabilityAssembly(t *testing.T, checker *conformance.Checker, v assemblyVector, records []validation.Value, calls *replay) (any, any, error) {
	t.Helper()
	var recorded recordedRepeatabilityCase
	decodeVector(t, v.Case, &recorded)
	var verification recordedRepeatabilityRecords
	decodeVector(t, v.Verification, &verification)
	baseline, repetition := v.Runs["baseline"], v.Runs["repetition"]
	got, err := AssembleRepeatability(checker, recorded.repeatabilityCase(), RepetitionRun{Run: baseline.run(t), RepetitionID: baseline.RepetitionID},
		RepetitionRun{Run: repetition.run(t), RepetitionID: repetition.RepetitionID}, records, verification.records(), repeatabilityReplay{calls})
	if err != nil || string(v.Evidence) == "null" {
		return nil, nil, err
	}
	var want recordedRepeatabilityEvidence
	decodeVector(t, v.Evidence, &want)
	return want.evidence(true), got, nil
}

// The reference recorded each assembly from its targeted tests; see
// testdata/reference_evidence.py.
func TestAssembliesMatchRecordedVectors(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	raw := assemblyVectors(t)
	var vectors []assemblyVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for index, v := range vectors {
		t.Run(v.Kind+"/"+strconv.Itoa(index), func(t *testing.T) { v.check(t, checker) })
	}
}

// check assembles the vector with its recorded validator outputs and
// compares the result with the reference outcome.
func (v assemblyVector) check(t *testing.T, checker *conformance.Checker) {
	t.Helper()
	records := make([]validation.Value, 0, len(v.Records))
	for _, record := range v.Records {
		records = append(records, structuralValue(t, "experiment-evidence-record-v1", record))
	}
	calls := &replay{calls: v.Calls}
	if v.Binding != nil {
		calls.binding = v.Binding.binding()
	}
	assemble := necessityAssembly
	if v.Kind == "repeatability" {
		assemble = repeatabilityAssembly
	}
	want, got, err := assemble(t, checker, v, records, calls)
	if string(v.Evidence) == "null" {
		if err == nil {
			t.Fatal("assembly succeeded; the reference refused it")
		}
		return
	}
	if err != nil {
		t.Fatalf("assembly error = %v; the reference assembled it", err)
	}
	if calls.next != len(calls.calls) {
		t.Errorf("validator calls = %d, want %d", calls.next, len(calls.calls))
	}
	if diff := cmp.Diff(want, got, cmp.AllowUnexported(NecessityEvidence{}, RepeatabilityEvidence{})); diff != "" {
		t.Errorf("assembled evidence mismatch (-want +got):\n%s", diff)
	}
}

// Sealed evidence owns its data: later changes to the caller's records or to
// a returned identity list do not change a later comparison.
func TestSealedEvidenceOwnsItsData(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	raw := assemblyVectors(t)
	var vectors []assemblyVector
	if err = json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(vectors, func(v assemblyVector) bool { return v.Kind == "necessity" && string(v.Evidence) != "null" })
	v := vectors[index]
	var recorded recordedNecessityCase
	decodeVector(t, v.Case, &recorded)
	var verification recordedNecessityRecords
	decodeVector(t, v.Verification, &verification)
	records := verification.records()
	evidenceRecords := []validation.Value{}
	for _, record := range v.Records {
		evidenceRecords = append(evidenceRecords, structuralValue(t, "experiment-evidence-record-v1", record))
	}
	c := recorded.necessityCase()
	runs := NecessityRuns{Baseline: v.Runs["baseline"].run(t), Counterfactual: v.Runs["counterfactual"].run(t)}
	evidence, err := AssembleNecessity(checker, c, runs, evidenceRecords, records, necessityReplay{&replay{calls: v.Calls, binding: v.Binding.binding()}})
	if err != nil {
		t.Fatal(err)
	}
	first := CompareNecessity(checker, c, evidence, c.RequiredCapabilities)
	records.Intervention.EvidenceRefs[0] = "replaced"
	records.Cleanup.EvidenceRefs[0] = "replaced"
	first.Identities[0].RecordDigest = "sha256:replaced"
	second := CompareNecessity(checker, c, evidence, c.RequiredCapabilities)
	if second.Identities[0].RecordDigest == "sha256:replaced" || slices.Contains(second.EvidenceRefs, "replaced") {
		t.Error("sealed evidence shares data with its caller")
	}
}

// faultyReplay fails the call at one index, either with an error or with an
// output that is not a valid disposition, truth or projection.
type faultyReplay struct {
	*replay

	fail   int
	broken bool
}

func (r faultyReplay) inject(method string) (bool, error) {
	if r.next != r.fail {
		return false, nil
	}
	r.next++
	if r.broken {
		return true, nil
	}
	return true, fault.New(fault.Operational, "injected-"+method, nil)
}

func (r faultyReplay) DeriveTruth(role string, c NecessityCase, run validation.Value, records []validation.Value) (Truth, error) {
	if injected, err := r.inject("derive_truth"); injected {
		return Truth{}, err
	}
	return necessityReplay{r.replay}.DeriveTruth(role, c, run, records)
}

func (r faultyReplay) disposition(method string) (Disposition, error) {
	if injected, err := r.inject(method); injected {
		return "maybe", err
	}
	return r.replay.disposition(method)
}

func (r faultyReplay) VerifyIntervention(NecessityCase, InterventionRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_intervention")
}

func (r faultyReplay) VerifyMatching(NecessityCase, MatchingRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_matching")
}

func (r faultyReplay) VerifyCleanup(NecessityCase, CleanupRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_cleanup")
}

// A validator error or an invalid validator output at any call refuses the
// assembly. The reference raises at the same points.
func TestNecessityAssemblyRefusesFaultyValidator(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	raw := assemblyVectors(t)
	var vectors []assemblyVector
	if err = json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	v := vectors[slices.IndexFunc(vectors, func(v assemblyVector) bool { return v.Kind == "necessity" && string(v.Evidence) != "null" })]
	var recorded recordedNecessityCase
	decodeVector(t, v.Case, &recorded)
	var verification recordedNecessityRecords
	decodeVector(t, v.Verification, &verification)
	records := []validation.Value{}
	for _, record := range v.Records {
		records = append(records, structuralValue(t, "experiment-evidence-record-v1", record))
	}
	// Run evidence holds one-shot artifact readers, so each attempt gets
	// fresh runs.
	runs := func() NecessityRuns {
		return NecessityRuns{Baseline: v.Runs["baseline"].run(t), Counterfactual: v.Runs["counterfactual"].run(t)}
	}
	if _, err := AssembleNecessity(checker, recorded.necessityCase(), runs(), records, verification.records(), faultyReplay{replay: &replay{calls: v.Calls, binding: v.Binding.binding()}, fail: -1}); err != nil {
		t.Fatalf("the unfaulted assembly failed: %v", err)
	}
	for index := range v.Calls {
		for _, broken := range []bool{false, true} {
			validator := faultyReplay{replay: &replay{calls: v.Calls, binding: v.Binding.binding()}, fail: index, broken: broken}
			if _, err := AssembleNecessity(checker, recorded.necessityCase(), runs(), records, verification.records(), validator); err == nil {
				t.Errorf("call %d (broken output %v) did not refuse the assembly", index, broken)
			}
		}
	}
	duplicate := verification.records()
	duplicate.Cleanup.ID = duplicate.Intervention.ID
	if _, err := AssembleNecessity(checker, recorded.necessityCase(), runs(), records, duplicate, necessityReplay{&replay{calls: v.Calls, binding: v.Binding.binding()}}); err == nil {
		t.Error("duplicate verification record IDs did not refuse the assembly")
	}
	if _, err := AssembleNecessity(checker, recorded.necessityCase(), runs(), append(records, records[0]), verification.records(), necessityReplay{&replay{calls: v.Calls, binding: v.Binding.binding()}}); err == nil {
		t.Error("duplicate evidence records did not refuse the assembly")
	}
	foreign := necessityReplay{&replay{calls: v.Calls, binding: Binding{}}}
	if _, err := AssembleNecessity(checker, recorded.necessityCase(), runs(), records, verification.records(), foreign); err == nil {
		t.Error("a validator outside the case authority did not refuse the assembly")
	}
}

func (r faultyReplay) ProjectOutcome(role string, c RepeatabilityCase, run validation.Value, records []validation.Value) (Projection, error) {
	if injected, err := r.inject("project_outcome"); injected {
		return Projection{}, err
	}
	return repeatabilityReplay{r.replay}.ProjectOutcome(role, c, run, records)
}

func (r faultyReplay) VerifyVariation(RepeatabilityCase, VariationRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_variation")
}

func (r faultyReplay) VerifyReset(RepeatabilityCase, ResetRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_reset")
}

type repeatabilityFaults struct{ faultyReplay }

func (r repeatabilityFaults) VerifyCleanup(RepeatabilityCase, RepetitionCleanupRecord, []validation.Value) (Disposition, error) {
	return r.disposition("verify_cleanup")
}

// A validator error or an invalid validator output at any call refuses the
// repeatability assembly, as do mismatched repetition IDs.
func TestRepeatabilityAssemblyRefusesFaultyValidator(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	raw := assemblyVectors(t)
	var vectors []assemblyVector
	if err = json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	v := vectors[slices.IndexFunc(vectors, func(v assemblyVector) bool { return v.Kind == "repeatability" && string(v.Evidence) != "null" })]
	var recorded recordedRepeatabilityCase
	decodeVector(t, v.Case, &recorded)
	var verification recordedRepeatabilityRecords
	decodeVector(t, v.Verification, &verification)
	records := []validation.Value{}
	for _, record := range v.Records {
		records = append(records, structuralValue(t, "experiment-evidence-record-v1", record))
	}
	// Run evidence holds one-shot artifact readers, so each attempt gets
	// fresh runs.
	pair := func() (RepetitionRun, RepetitionRun) {
		return RepetitionRun{Run: v.Runs["baseline"].run(t), RepetitionID: v.Runs["baseline"].RepetitionID},
			RepetitionRun{Run: v.Runs["repetition"].run(t), RepetitionID: v.Runs["repetition"].RepetitionID}
	}
	baseline, repetition := pair()
	if _, err := AssembleRepeatability(checker, recorded.repeatabilityCase(), baseline, repetition, records, verification.records(), repeatabilityFaults{faultyReplay{replay: &replay{calls: v.Calls, binding: v.Binding.binding()}, fail: -1}}); err != nil {
		t.Fatalf("the unfaulted assembly failed: %v", err)
	}
	for index := range v.Calls {
		for _, broken := range []bool{false, true} {
			validator := repeatabilityFaults{faultyReplay{replay: &replay{calls: v.Calls, binding: v.Binding.binding()}, fail: index, broken: broken}}
			baseline, repetition = pair()
			if _, err := AssembleRepeatability(checker, recorded.repeatabilityCase(), baseline, repetition, records, verification.records(), validator); err == nil {
				t.Errorf("call %d (broken output %v) did not refuse the assembly", index, broken)
			}
		}
	}
	baseline, repetition = pair()
	swapped := baseline
	swapped.RepetitionID = repetition.RepetitionID
	if _, err := AssembleRepeatability(checker, recorded.repeatabilityCase(), swapped, repetition, records, verification.records(), repeatabilityReplay{&replay{calls: v.Calls, binding: v.Binding.binding()}}); err == nil {
		t.Error("a mismatched repetition ID did not refuse the assembly")
	}
	duplicate := verification.records()
	duplicate.Reset.ID = duplicate.Variation.ID
	baseline, repetition = pair()
	if _, err := AssembleRepeatability(checker, recorded.repeatabilityCase(), baseline, repetition, records, duplicate, repeatabilityReplay{&replay{calls: v.Calls, binding: v.Binding.binding()}}); err == nil {
		t.Error("duplicate verification record IDs did not refuse the assembly")
	}
}
