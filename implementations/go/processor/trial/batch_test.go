package trial

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func batchInputs(t *testing.T, reference referenceCompilation) (RealizationInputs, []string) {
	t.Helper()
	request := compilerRequest(t, reference.Request)
	var plan binding.AdmittedTrialPlanV1
	if err := decode(reference.Plan, &plan); err != nil {
		t.Fatal(err)
	}
	return RealizationInputs{Plan: plan, Family: request.Family, Experiment: request.Experiment, Task: request.Task, CaptureSpecs: request.CaptureSpecs, ApparatusManifests: request.ApparatusManifests, ParticipantManifests: request.ParticipantManifests, RealizationEnvelope: request.RealizationEnvelope, BackendKey: ApparatusManifestKey{ComponentKind: componentBackend, ComponentName: "backend-a", ComponentVersion: "1", ManifestVersion: "backend-manifest/v2"}}, slices.Sorted(maps.Keys(reference.Batch))
}

func realizationDigest(t *testing.T, realized Realization) string {
	t.Helper()
	refs := make([]any, len(realized.ProcessorPlanRefs))
	for index, ref := range realized.ProcessorPlanRefs {
		refs[index] = ref.Document()
	}
	digest, err := hash(map[string]any{"snapshot_digest": realized.SnapshotDigest, "provisioning": realized.ProvisioningPlan, "orchestration": realized.OrchestrationPlan, "evaluation": realized.EvaluationPlan, "processor_plan_refs": refs})
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

func requireCategory(t *testing.T, err error, want fault.Category) {
	t.Helper()
	if category, known := fault.CategoryOf(err); !known || category != want {
		t.Errorf("error = %v, want category %v", err, want)
	}
}

func batchReferences(t *testing.T) []referenceCompilation {
	t.Helper()
	var typed struct {
		Cases []referenceCompilation `json:"cases"`
	}
	raw, err := readCompressedReference("testdata/typed-public-reference.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	if err = decode(raw, &typed); err != nil {
		t.Fatal(err)
	}
	return []referenceCompilation{referenceCompilations(t)[6], typed.Cases[0]}
}

// TestBatchMatchesTheReferenceForEveryEntry realizes the entries at the same
// time and in reverse order, so that no result depends on an earlier call.
func TestBatchMatchesTheReferenceForEveryEntry(t *testing.T) {
	for _, reference := range batchReferences(t) {
		t.Run(reference.Name, func(t *testing.T) {
			inputs, entries := batchInputs(t, reference)
			requireCompleteBatch(t, inputs, entries)
			instantiate, err := NewBatchInstantiator(inputs.Plan, inputs.Family)
			if err != nil {
				t.Fatal(err)
			}
			realize, err := NewBatchRealizer(inputs, RealizationOptions{})
			if err != nil {
				t.Fatal(err)
			}
			slices.Reverse(entries)
			var group sync.WaitGroup
			for _, entry := range entries {
				group.Go(func() { checkBatchEntry(t, reference, entry, instantiate, realize) })
			}
			group.Wait()
		})
	}
}

func requireCompleteBatch(t *testing.T, inputs RealizationInputs, entries []string) {
	t.Helper()
	planned, present := inputs.Plan.Entries.Value()
	if !present || len(entries) == 0 || len(entries) != len(planned) {
		t.Fatalf("the reference batch has %d of %d entries", len(entries), len(planned))
	}
}

func checkBatchEntry(t *testing.T, reference referenceCompilation, entry string, instantiate func(string) (sdl.InstantiatedScenario, error), realize func(string) (Realization, error)) {
	t.Helper()
	want := reference.Batch[entry]
	instance, err := instantiate(entry)
	if err != nil {
		t.Errorf("instantiate %s: %v", entry, err)
		return
	}
	digest, err := sdl.CanonicalDigest(instance)
	if err != nil || digest != want.Snapshot {
		t.Errorf("snapshot of %s = %s, %v, want %s", entry, digest, err, want.Snapshot)
	}
	realized, err := realize(entry)
	if want.Realization == nil {
		requireCategory(t, err, fault.InvalidInput)
		return
	}
	if err != nil {
		t.Errorf("realize %s: %v", entry, err)
		return
	}
	if got := realizationDigest(t, realized); got != *want.Realization {
		t.Errorf("realization of %s = %s, want %s", entry, got, *want.Realization)
	}
}

// TestBatchOwnsItsInputs changes every mutable input after the preparation.
func TestBatchOwnsItsInputs(t *testing.T) {
	reference := referenceCompilations(t)[6]
	inputs, entries := batchInputs(t, reference)
	target := "target"
	options := RealizationOptions{TargetName: &target, ArtifactAvailability: []planning.ArtifactAvailability{{Address: "provision.node.unused", VerifiedEvidenceRefs: []string{"evidence"}}}}
	realize, err := NewBatchRealizer(inputs, options)
	if err != nil {
		t.Fatal(err)
	}
	before, err := realize(entries[0])
	if err != nil {
		t.Fatal(err)
	}
	target = "changed"
	options.ArtifactAvailability[0].VerifiedEvidenceRefs[0] = "changed"
	inputs.Task = binding.ExperimentTaskV1{}
	if planned, present := inputs.Plan.Entries.Value(); present {
		clear(planned)
	}
	clear(inputs.CaptureSpecs)
	clear(inputs.ParticipantManifests)
	for key, manifest := range inputs.ApparatusManifests {
		if manifest.Backend != nil {
			*manifest.Backend = binding.BackendManifestV2{}
		}
		if manifest.Processor != nil {
			*manifest.Processor = binding.ProcessorManifestV2{}
		}
		inputs.ApparatusManifests[key] = admission.ApparatusManifest{}
	}
	before.ParticipantConfigurations = append(before.ParticipantConfigurations, binding.ParticipantConfigurationResultV1{})
	after, err := realize(entries[0])
	if err != nil {
		t.Fatal(err)
	}
	if realizationDigest(t, after) != realizationDigest(t, before) || len(after.ParticipantConfigurations) == len(before.ParticipantConfigurations) {
		t.Fatal("a later input change reached a batch result")
	}
	if name := after.ExecutionPlan.Context().Scope.TargetName; name == nil || *name != "target" {
		t.Fatalf("target name = %v", name)
	}
	if refs := after.ExecutionPlan.Context().ArtifactAvailability[0].VerifiedEvidenceRefs; refs[0] != "evidence" {
		t.Fatalf("evidence references = %v", refs)
	}
}

// TestRealizationOptionLimits gives each entry point options that the planner
// refuses. A copy must not repair the text before the check.
func TestRealizationOptionLimits(t *testing.T) {
	inputs, entries := batchInputs(t, referenceCompilations(t)[6])
	invalid, long := "\xff", strings.Repeat("a", 1<<20+1)
	for name, options := range map[string]RealizationOptions{
		"invalid target name":     {TargetName: &invalid},
		"long target name":        {TargetName: &long},
		"invalid identifier":      {ArtifactAvailability: []planning.ArtifactAvailability{{Address: "a", AvailableCandidateIDs: []string{invalid}}}},
		"too many availabilities": {ArtifactAvailability: make([]planning.ArtifactAvailability, 16385)},
	} {
		t.Run(name, func(t *testing.T) {
			realize, err := NewBatchRealizer(inputs, options)
			requireCategory(t, err, fault.InvalidInput)
			if realize != nil {
				t.Fatal("a batch was returned with its refusal")
			}
			_, err = RealizeEntry(inputs, entries[0], options)
			requireCategory(t, err, fault.InvalidInput)
		})
	}
}

func TestBatchRefusals(t *testing.T) {
	reference := referenceCompilations(t)[6]
	inputs, entries := batchInputs(t, reference)
	realize, err := NewBatchRealizer(inputs, RealizationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = realize("unknown")
	requireCategory(t, err, fault.NotFound)
	if _, err = realize(entries[0]); err != nil {
		t.Fatal("a refused entry stopped the batch:", err)
	}
	foreign := inputs
	foreign.Family = compilerRequest(t, referenceCompilations(t)[9].Request).Family
	if instantiate, familyErr := NewBatchInstantiator(foreign.Plan, foreign.Family); familyErr == nil || instantiate != nil {
		t.Fatal("a foreign family was admitted")
	}
	if batch, familyErr := NewBatchRealizer(foreign, RealizationOptions{}); familyErr == nil || batch != nil {
		t.Fatal("a foreign family was admitted for realization")
	}
}

// TestParallelismMustEqualTheFamily covers a plan that is sealed again with a
// parallelism that the family did not author.
func TestParallelismMustEqualTheFamily(t *testing.T) {
	inputs, _ := batchInputs(t, referenceCompilations(t)[6])
	owner, err := trialOwner()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := encoded(inputs.Plan)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err = decode(raw, &document); err != nil {
		t.Fatal(err)
	}
	document["trial_parallelism"] = map[string]any{"posture": "open"}
	if raw, err = encoded(document); err != nil {
		t.Fatal(err)
	}
	sealed, err := admission.SealTrialPlan(owner, raw, trialIngress())
	if err != nil {
		t.Fatal(err)
	}
	var plan binding.AdmittedTrialPlanV1
	if err = decode(sealed.JSON(), &plan); err != nil {
		t.Fatal(err)
	}
	_, err = NewBatchInstantiator(plan, inputs.Family)
	requireCategory(t, err, fault.InvalidInput)
}
