package admission

import (
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/capture"
)

// ExperimentEvidenceInputs contains acquired bytes and their concrete authorities.
// Artifact locators are inert labels; this boundary never opens or fetches them.
type ExperimentEvidenceInputs struct {
	CaptureSpecs, EvidenceRecords map[string]validation.Value
	ArtifactReaders               map[string]io.Reader
	Scenarios                     []EvidenceScenario
	// Limits replace the default limits: 1,024 items, 64 MiB for each artifact
	// and 256 MiB in total. Structured content keeps its 64 MiB limit.
	Limits *AssociatedArtifactLimits
	// BackendManifest is the original admitted backend manifest. Whole-file
	// evidence requires it; the zero value means that it is absent.
	BackendManifest validation.Value
}
type evidenceRequirement struct {
	spec, requirement any
	terms             capture.Dimensions
}
type evidenceBinding struct{ requirement, version, artifactID, digest, locator string }
type experimentEvidence struct {
	owner        *Validator
	task, run    any
	requirements map[string]evidenceRequirement
	records      map[string][]any
	readers      map[string]io.Reader
	content      map[string]*experimentEvidencePayload
	verified     map[string]bool
	backend      *evidenceBackend
	maxItems     int
}

// ValidateExperimentRun checks task protocol, provenance and content-backed evidence.
// Successful cleanup or a metadata-only record cannot satisfy an evidence claim.
func ValidateExperimentRun(v *Validator, task, run validation.Value, inputs *ExperimentEvidenceInputs) error {
	taskView, err := v.experimentValue(task, termExperimentTaskV1)
	if err != nil {
		return err
	}
	runView, err := v.experimentValue(run, termExperimentRunV1)
	if err != nil {
		return err
	}
	if err = v.taskRunJoin(taskView, runView); err != nil {
		return err
	}
	relations := append(slices.Clone(array(at(taskView, "evidence_requirement_relations"))), array(at(runView, "evidence_requirement_relations"))...)
	if inputs == nil {
		return require(len(relations) == 0 && !taskClaimsEvidence(taskView))
	}
	state, err := v.prepareExperimentEvidence(taskView, runView, *inputs)
	if err != nil {
		return err
	}
	if len(relations) > 0 {
		if err = v.experimentEvidenceRelations(relations, *inputs); err != nil {
			return err
		}
	}
	return state.validate()
}
func taskClaimsEvidence(task any) bool {
	if len(array(at(task, "evaluation_protocol", "observation_requirements"))) > 0 {
		return true
	}
	for _, metric := range object(at(task, "evaluation_protocol", "metric_definitions")) {
		if len(array(at(metric, "evidence_requirements"))) > 0 {
			return true
		}
	}
	return false
}
func (e *Validator) experimentEvidenceRelations(relations []any, inputs ExperimentEvidenceInputs) error {
	fragments := make([]Fragment, 0, len(relations))
	for _, relation := range relations {
		fragment, err := AdmitFragment(e, ExperimentEvidenceRequirementRelation, relation, experimentEvidenceLimits())
		if err != nil {
			return err
		}
		fragments = append(fragments, fragment)
	}
	specs := make([]binding.ExperimentCaptureSpecV1, 0, len(inputs.CaptureSpecs))
	for _, value := range inputs.CaptureSpecs {
		spec, err := captureSpecTransport(value)
		if err != nil {
			return err
		}
		specs = append(specs, spec)
	}
	return CheckEvidenceRequirementRelations(e, fragments, slices.Clone(inputs.Scenarios), specs)
}
func captureSpecTransport(value validation.Value) (binding.ExperimentCaptureSpecV1, error) {
	if value.ContractID() != contractExperimentCapture {
		return binding.ExperimentCaptureSpecV1{}, invalid()
	}
	transport, err := value.Transport()
	if err != nil {
		return binding.ExperimentCaptureSpecV1{}, err
	}
	spec, ok := transport.(binding.ExperimentCaptureSpecV1)
	if !ok {
		return binding.ExperimentCaptureSpecV1{}, invalid()
	}
	return spec, nil
}

// defaultEvidenceLimits bound the in-memory validation of structured evidence.
func defaultEvidenceLimits() AssociatedArtifactLimits {
	return AssociatedArtifactLimits{MaxArtifacts: 1024, MaxTotalBytes: 256 << 20, MaxArtifactBytes: 64 << 20}
}
func (e *Validator) prepareExperimentEvidence(task, run any, inputs ExperimentEvidenceInputs) (*experimentEvidence, error) {
	limits := defaultEvidenceLimits()
	if inputs.Limits != nil {
		limits = *inputs.Limits
		limits.MaxArtifacts = min(limits.MaxArtifacts, 1024)
	}
	if !limits.allows(array(at(run, "evidence_artifacts"))) || max(len(inputs.CaptureSpecs), len(inputs.EvidenceRecords), len(inputs.ArtifactReaders)) > limits.MaxArtifacts {
		return nil, invalid()
	}
	backend, err := e.loadEvidenceBackend(inputs.BackendManifest)
	if err != nil {
		return nil, err
	}
	state := &experimentEvidence{owner: e, task: task, run: run, requirements: map[string]evidenceRequirement{}, records: map[string][]any{}, readers: maps.Clone(inputs.ArtifactReaders), content: map[string]*experimentEvidencePayload{}, verified: map[string]bool{}, backend: backend, maxItems: limits.MaxArtifacts}
	specs, err := state.loadCaptureSpecs(inputs.CaptureSpecs)
	if err != nil {
		return nil, err
	}
	records, err := state.loadEvidenceRecords(inputs.EvidenceRecords)
	if err != nil {
		return nil, err
	}
	if !evidenceSuppliedSet(at(run, "traceability", "capture_spec_refs"), specs, "capture_spec_id", "spec_version") || !evidenceSuppliedSet(at(run, "traceability", "evidence_record_refs"), records, "evidence_record_id", "record_version") {
		return nil, invalid()
	}
	if err := evidenceRetainedOriginals(run, records); err != nil {
		return nil, err
	}
	if err := evidenceAugmentationProducers(run); err != nil {
		return nil, err
	}
	return state, nil
}
func (s *experimentEvidence) loadCaptureSpecs(inputs map[string]validation.Value) ([]any, error) {
	specs := []any{}
	for _, id := range slices.Sorted(maps.Keys(inputs)) {
		spec, err := s.owner.experimentValue(inputs[id], contractExperimentCapture)
		if err != nil {
			return nil, err
		}
		transport, err := captureSpecTransport(inputs[id])
		if err != nil {
			return nil, err
		}
		terms, err := capture.SpecDimensions(transport)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
		for id, requirement := range object(at(spec, "capture_requirements")) {
			if _, present := s.requirements[id]; present {
				return nil, invalid()
			}
			s.requirements[id] = evidenceRequirement{spec, requirement, terms[id]}
			if len(s.requirements) > s.maxItems {
				return nil, invalid()
			}
		}
	}
	return specs, nil
}
func (s *experimentEvidence) loadEvidenceRecords(inputs map[string]validation.Value) ([]any, error) {
	records := []any{}
	for _, id := range slices.Sorted(maps.Keys(inputs)) {
		record, err := s.owner.experimentValue(inputs[id], termExperimentEvidenceRecordV1)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
		key := join(stringAt(record, "capture_spec_ref", fieldRefID), stringAt(record, "capture_requirement_ref"))
		s.records[key] = append(s.records[key], record)
		requirement, present := s.requirements[stringAt(record, "capture_requirement_ref")]
		if !present || stringAt(requirement.spec, "capture_spec_id") != stringAt(record, "capture_spec_ref", fieldRefID) {
			return nil, invalid()
		}
	}
	return records, nil
}

// evidenceSuppliedSet requires one supplied value for each referenced identity.
func evidenceSuppliedSet(refs any, values []any, idField, versionField string) bool {
	referenced := rowTupleSet(refs, fieldRefID, fieldRefVersion)
	supplied := rowTupleSet(values, idField, versionField)
	return len(supplied) == len(values) && equalSet(referenced, supplied)
}

// evidenceRetainedOriginals refuses a supplied record that differs from the
// original record that the run's execution accounting retains.
func evidenceRetainedOriginals(run any, records []any) error {
	supplied := map[string]any{}
	for _, record := range records {
		supplied[join(stringAt(record, "evidence_record_id"), stringAt(record, "record_version"))] = record
	}
	for _, attempt := range array(at(run, "execution_accounting", "attempts")) {
		for _, original := range array(at(attempt, "evidence_records")) {
			record, present := supplied[join(stringAt(original, "evidence_record_id"), stringAt(original, "record_version"))]
			if present && !equal(record, original) {
				return invalid()
			}
		}
	}
	return nil
}
func evidenceAugmentationProducers(run any) error {
	for _, disclosure := range array(at(run, "augmentation_disclosures")) {
		producer := at(disclosure, "augmented_by_ref")
		found := false
		for _, component := range object(at(run, "apparatus_context", termComponents)) {
			if stringAt(component, "component_kind") == stringAt(producer, fieldRefKind) && identityMatches(at(component, termIdentity), producer) {
				found = true
				break
			}
		}
		if !found {
			return invalid()
		}
	}
	return nil
}
func (s *experimentEvidence) validate() error {
	bindings := map[string]evidenceBinding{}
	for _, id := range s.requirementOrder() {
		requirement := s.requirements[id]
		records := s.records[join(stringAt(requirement.spec, "capture_spec_id"), id)]
		if len(records) != 1 {
			return invalid()
		}
		record := records[0]
		if err := evidenceRecordBinding(s.task, s.run, requirement, record); err != nil {
			return err
		}
		artifact, err := evidenceArtifact(s.run, record)
		if err != nil {
			return err
		}
		if requirement.terms.OutputContract == termWholeFileV1 {
			if err = s.fileOffer(requirement, artifact); err != nil {
				return err
			}
		}
		if err = s.validateContent(requirement.requirement, record, artifact); err != nil {
			return err
		}
		bindings[id] = evidenceBinding{id, stringAt(record, "record_version"), stringAt(artifact, termArtifactID), stringAt(artifact, "checksum", "algorithm") + ":" + stringAt(artifact, "checksum", termValue), stringAt(artifact, "uri")}
	}
	return evidenceTaskBindings(s.task, s.run, bindings)
}

// requirementOrder puts structured content before whole files. One forward-only
// reader can then serve both, because only structured content retains bytes.
func (s *experimentEvidence) requirementOrder() []string {
	return slices.SortedFunc(maps.Keys(s.requirements), func(a, b string) int {
		left, right := s.requirements[a].terms.OutputContract == termWholeFileV1, s.requirements[b].terms.OutputContract == termWholeFileV1
		if left != right {
			if right {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
}
func evidenceTaskBindings(task, run any, bindings map[string]evidenceBinding) error {
	for _, requirement := range array(at(task, "evaluation_protocol", "observation_requirements")) {
		if !evidenceBindingMatches(bindings[stringAt(requirement, fieldRefID)], requirement, nil) {
			return invalid()
		}
	}
	for _, metric := range object(at(task, "evaluation_protocol", "metric_definitions")) {
		for _, ref := range array(at(metric, "evidence_requirements")) {
			if _, present := bindings[stringAt(ref, fieldRefID)]; !present {
				return invalid()
			}
		}
	}
	for _, result := range object(at(run, "result_summaries")) {
		metric := at(task, "evaluation_protocol", "metric_definitions", stringAt(result, "metric_id"))
		ids := rowSet(at(result, fieldEvidenceRefs), fieldRefID)
		for _, requirement := range array(at(metric, "evidence_requirements")) {
			if !evidenceBindingMatches(bindings[stringAt(requirement, fieldRefID)], requirement, ids) {
				return invalid()
			}
		}
	}
	return nil
}
func evidenceBindingMatches(binding evidenceBinding, ref any, artifacts map[string]bool) bool {
	if stringAt(ref, fieldRefKind) != termEvidence || stringAt(ref, fieldRefID) != binding.requirement || binding.requirement == "" || artifacts != nil && !artifacts[binding.artifactID] {
		return false
	}
	if at(ref, fieldRefVersion) != nil && stringAt(ref, fieldRefVersion) != binding.version {
		return false
	}
	if at(ref, "ref_digest") != nil && !strings.EqualFold(stringAt(ref, "ref_digest"), binding.digest) {
		return false
	}
	return at(ref, "ref_path") == nil || stringAt(ref, "ref_path") == binding.locator
}
