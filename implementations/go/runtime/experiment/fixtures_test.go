package experiment

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type runtimeReferenceRequest struct {
	InputRefs          json.RawMessage                            `json:"input_refs"`
	Apparatus          json.RawMessage                            `json:"apparatus"`
	ExecutionAuthority json.RawMessage                            `json:"execution_authority"`
	Family             json.RawMessage                            `json:"family"`
	Experiment         json.RawMessage                            `json:"experiment"`
	Envelope           json.RawMessage                            `json:"realization_envelope"`
	Task               binding.ExperimentTaskV1                   `json:"task"`
	Capture            map[string]binding.ExperimentCaptureSpecV1 `json:"capture_specs"`
	Manifests          []struct {
		Key      []string        `json:"key"`
		Manifest json.RawMessage `json:"manifest"`
	} `json:"apparatus_manifests"`
}
type runtimeReferenceCompilation struct {
	Name    string                      `json:"name"`
	Plan    binding.AdmittedTrialPlanV1 `json:"plan"`
	Request runtimeReferenceRequest     `json:"request"`
}

func runtimeInputs(t *testing.T) trial.RealizationInputs {
	t.Helper()
	return runtimeInputFixture(t, runtimeRealizationCase(t))
}

func runtimeRealizationCase(t *testing.T) runtimeReferenceCompilation {
	t.Helper()
	raw, err := readCompressedReference("../../processor/trial/testdata/compiler-reference.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []runtimeReferenceCompilation `json:"cases"`
	}
	if json.Unmarshal(raw, &fixture) != nil {
		t.Fatal("bad fixture")
	}
	for _, item := range fixture.Cases {
		if item.Name == "processor-realization" {
			return item
		}
	}
	t.Fatal("missing case")
	return runtimeReferenceCompilation{}
}

// parallelRuntimeInputs declares two parallel trials in the family and compiles
// the plan from that family. Admission requires the two to agree.
func parallelRuntimeInputs(t *testing.T) trial.RealizationInputs {
	t.Helper()
	item := runtimeRealizationCase(t)
	var family, refs, apparatus, authority map[string]any
	for _, source := range []struct {
		raw    json.RawMessage
		target *map[string]any
	}{{item.Request.Family, &family}, {item.Request.InputRefs, &refs}, {item.Request.Apparatus, &apparatus}, {item.Request.ExecutionAuthority, &authority}} {
		decoder := json.NewDecoder(bytes.NewReader(source.raw))
		decoder.UseNumber()
		if decoder.Decode(source.target) != nil {
			t.Fatal("bad fixture")
		}
	}
	family["trial_parallelism"] = map[string]any{"posture": "exact", "count": 2}
	var err error
	if item.Request.Family, err = json.Marshal(family); err != nil {
		t.Fatal(err)
	}
	input := runtimeInputFixture(t, item)
	digest, err := sdl.CanonicalDigest(input.Family)
	if err != nil {
		t.Fatal(err)
	}
	familyRef, ok := refs["scenario_family_ref"].(map[string]any)
	if !ok {
		t.Fatal("bad fixture")
	}
	familyRef["ref_digest"] = digest
	request := trial.Request{
		Family: input.Family, Experiment: input.Experiment, Task: input.Task, RealizationEnvelope: input.RealizationEnvelope,
		CaptureSpecs: input.CaptureSpecs, ApparatusManifests: input.ApparatusManifests,
		Limits: trial.DefaultLimits(), MixedCompositionLimits: trial.DefaultMixedCompositionLimits(),
	}
	owner, err := experimentOwner()
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []struct {
		target   *admission.Fragment
		profile  admission.FragmentProfile
		document map[string]any
	}{
		{&request.InputRefs, admission.TrialInputRefs, refs},
		{&request.Apparatus, admission.TrialApparatus, apparatus},
		{&request.ExecutionAuthority, admission.TrialExecutionAuthority, authority},
	} {
		if *fragment.target, err = admission.AdmitFragment(owner, fragment.profile, fragment.document, runtimeIngress()); err != nil {
			t.Fatal(err)
		}
	}
	compiled, err := trial.Compile(request)
	if err != nil {
		t.Fatal(err)
	}
	if compiled.Plan == nil {
		t.Fatalf("parallel plan was refused: %+v", compiled)
	}
	input.Plan = *compiled.Plan
	return input
}

func runtimeInputFixture(t *testing.T, item runtimeReferenceCompilation) trial.RealizationInputs {
	t.Helper()
	owner, err := experimentOwner()
	if err != nil {
		t.Fatal(err)
	}
	family, err := sdl.Parse(item.Request.Family, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	family, err = sdl.AdmitFamily(family)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := owner.Validate("experiment-authoring-input-v1", item.Request.Experiment, runtimeIngress(), nil)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := owner.Validate("realization-envelope-v1", item.Request.Envelope, runtimeIngress(), nil)
	if err != nil {
		t.Fatal(err)
	}
	input := trial.RealizationInputs{Plan: item.Plan, Family: family, Experiment: spec, RealizationEnvelope: envelope, Task: item.Request.Task, CaptureSpecs: item.Request.Capture, ApparatusManifests: map[trial.ApparatusManifestKey]admission.ApparatusManifest{}}
	for _, manifest := range item.Request.Manifests {
		key := trial.ApparatusManifestKey{ComponentKind: manifest.Key[0], ComponentName: manifest.Key[1], ComponentVersion: manifest.Key[2], ManifestVersion: manifest.Key[3]}
		input.ApparatusManifests[key] = runtimeManifestFixture(t, key.ComponentKind, manifest.Manifest)
		if key.ComponentKind == termBackend {
			input.BackendKey = key
		}
	}
	return input
}
func runtimeManifestFixture(t *testing.T, kind string, raw json.RawMessage) admission.ApparatusManifest {
	t.Helper()
	if kind == "processor" {
		var dto binding.ProcessorManifestV2
		if json.Unmarshal(raw, &dto) != nil {
			t.Fatal("processor")
		}
		return admission.ApparatusManifest{Processor: &dto}
	}
	var dto binding.BackendManifestV2
	if json.Unmarshal(raw, &dto) != nil {
		t.Fatal(termBackend)
	}
	return admission.ApparatusManifest{Backend: &dto}
}
