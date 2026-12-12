package runtime

import (
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const defaultTransitionKind = "participant_action_admitted"

// The members of the published admission request form.
const (
	wireParticipantAddress              = "participant_address"
	wireActionContractAddress           = "action_contract_address"
	wireObservationBoundaryAddress      = "observation_boundary_address"
	wireActionInstanceID                = "action_instance_id"
	wireImplementationManifest          = "implementation_manifest"
	wireImplementationSelection         = "implementation_selection"
	wireEvidenceRefs                    = "evidence_refs"
	wireVisibleRefs                     = "visible_refs"
	wireDisclosedRefs                   = "disclosed_refs"
	wireObservationBoundaryEvidenceRefs = "observation_boundary_evidence_refs"
	wireTemporalContexts                = "temporal_contexts"
	wireActionResult                    = "action_result"
	wireValidatedSelection              = "validated_selection"
	wireStateTransitionKind             = "state_transition_kind"
	wirePostStateDigest                 = "post_state_digest"
	wireRequiresTerminalOutcome         = "requires_terminal_outcome"
	wireTargetAddresses                 = "target_addresses"
	wireExecutionScopeRef               = "execution_scope_ref"
	wireExecutionGeneration             = "execution_generation"
	wireResourceMeasurementRequirements = "resource_measurement_requirements"
	wireTemporalEvidence                = "temporal_evidence"
)

// participantWireKeys returns the members of the published admission
// request form. The first four members are required text.
func participantWireKeys() []string {
	return []string{
		wireParticipantAddress,
		wireActionContractAddress,
		wireObservationBoundaryAddress,
		wireActionInstanceID,
		wireImplementationManifest,
		wireImplementationSelection,
		wireEvidenceRefs,
		wireVisibleRefs,
		wireDisclosedRefs,
		wireObservationBoundaryEvidenceRefs,
		wireTemporalContexts,
		wireActionResult,
		wireValidatedSelection,
		wireStateTransitionKind,
		wirePostStateDigest,
		wireRequiresTerminalOutcome,
		wireTargetAddresses,
		wireExecutionScopeRef,
		wireExecutionGeneration,
		wireResourceMeasurementRequirements,
		wireTemporalEvidence,
	}
}

func wireLimits() ingress.Limits { return ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64} }

// MarshalParticipantAction returns the published JSON form of an admitted
// action request. The form holds every member, with null for an absent
// optional value, and the full projection of each participant model.
func MarshalParticipantAction(request ParticipantActionRequest) ([]byte, error) {
	input, err := ParticipantActionInputFor(request)
	if err != nil {
		return nil, err
	}
	manifest, err := transportValue(input.ImplementationManifest)
	if err != nil {
		return nil, err
	}
	document := map[string]any{
		wireParticipantAddress: input.ParticipantAddress, wireActionContractAddress: input.ActionContractAddress,
		wireObservationBoundaryAddress: input.ObservationBoundaryAddress, wireActionInstanceID: input.ActionInstanceID,
		wireImplementationManifest: manifest, wireImplementationSelection: input.ImplementationSelection.Document(),
		wireEvidenceRefs: wireTexts(input.EvidenceRefs), wireVisibleRefs: wireTexts(input.VisibleRefs), wireDisclosedRefs: wireTexts(input.DisclosedRefs),
		wireObservationBoundaryEvidenceRefs: wireTexts(input.ObservationBoundaryEvidenceRefs),
		wireTemporalContexts:                wireFragments(input.TemporalContexts, modelCarrier),
		wireActionResult:                    nil, wireValidatedSelection: nil,
		wireStateTransitionKind: input.StateTransitionKind, wirePostStateDigest: nil, wireRequiresTerminalOutcome: input.RequiresTerminalOutcome,
		wireTargetAddresses: wireTexts(input.TargetAddresses), wireExecutionScopeRef: nil, wireExecutionGeneration: nil,
		wireResourceMeasurementRequirements: wireFragments(input.ResourceMeasurementRequirements, ""),
		wireTemporalEvidence:                wireFragments(input.TemporalEvidence, modelProof),
	}
	if input.ActionResult != nil {
		document[wireActionResult] = modelDefaults(modelResult, input.ActionResult.Document())
	}
	if input.ValidatedSelection != nil {
		document[wireValidatedSelection] = input.ValidatedSelection.Document()
	}
	if input.PostStateDigest != nil {
		document[wirePostStateDigest] = *input.PostStateDigest
	}
	if input.ExecutionScopeRef != nil {
		document[wireExecutionScopeRef], document[wireExecutionGeneration] = *input.ExecutionScopeRef, *input.ExecutionGeneration
	}
	return json.Marshal(document)
}

// UnmarshalParticipantAction admits the published JSON form of an action
// request. An absent optional member takes its published default. The
// request passes every check of BindParticipantAction.
func UnmarshalParticipantAction(data []byte) (ParticipantActionRequest, error) { //nolint:ireturn // The declared public API returns the portable role interface.
	parsed, err := ingress.Parse(data, wireLimits(), ingress.Object)
	if err != nil {
		return nil, invalidRequest()
	}
	document, _ := parsed.(map[string]any)
	for key := range document {
		if !slices.Contains(participantWireKeys(), key) {
			return nil, invalidRequest()
		}
	}
	input, err := wireInput(document)
	if err != nil {
		return nil, err
	}
	return BindParticipantAction(input)
}

func wireInput(document map[string]any) (ParticipantActionInput, error) {
	var input ParticipantActionInput
	owner, err := validator()
	if err != nil {
		return input, err
	}
	if err = wireRequired(owner, document, &input); err != nil {
		return input, err
	}
	if err = wireCollections(owner, document, &input); err != nil {
		return input, err
	}
	if err = wireOptionalFragments(owner, document, &input); err != nil {
		return input, err
	}
	return input, wireScalars(document, &input)
}

// wireRequired reads the required text members, the manifest and the selection.
func wireRequired(owner *admission.Validator, document map[string]any, input *ParticipantActionInput) error {
	required := make([]string, 4)
	for i, key := range participantWireKeys()[:4] {
		text, ok := document[key].(string)
		if !ok {
			return invalidRequest()
		}
		required[i] = text
	}
	input.ParticipantAddress, input.ActionContractAddress, input.ObservationBoundaryAddress, input.ActionInstanceID = required[0], required[1], required[2], required[3]
	manifest, err := json.Marshal(document[wireImplementationManifest])
	if err != nil || document[wireImplementationManifest] == nil || json.Unmarshal(manifest, &input.ImplementationManifest) != nil {
		return invalidRequest()
	}
	if input.ImplementationSelection, err = admission.AdmitFragment(owner, admission.ParticipantImplementationSelection, document[wireImplementationSelection], wireLimits()); err != nil {
		return invalidRequest()
	}
	return nil
}

// wireCollections reads the text lists and the fragment lists.
func wireCollections(owner *admission.Validator, document map[string]any, input *ParticipantActionInput) error {
	var err error
	lists := map[string]*[]string{wireEvidenceRefs: &input.EvidenceRefs, wireVisibleRefs: &input.VisibleRefs, wireDisclosedRefs: &input.DisclosedRefs,
		wireObservationBoundaryEvidenceRefs: &input.ObservationBoundaryEvidenceRefs, wireTargetAddresses: &input.TargetAddresses}
	for key, target := range lists {
		if *target, err = wireTextList(document[key]); err != nil {
			return err
		}
	}
	fragments := map[string]struct {
		target  *[]admission.Fragment
		profile admission.FragmentProfile
	}{wireTemporalContexts: {&input.TemporalContexts, admission.ParticipantTemporalContext}, wireTemporalEvidence: {&input.TemporalEvidence, admission.ParticipantTemporalEvidence},
		wireResourceMeasurementRequirements: {&input.ResourceMeasurementRequirements, admission.ParticipantResourceMeasurement}}
	for key, group := range fragments {
		if *group.target, err = wireFragmentList(owner, document[key], group.profile); err != nil {
			return err
		}
	}
	return nil
}

// wireOptionalFragments reads the optional result and validated selection.
func wireOptionalFragments(owner *admission.Validator, document map[string]any, input *ParticipantActionInput) error {
	for key, entry := range map[string]struct {
		target  *admission.Fragment
		profile admission.FragmentProfile
	}{wireActionResult: {&input.ActionResult, admission.ParticipantActionResult}, wireValidatedSelection: {&input.ValidatedSelection, admission.ValidatedActionSelection}} {
		value := document[key]
		if value == nil {
			continue
		}
		fragment, err := admission.AdmitFragment(owner, entry.profile, value, wireLimits())
		if err != nil {
			return invalidRequest()
		}
		*entry.target = fragment
	}
	return nil
}

func wireScalars(document map[string]any, input *ParticipantActionInput) error {
	input.StateTransitionKind = defaultTransitionKind
	if value, present := document[wireStateTransitionKind]; present {
		text, ok := value.(string)
		if !ok {
			return invalidRequest()
		}
		input.StateTransitionKind = text
	}
	if value, present := document[wireRequiresTerminalOutcome]; present {
		flag, ok := value.(bool)
		if !ok {
			return invalidRequest()
		}
		input.RequiresTerminalOutcome = flag
	}
	return wireOptionalScalars(document, input)
}

// wireOptionalScalars reads the nullable digest, scope and generation.
func wireOptionalScalars(document map[string]any, input *ParticipantActionInput) error {
	for key, target := range map[string]**string{wirePostStateDigest: &input.PostStateDigest, wireExecutionScopeRef: &input.ExecutionScopeRef} {
		if value := document[key]; value != nil {
			text, ok := value.(string)
			if !ok {
				return invalidRequest()
			}
			*target = &text
		}
	}
	value := document[wireExecutionGeneration]
	if value == nil {
		return nil
	}
	number, ok := value.(json.Number)
	generation, err := number.Int64()
	if !ok || err != nil {
		return invalidRequest()
	}
	input.ExecutionGeneration = &generation
	return nil
}

func wireTextList(value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, invalidRequest()
	}
	result := make([]string, len(items))
	for i, item := range items {
		if result[i], ok = item.(string); !ok {
			return nil, invalidRequest()
		}
	}
	return result, nil
}

func wireFragmentList(owner *admission.Validator, value any, profile admission.FragmentProfile) ([]admission.Fragment, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, invalidRequest()
	}
	result := make([]admission.Fragment, len(items))
	for i, item := range items {
		fragment, err := admission.AdmitFragment(owner, profile, item, wireLimits())
		if err != nil {
			return nil, invalidRequest()
		}
		result[i] = fragment
	}
	return result, nil
}

func wireTexts(values []string) []any {
	result := make([]any, len(values))
	for i, value := range values {
		result[i] = value
	}
	return result
}

func wireFragments(fragments []admission.Fragment, model string) []any {
	result := make([]any, len(fragments))
	for i, fragment := range fragments {
		result[i] = fragment.Document()
		if model != "" {
			result[i] = modelDefaults(model, result[i])
		}
	}
	return result
}

func transportValue(manifest binding.ParticipantImplementationManifestV1) (any, error) {
	raw, err := json.Marshal(manifest)
	if err != nil {
		return nil, invalidRequest()
	}
	return ingress.Parse(raw, wireLimits(), ingress.Object)
}
