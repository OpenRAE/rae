package trial

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// batchRealizer holds the plan-wide facts and the owned inputs of one plan.
type batchRealizer struct {
	planInstantiator

	request Request
	input   compilationInputs
	backend ApparatusManifestKey
	capture processor.CaptureInputs
	options RealizationOptions
}

// NewBatchRealizer admits a complete plan and its plan-wide inputs one time. The
// returned function realizes one entry and is safe for concurrent calls. It
// checks the apparatus, the authority and the cleanup of each entry. A later
// change to the inputs by the caller does not change a result.
func NewBatchRealizer(inputs RealizationInputs, options RealizationOptions) (func(entryID string) (Realization, error), error) {
	sealed, err := sealPlan(inputs.Plan)
	if err != nil {
		return nil, err
	}
	batch := batchRealizer{backend: inputs.BackendKey}
	if batch.options, err = ownedOptions(options); err != nil {
		return nil, err
	}
	if batch.request, err = planRequest(sealed, inputs); err != nil {
		return nil, err
	}
	if batch.input, err = preparePlanInputs(batch.request); err != nil {
		return nil, err
	}
	if err = authoringSelections(batch.request, batch.input, sealed.document); err != nil {
		return nil, err
	}
	if batch.capture, err = captureInputs(batch.request, batch.input); err != nil {
		return nil, err
	}
	if batch.planInstantiator, err = newPlanInstantiator(sealed, inputs.Family); err != nil {
		return nil, err
	}
	return batch.realize, nil
}

// RealizeEntry projects one sealed entry through the existing SDL compiler and planner.
func RealizeEntry(inputs RealizationInputs, entryID string, options RealizationOptions) (Realization, error) {
	realize, err := NewBatchRealizer(inputs, options)
	if err != nil {
		return Realization{}, err
	}
	return realize(entryID)
}

func (b batchRealizer) realize(entryID string) (Realization, error) {
	entry, err := b.entry(entryID)
	if err != nil {
		return Realization{}, err
	}
	input, err := b.entryInputs(entry)
	if err != nil {
		return Realization{}, err
	}
	backend, present := input.backends[b.backend]
	if !present {
		return Realization{}, trialInvalid()
	}
	processorManifest, err := realizationProcessor(input)
	if err != nil {
		return Realization{}, err
	}
	instantiated, err := b.instantiate(entryID)
	if err != nil {
		return Realization{}, err
	}
	compiled, err := processor.CompileWithOptions(instantiated, processor.CompileOptions{Capture: b.capture})
	if err != nil {
		return Realization{}, err
	}
	result, err := planning.PlanWithManifest(compiled, backend, planning.Options{ProcessorManifest: processorManifest, RealizationEnvelope: &input.envelope, Scope: &planning.Scope{TargetName: b.options.TargetName, RunID: &entry.RunID, InstantiationID: &entry.ID}, ArtifactAvailability: b.options.ArtifactAvailability})
	if err != nil {
		return Realization{}, err
	}
	if result.Plan == nil || !result.Plan.Valid() {
		return Realization{}, trialInvalid()
	}
	digest, err := sdl.CanonicalDigest(instantiated)
	if err != nil {
		return Realization{}, err
	}
	realization := Realization{Instantiated: instantiated, SnapshotDigest: digest, ExecutionPlan: result.Plan, ProvisioningPlan: result.Plan.Provisioning(), OrchestrationPlan: result.Plan.Orchestration(), EvaluationPlan: result.Plan.Evaluation(), ParticipantConfigurations: []binding.ParticipantConfigurationResultV1{}, ProcessorPlanRefs: []admission.Fragment{}}
	if err = realizationArtifacts(input.owner, entry, &realization); err != nil {
		return Realization{}, err
	}
	return realization, nil
}
func realizationArtifacts(owner *admission.Validator, entry trialEntry, realization *Realization) error {
	for _, item := range []struct {
		kind, contract string
		value          any
	}{{"provisioning", "provisioning-plan-v1", realization.ProvisioningPlan}, {"orchestration", "orchestration-plan-v1", realization.OrchestrationPlan}, {"evaluation", "evaluation-plan-v1", realization.EvaluationPlan}} {
		ref, err := processorReference(owner, entry.RunID, item.kind, item.contract, item.value)
		if err != nil {
			return err
		}
		realization.ProcessorPlanRefs = append(realization.ProcessorPlanRefs, ref)
	}
	for _, raw := range entry.Configurations {
		var configuration binding.ParticipantConfigurationResultV1
		if decode(raw, &configuration) != nil {
			return trialInvalid()
		}
		realization.ParticipantConfigurations = append(realization.ParticipantConfigurations, configuration)
	}
	return nil
}

// planRequest owns the caller's mutable inputs. The family, the experiment and
// the envelope are immutable.
func planRequest(plan sealedPlan, inputs RealizationInputs) (Request, error) {
	request := Request{Family: inputs.Family, Experiment: inputs.Experiment, RealizationEnvelope: inputs.RealizationEnvelope, CaptureSpecs: map[string]binding.ExperimentCaptureSpecV1{}, ParticipantManifests: map[ParticipantManifestKey]binding.ParticipantImplementationManifestV1{}, ApparatusManifests: map[ApparatusManifestKey]admission.ApparatusManifest{}, Limits: DefaultLimits(), MixedCompositionLimits: DefaultMixedCompositionLimits()}
	var err error
	if request.Task, err = owned(inputs.Task); err != nil {
		return Request{}, err
	}
	for key, spec := range inputs.CaptureSpecs {
		if request.CaptureSpecs[key], err = owned(spec); err != nil {
			return Request{}, err
		}
	}
	for key, manifest := range inputs.ParticipantManifests {
		if request.ParticipantManifests[key], err = owned(manifest); err != nil {
			return Request{}, err
		}
	}
	for key, manifest := range inputs.ApparatusManifests {
		if request.ApparatusManifests[key], err = ownedApparatus(manifest); err != nil {
			return Request{}, err
		}
	}
	request.InputRefs, err = plan.fragment(plan.document.Refs, admission.TrialInputRefs)
	return request, err
}

func (p sealedPlan) fragment(raw json.RawMessage, profile admission.FragmentProfile) (admission.Fragment, error) { //nolint:ireturn // The contract owner mints this admitted fragment.
	var value any
	if decode(raw, &value) != nil {
		return nil, trialInvalid()
	}
	return admission.AdmitFragment(p.owner, profile, value, trialIngress())
}

// entryInputs selects and checks the apparatus, the authority and the cleanup
// of one entry.
func (b batchRealizer) entryInputs(entry trialEntry) (compilationInputs, error) {
	input, request := b.input, b.request
	var apparatus struct {
		Kind string `json:"realization_kind"`
	}
	if decode(entry.Apparatus, &apparatus) != nil || apparatus.Kind == "mixed-composition" {
		return input, trialInvalid()
	}
	var cleanup cleanupTemplate
	if decode(b.document.Cleanup[entry.Controls.CleanupRef], &cleanup) != nil {
		return input, trialInvalid()
	}
	cleanupRaw, err := encoded(cleanup)
	if err != nil {
		return input, err
	}
	authority, err := encoded(executionAuthority{entry.Controls.Timeout, entry.Controls.OnTimeout, entry.Controls.OnCancellation, cleanupRaw})
	if err != nil {
		return input, err
	}
	if request.Apparatus, err = b.fragment(entry.Apparatus, admission.TrialApparatus); err != nil {
		return input, err
	}
	if request.ExecutionAuthority, err = b.fragment(authority, admission.TrialExecutionAuthority); err != nil {
		return input, err
	}
	if err = input.entryFragments(request); err != nil {
		return input, err
	}
	err = input.selectedAuthorities(request)
	return input, err
}

// owned copies one transport value, so that it shares no memory with the caller.
func owned[T any](value T) (T, error) { //nolint:ireturn // T is always a concrete transport struct.
	var result T
	if err := admission.CheckTransport(value, trialIngress()); err != nil {
		return result, err
	}
	raw, err := encoded(value)
	if err != nil {
		return result, err
	}
	err = decode(raw, &result)
	return result, err
}

func ownedOptions(options RealizationOptions) (RealizationOptions, error) {
	scope, availability, err := planning.CopyTarget(&planning.Scope{TargetName: options.TargetName}, options.ArtifactAvailability)
	if err != nil {
		return RealizationOptions{}, err
	}
	return RealizationOptions{TargetName: scope.TargetName, ArtifactAvailability: availability}, nil
}

func ownedApparatus(manifest admission.ApparatusManifest) (admission.ApparatusManifest, error) {
	var result admission.ApparatusManifest
	if manifest.Processor != nil {
		value, err := owned(*manifest.Processor)
		if err != nil {
			return result, err
		}
		result.Processor = &value
	}
	if manifest.Backend != nil {
		value, err := owned(*manifest.Backend)
		if err != nil {
			return result, err
		}
		result.Backend = &value
	}
	return result, nil
}
func realizationProcessor(input compilationInputs) (*binding.ProcessorManifestV2, error) {
	var apparatus apparatusBinding
	if decode(input.apparatusJSON, &apparatus) != nil {
		return nil, trialInvalid()
	}
	var selected *binding.ProcessorManifestV2
	for _, ref := range apparatus.Manifests {
		if ref.Subject == nil || ref.Subject.Kind != componentProcessor {
			continue
		}
		key := ApparatusManifestKey{ComponentKind: ref.Subject.Kind, ComponentName: ref.Subject.ID, ComponentVersion: text(ref.Subject.Version), ManifestVersion: text(ref.Version)}
		if selected != nil {
			return nil, trialInvalid()
		}
		selected = input.manifests[key].Processor
	}
	if selected == nil {
		return nil, trialInvalid()
	}
	return selected, nil
}
func captureInputs(request Request, input compilationInputs) (processor.CaptureInputs, error) {
	capture := processor.CaptureInputs{RelationScenario: request.Family}
	for _, id := range slices.Sorted(maps.Keys(request.CaptureSpecs)) {
		capture.CaptureSpecs = append(capture.CaptureSpecs, request.CaptureSpecs[id])
	}
	raw, err := encoded(request.Task)
	if err != nil {
		return capture, err
	}
	var task struct {
		Relations []json.RawMessage `json:"evidence_requirement_relations"`
	}
	if decode(raw, &task) != nil {
		return capture, trialInvalid()
	}
	relations := append(slices.Clone(task.Relations), input.spec.RunPlan.EvidenceRelations...)
	for _, raw := range relations {
		var value any
		if decode(raw, &value) != nil {
			return capture, trialInvalid()
		}
		fragment, err := admission.AdmitFragment(input.owner, admission.ExperimentEvidenceRequirementRelation, value, trialIngress())
		if err != nil {
			return capture, err
		}
		capture.EvidenceRelations = append(capture.EvidenceRelations, fragment)
	}
	return capture, nil
}
func processorReference(owner *admission.Validator, runID, kind, contract string, plan any) (admission.Fragment, error) { //nolint:ireturn // The contract owner mints this admitted reference.
	d, err := hash(plan)
	if err != nil {
		return nil, err
	}
	ref := struct {
		Kind     string `json:"plan_kind"`
		Artifact struct {
			Kind    string  `json:"ref_kind"`
			ID      string  `json:"ref_id"`
			Version string  `json:"ref_version"`
			Digest  string  `json:"ref_digest"`
			Path    *string `json:"ref_path"`
		} `json:"artifact_ref"`
	}{Kind: kind}
	ref.Artifact.Kind = "other"
	ref.Artifact.ID = runID + ":" + kind
	ref.Artifact.Version = contract
	ref.Artifact.Digest = d
	raw, err := encoded(ref)
	if err != nil {
		return nil, err
	}
	var value any
	if decode(raw, &value) != nil {
		return nil, trialInvalid()
	}
	return admission.AdmitFragment(owner, admission.TrialProcessorPlanReference, value, trialIngress())
}
