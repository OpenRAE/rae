package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// The episode binding ports the ACT-623 implementation admission. It adds
// no deployment graph and no condition evaluation.
const (
	episodePolicyKind      = "participant-episode-policy"
	episodeInterrupted     = "interrupted"
	episodeResultUnproved  = "runtime.participant-episode-result-unverified"
	episodeResultFault     = "runtime-participant-episode-result-unverified"
	schedulingDueAddress   = "runtime.participant.due"
	episodeResetRefusal    = "runtime.participant-episode-reset-refused"
	restartAction          = "restart"
	maxEpisodeImplementers = 4096
)

// episodeContracts returns the participant contracts that an episode
// implementation and its target support.
func episodeContracts() []string {
	return []string{"participant-episode-state-envelope-v1", "participant-episode-history-event-stream-v1"}
}

// ParticipantEpisodeImplementation pairs one participant implementation
// manifest with its exact participant selection.
type ParticipantEpisodeImplementation struct {
	Manifest  binding.ParticipantImplementationManifestV1
	Selection admission.Fragment
}

// ParticipantEpisodeBinding retains the authored episode policies of one
// compiled model and one implementation for each governed participant.
type ParticipantEpisodeBinding interface{ participantEpisodeBinding() }

type episodePolicy struct {
	Address       string   `json:"-"`
	Specification string   `json:"behavior_specification_address"`
	Participants  []string `json:"participant_addresses"`
	ResetActions  []string `json:"reset_control_actions"`
	Conditions    []struct {
		TerminalReason string `json:"terminal_reason"`
	} `json:"conditions"`
}

func (policy episodePolicy) admitsReason(reason string) bool {
	return reason == episodeInterrupted || slices.ContainsFunc(policy.Conditions, func(condition struct {
		TerminalReason string `json:"terminal_reason"`
	}) bool {
		return condition.TerminalReason == reason
	})
}

type episodeImplementation struct {
	manifest     map[string]any
	participant  string
	decisionMode string
}

type participantEpisodeInstallation struct {
	model           processor.RuntimeModel
	policies        []episodePolicy
	implementations []episodeImplementation
}

func (*participantEpisodeInstallation) participantEpisodeBinding() {
	// Seal installed participant episode bindings to this package.
}

func episodeBindingInvalid() error {
	return fault.New(fault.InvalidInput, "runtime-participant-episode-binding-invalid", nil)
}

// NewParticipantEpisodeBinding admits the compiled model and one implementation
// for each participant that an authored episode policy governs. It starts no work.
//
//nolint:ireturn // The optional installation is sealed at its public boundary.
func NewParticipantEpisodeBinding(model processor.RuntimeModel, implementations []ParticipantEpisodeImplementation) (ParticipantEpisodeBinding, error) {
	owned, err := processor.AdmitRuntimeModel(model)
	if err != nil || len(implementations) > maxEpisodeImplementers {
		return nil, episodeBindingInvalid()
	}
	validator, err := contractOwner()
	if err != nil {
		return nil, err
	}
	installed := &participantEpisodeInstallation{model: owned}
	admitted := make(map[string]episodeImplementation, len(implementations))
	for _, implementation := range implementations {
		item, admitErr := admitEpisodeImplementation(validator, implementation)
		if admitErr != nil {
			return nil, admitErr
		}
		if _, duplicate := admitted[item.participant]; duplicate {
			return nil, episodeBindingInvalid()
		}
		admitted[item.participant] = item
		installed.implementations = append(installed.implementations, item)
	}
	installed.policies, err = compiledEpisodePolicies(owned)
	if err != nil {
		return nil, err
	}
	if err = requireEpisodePolicyOwners(owned, installed.policies, admitted); err != nil {
		return nil, err
	}
	return installed, nil
}

// admitEpisodeImplementation requires a selection that matches its manifest,
// the manifest digest and both episode contracts.
func admitEpisodeImplementation(validator *admission.Validator, implementation ParticipantEpisodeImplementation) (episodeImplementation, error) {
	if admission.CheckFragment(implementation.Selection, admission.ParticipantImplementationSelection) != nil ||
		admission.CheckTransport(implementation.Manifest, snapshotLimits()) != nil {
		return episodeImplementation{}, episodeBindingInvalid()
	}
	raw, err := json.Marshal(implementation.Manifest)
	if err != nil {
		return episodeImplementation{}, episodeBindingInvalid()
	}
	if _, err = validator.Validate("participant-implementation-manifest-v1", raw, snapshotLimits(), nil); err != nil {
		return episodeImplementation{}, episodeBindingInvalid()
	}
	projected, err := admission.ManifestModelProjection(validator, "participant-implementation-manifest-v1", raw)
	if err != nil {
		return episodeImplementation{}, episodeBindingInvalid()
	}
	manifest, err := transportObject(json.RawMessage(projected))
	if err != nil {
		return episodeImplementation{}, episodeBindingInvalid()
	}
	manifestDigest, err := commitmentOf(manifest)
	if err != nil {
		return episodeImplementation{}, episodeBindingInvalid()
	}
	var selection struct {
		Participant string          `json:"participant_address"`
		Identity    json.RawMessage `json:"implementation_identity"`
		Digest      string          `json:"manifest_digest"`
		Contracts   []string        `json:"participant_contract_versions"`
		Mode        string          `json:"selected_decision_surface_mode"`
		Exposure    struct {
			Kinds []string `json:"exposure_policy_kinds"`
		} `json:"exposure_policy"`
	}
	if encodeTo(implementation.Selection.Document(), &selection) != nil {
		return episodeImplementation{}, episodeBindingInvalid()
	}
	var capabilities struct {
		Capabilities struct {
			Contracts []string `json:"supported_participant_contracts"`
			Modes     []string `json:"supported_decision_surface_modes"`
			Exposure  []string `json:"exposure_policy_kinds"`
		} `json:"capabilities"`
	}
	if encodeTo(manifest, &capabilities) != nil {
		return episodeImplementation{}, episodeBindingInvalid()
	}
	identity, err := transportObject(selection.Identity)
	if err != nil || !sameWire(identity, manifest["identity"]) || selection.Digest != manifestDigest ||
		!containsAll(capabilities.Capabilities.Contracts, selection.Contracts) ||
		!slices.Contains(capabilities.Capabilities.Modes, selection.Mode) ||
		!containsAll(capabilities.Capabilities.Exposure, selection.Exposure.Kinds) ||
		!containsAll(selection.Contracts, episodeContracts()) {
		return episodeImplementation{}, episodeBindingInvalid()
	}
	return episodeImplementation{manifest: manifest, participant: selection.Participant, decisionMode: selection.Mode}, nil
}

func containsAll(values, required []string) bool {
	for _, value := range required {
		if !slices.Contains(values, value) {
			return false
		}
	}
	return true
}

func compiledEpisodePolicies(model processor.RuntimeModel) ([]episodePolicy, error) {
	policies := []episodePolicy{}
	for _, resource := range model.View().ParticipantResources {
		if resource.Kind != episodePolicyKind {
			continue
		}
		var policy episodePolicy
		if json.Unmarshal(resource.Payload.JSON(), &policy) != nil {
			return nil, episodeBindingInvalid()
		}
		policy.Address = resource.Address
		policies = append(policies, policy)
	}
	return policies, nil
}

// requireEpisodePolicyOwners requires that each governed participant has one
// policy and one implementation, that the behavior specification names the
// policy and that the decision mode matches the specification.
func requireEpisodePolicyOwners(model processor.RuntimeModel, policies []episodePolicy, implementations map[string]episodeImplementation) error {
	governed := map[string]bool{}
	resources := model.View().ParticipantResources
	for _, policy := range policies {
		var specification struct {
			Policy string `json:"episode_policy_address"`
			Mode   string `json:"behavior_mode"`
		}
		found, err := modelResource(resources, behaviorSpecificationKind, policy.Specification, &specification)
		if err != nil || !found || specification.Policy != policy.Address {
			return episodeBindingInvalid()
		}
		for _, participant := range policy.Participants {
			implementation, selected := implementations[participant]
			if governed[participant] || !selected {
				return episodeBindingInvalid()
			}
			governed[participant] = true
			if specification.Mode != "" && specification.Mode != implementation.decisionMode {
				return episodeBindingInvalid()
			}
		}
	}
	if len(governed) != len(implementations) {
		return episodeBindingInvalid()
	}
	return nil
}

// admitParticipantEpisodeBinding requires the target's episode contracts and
// the runtime and backend compatibility of each implementation.
func admitParticipantEpisodeBinding(target *runtimeTarget, options Options) (*participantEpisodeInstallation, error) {
	specifications := modelSpecifications(options.Participants.OutcomeModel)
	if options.ParticipantEpisodes == nil {
		// An authored episode policy needs its installed binding.
		if specificationsAttachPolicies(specifications) {
			return nil, episodeBindingInvalid()
		}
		return nil, nil //nolint:nilnil // The episode binding is an optional runtime service.
	}
	installed, ok := options.ParticipantEpisodes.(*participantEpisodeInstallation)
	if !ok || installed == nil || target == nil || !componentPresent(target.components.Participant) {
		return nil, episodeBindingInvalid()
	}
	// The binding must use the complete compiled model of the other bindings.
	if model := options.Participants.OutcomeModel; model != nil && installed.model != model {
		return nil, episodeBindingInvalid()
	}
	if err := installed.requireTarget(target); err != nil {
		return nil, err
	}
	return installed, nil
}

// specificationsAttachPolicies reports whether a behavior specification
// attaches an episode policy. An unreadable specification counts as one.
func specificationsAttachPolicies(specifications map[string]processor.Resource) bool {
	for _, specification := range specifications {
		var attached struct {
			Policy string `json:"episode_policy_address"`
		}
		if json.Unmarshal(specification.Payload.JSON(), &attached) != nil || attached.Policy != "" {
			return true
		}
	}
	return false
}

// requireTarget requires the target episode contracts, the participant
// runtime declaration and the compatibility of each implementation.
func (installation *participantEpisodeInstallation) requireTarget(target *runtimeTarget) error {
	manifest, err := transportObject(target.manifest)
	if err != nil {
		return episodeBindingInvalid()
	}
	var declared struct {
		Identity struct {
			Name string `json:"name"`
		} `json:"identity"`
		Contracts    []string `json:"supported_contract_versions"`
		Capabilities struct {
			Participant *struct {
				Name string `json:"name"`
			} `json:"participant_runtime"`
		} `json:"capabilities"`
	}
	if encodeTo(manifest, &declared) != nil || declared.Capabilities.Participant == nil || !containsAll(declared.Contracts, episodeContracts()) {
		return episodeBindingInvalid()
	}
	for _, implementation := range installation.implementations {
		var compatibility struct {
			Compatibility struct {
				Runtimes []string `json:"participant_runtimes"`
				Backends []string `json:"backends"`
			} `json:"compatibility"`
		}
		if encodeTo(implementation.manifest, &compatibility) != nil {
			return episodeBindingInvalid()
		}
		runtimes, backends := compatibility.Compatibility.Runtimes, compatibility.Compatibility.Backends
		if len(runtimes) > 0 && !slices.Contains(runtimes, declared.Capabilities.Participant.Name) ||
			len(backends) > 0 && !slices.Contains(backends, declared.Identity.Name) {
			return episodeBindingInvalid()
		}
	}
	return nil
}

// modelSpecifications indexes the behavior specifications of an optional model.
func modelSpecifications(model processor.RuntimeModel) map[string]processor.Resource {
	specifications := map[string]processor.Resource{}
	if !componentPresent(model) {
		return specifications
	}
	for _, resource := range model.View().ParticipantResources {
		if resource.Kind == behaviorSpecificationKind {
			specifications[resource.Address] = resource
		}
	}
	return specifications
}

// requireEpisodePlanBinding refuses a plan with authored episode policies
// unless the installed episode binding holds the exact plan model.
func (p *runtimeOwner) requireEpisodePlanBinding(model processor.RuntimeModel) error {
	if !componentPresent(model) {
		return invalidCommand()
	}
	governed := slices.ContainsFunc(model.View().ParticipantResources, func(resource processor.Resource) bool {
		return resource.Kind == episodePolicyKind
	})
	if governed && (p.episodes == nil || !sameWire(model.Document(), p.episodes.model.Document())) {
		return fault.New(fault.Conflict, "runtime-participant-episode-binding-unavailable", nil)
	}
	return nil
}

func (installation *participantEpisodeInstallation) policy(participant string) (episodePolicy, bool) {
	for _, policy := range installation.policies {
		if slices.Contains(policy.Participants, participant) {
			return policy, true
		}
	}
	return episodePolicy{}, false
}

// requireRequest checks the authored action and terminal reason bounds before
// a lifecycle effect. An initialization and an ungoverned participant pass.
func (installation *participantEpisodeInstallation) requireRequest(input ParticipantCommandInput) error {
	if installation == nil {
		return nil
	}
	participant, action := participantAddress(input), ""
	switch {
	case input.Reset != nil:
		action = resetAction
	case input.Restart != nil:
		action = restartAction
	}
	policy, governed := installation.policy(participant)
	if !governed {
		return nil
	}
	if action != "" && !slices.Contains(policy.ResetActions, action) {
		return provider.ErrConflict
	}
	if input.Terminate != nil && !policy.admitsReason(input.Terminate.TerminalReason) {
		return provider.ErrConflict
	}
	return nil
}

// requireSnapshot refuses recorded episode history that contradicts an
// installed policy.
func (installation *participantEpisodeInstallation) requireSnapshot(snapshot binding.RuntimeSnapshotV1) error {
	if installation == nil {
		return nil
	}
	document, err := transportObject(snapshot)
	if err != nil {
		return provider.ErrConflict
	}
	histories, _ := document[episodeHistory].(map[string]any)
	for _, policy := range installation.policies {
		for _, participant := range policy.Participants {
			history, _ := histories[participant].([]any)
			if len(episodeHistoryViolations(policy, history)) != 0 {
				return provider.ErrConflict
			}
		}
	}
	return nil
}

// episodeHistoryViolations returns the index of each recorded event whose
// terminal reason or reset action the policy does not admit.
func episodeHistoryViolations(policy episodePolicy, history []any) []int {
	violations := []int{}
	for index, raw := range history {
		event, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if reason, ok := event["terminal_reason"].(string); ok && !policy.admitsReason(reason) {
			violations = append(violations, index)
		}
		action, _ := event["control_action"].(string)
		if (action == resetAction || action == restartAction) && !slices.Contains(policy.ResetActions, action) {
			violations = append(violations, index)
		}
	}
	return violations
}

// verifiedEpisodeResult refuses a composed result whose episode history the
// installed policy does not admit. The predecessor stays the result state.
func (p *runtimeOwner) verifiedEpisodeResult(predecessor binding.RuntimeSnapshotV1, result runtimecontract.ApplyResult, address string) runtimecontract.ApplyResult {
	if !result.Success || p.episodes.requireSnapshot(result.Snapshot) == nil {
		return result
	}
	return unverifiedEpisodeResult(predecessor, address)
}

// unverifiedEpisodeResult is the failed result of a composed operation whose
// returned episode history the installed policy does not admit.
func unverifiedEpisodeResult(predecessor binding.RuntimeSnapshotV1, address string) runtimecontract.ApplyResult {
	return runtimecontract.ApplyResult{Snapshot: predecessor, Diagnostics: []diagnostic.Diagnostic{{Code: episodeResultUnproved, Domain: participantDomain,
		Address: address, Severity: severityError, Message: "Returned episode history violates the installed policy; reconciliation is required."}}}
}

// episodeResultRefusal stops a scheduler pass after a dispatched action
// returned episode history that the installed policy does not admit.
func episodeResultRefusal() error { return fault.New(fault.Conflict, episodeResultFault, nil) }

func isEpisodeResultRefusal(err error) bool {
	failure, known := errors.AsType[*fault.Error](err)
	return known && failure.Code() == episodeResultFault
}

// admitsResets reports whether the installed policies admit each episode
// reset of a coordinated clock reset.
func (installation *participantEpisodeInstallation) admitsResets(requests []runtimecontract.EpisodeResetRequest) bool {
	return !slices.ContainsFunc(requests, func(reset runtimecontract.EpisodeResetRequest) bool {
		return installation.requireRequest(ParticipantCommandInput{Reset: &reset}) != nil
	})
}

// coordinatedEpisodeReset refuses a coordinated clock reset that resets an
// episode that its policy does not admit. A refusal makes no backend call.
func (p *runtimeOwner) coordinatedEpisodeReset(ctx context.Context, coordinator backend.CoordinatedParticipantTimeRuntime,
	participants backend.CoordinatedParticipantResetRuntime, request TimeRequest, requests []runtimecontract.EpisodeResetRequest,
	snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if !p.episodes.admitsResets(requests) {
		return schedulingRefusal(snapshot, episodeResetRefusal, request.Clock), nil
	}
	return coordinator.ResetWithParticipants(ctx, request.Clock, request.Replay, participants, requests, snapshot)
}
