package control

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type injectControlSpec struct {
	PolicyRevision    string   `json:"policy_revision"`
	Transition        string   `json:"permitted_transition_address"`
	Controller        string   `json:"controller_address"`
	ScopeAddresses    []string `json:"authority_scope_addresses"`
	EvidenceRefs      []string `json:"evidence_refs"`
	EvidenceAddresses []string `json:"evidence_addresses"`
}

type deliveryControlDetail struct {
	Disposition    string   `json:"disposition"`
	Kind           string   `json:"kind"`
	Transition     string   `json:"permitted_transition_ref"`
	Controller     string   `json:"controller_ref"`
	Revision       int64    `json:"occurrence_revision"`
	StateRevision  int64    `json:"resulting_state_revision"`
	EffectiveOrder int64    `json:"effective_order"`
	From           int64    `json:"valid_from_order"`
	Until          int64    `json:"valid_until_order"`
	Authority      []string `json:"authority_basis_refs"`
	Scopes         []string `json:"controlled_scope_refs"`
}

func deliveryControlOccurrence(snapshot binding.RuntimeSnapshotV1, application binding.ParticipantInjectApplicationV1) (binding.ParticipantControlOccurrenceV2, json.RawMessage, error) {
	var reference struct {
		EventID  string `json:"event_id"`
		Revision int64  `json:"occurrence_revision"`
		Digest   string `json:"digest"`
	}
	raw, _ := application.Control.Value()
	participant, _ := application.ParticipantAddress.Value()
	episode, _ := application.EpisodeId.Value()
	if json.Unmarshal(raw, &reference) != nil || !validReference(reference.EventID) {
		return binding.ParticipantControlOccurrenceV2{}, nil, provider.ErrConflict
	}
	histories, _ := snapshot.ParticipantControlHistory.Value()
	for _, item := range histories[participant] {
		var event binding.ParticipantControlOccurrenceV2
		if json.Unmarshal(item, &event) != nil {
			return binding.ParticipantControlOccurrenceV2{}, nil, invalidCommand()
		}
		id, _ := event.EventId.Value()
		if id != reference.EventID {
			continue
		}
		owner, _ := event.ParticipantAddress.Value()
		episodeID, _ := event.EpisodeId.Value()
		version, _ := event.SchemaVersion.Value()
		detail, _ := event.Occurrence.Value()
		var claim deliveryControlDetail
		checksum, err := commitmentOf(item)
		if err != nil || checksum != reference.Digest || owner != participant || episodeID != episode || version != controlOccurrenceV2 ||
			json.Unmarshal(detail, &claim) != nil || claim.Disposition != stateAccepted || claim.Revision != reference.Revision {
			return binding.ParticipantControlOccurrenceV2{}, nil, provider.ErrConflict
		}
		return event, item, nil
	}
	return binding.ParticipantControlOccurrenceV2{}, nil, provider.ErrConflict
}

// suppliedControlCut is the live cut of a delivery tool action. The
// originating control is checked against it, as Python
// require_delivery_control(live_cut=..., request_ref=...) does.
type suppliedControlCut struct {
	cut        LiveCut
	requestRef string
}

func (p *runtimeOwner) requireDeliveryControl(ctx context.Context, identity Identity, snapshot binding.RuntimeSnapshotV1,
	application binding.ParticipantInjectApplicationV1, delivery injectDeliverySpec, order int64, supplied *suppliedControlCut) error {
	configured := delivery.Control
	if p.mixed == nil || p.mixed.model != p.delivery.model || configured == nil ||
		!participantControllerAllowed(identity, delivery.Participant, configured.Controller) {
		return fault.New(fault.Authorization, "runtime-participant-controller-forbidden", nil)
	}
	event, raw, err := deliveryControlOccurrence(snapshot, application)
	if err != nil {
		return err
	}
	episode, _ := event.EpisodeId.Value()
	archived, err := p.archivedEpisodePolicies(ctx, delivery.Participant)
	if err != nil || archived[episode] == nil {
		return provider.ErrConflict
	}
	spec, found, err := p.reusableControlSpecification(delivery.Participant)
	if err != nil || !found || spec.Address != delivery.Specification {
		return provider.ErrConflict
	}
	currentPolicy, policy, err := p.compiledControlPolicy(spec, episode)
	if err != nil || !sameCarrier(currentPolicy.Document(), archived[episode].Document()) || policy.Revision != configured.PolicyRevision {
		return provider.ErrConflict
	}
	detail, evidence, err := checkedDeliveryControlDetail(event, delivery.Kind, configured)
	if err != nil {
		return err
	}
	current, err := p.deliveryControlState(ctx, snapshot, spec, policy, deliveryControlHistory{
		participant: delivery.Participant, episode: episode, revision: detail.StateRevision, selected: raw, archived: archived,
	})
	if err != nil {
		return err
	}
	if !controlWindowContains(detail, current, order) {
		return provider.ErrConflict
	}
	cut, key, err := p.deliveryControlCut(ctx, snapshot, archived[episode], application, supplied)
	if err != nil || cut.RequestRef != key || cut.EffectiveOrder != order || !cutCoversControl(cut, detail, current, evidence) {
		return provider.ErrConflict
	}
	return nil
}

// deliveryControlCut returns the supplied live cut and its request reference,
// or resolves the cut of the application.
func (p *runtimeOwner) deliveryControlCut(ctx context.Context, snapshot binding.RuntimeSnapshotV1, policy admission.Fragment,
	application binding.ParticipantInjectApplicationV1, supplied *suppliedControlCut) (LiveCut, string, error) {
	if supplied != nil {
		return supplied.cut, supplied.requestRef, nil
	}
	key, _ := application.RequestKey.Value()
	cut, err := p.resolveDeliveryControlCut(ctx, snapshot, policy, application)
	return cut, key, err
}

// controlWindowContains reports whether the order falls in the effective
// window of the control and of the active controller state.
func controlWindowContains(detail deliveryControlDetail, current controllerState, order int64) bool {
	return order >= detail.EffectiveOrder && order >= detail.From && order <= detail.Until && order >= current.From && order <= current.Until && current.Status == stateActive
}

// cutCoversControl reports whether the live cut holds the authority, scopes
// and evidence of the control and the authority of the current state.
func cutCoversControl(cut LiveCut, detail deliveryControlDetail, current controllerState, evidence []string) bool {
	return containsReferences(cut.ActiveAuthorityBasisRefs, detail.Authority) &&
		containsReferences(cut.ActiveAuthorityBasisRefs, preferredReferences(current.AuthorityAddresses, current.AuthorityRefs)) &&
		containsReferences(cut.AuthorizedScopeRefs, detail.Scopes) && containsReferences(cut.EvidenceRefs, evidence)
}

func checkedDeliveryControlDetail(event binding.ParticipantControlOccurrenceV2, kind string, configured *injectControlSpec) (deliveryControlDetail, []string, error) {
	var detail deliveryControlDetail
	message, _ := event.Occurrence.Value()
	if json.Unmarshal(message, &detail) != nil || detail.Kind != kind || detail.Controller != configured.Controller || detail.Transition != configured.Transition {
		return detail, nil, provider.ErrConflict
	}
	evidence := preferredReferences(configured.EvidenceAddresses, configured.EvidenceRefs)
	retainedEvidence, _ := event.EvidenceRefs.Value()
	if !containsReferences(detail.Scopes, configured.ScopeAddresses) || !containsReferences(retainedEvidence, evidence) {
		return detail, nil, provider.ErrConflict
	}
	return detail, evidence, nil
}

type deliveryControlHistory struct {
	participant, episode string
	revision             int64
	selected             json.RawMessage
	archived             map[string]admission.Fragment
}

func (p *runtimeOwner) deliveryControlState(ctx context.Context, snapshot binding.RuntimeSnapshotV1,
	spec controlSpecification, policy controlPolicy, control deliveryControlHistory) (controllerState, error) {
	streams, _ := snapshot.ParticipantControlHistory.Value()
	history := streams[control.participant]
	rows, err := readControlHistory(control.participant, history)
	if err != nil {
		return controllerState{}, err
	}
	if historyErr := p.verifyDeliveryHistory(ctx, history, control.selected, control.archived); historyErr != nil {
		return controllerState{}, historyErr
	}
	live, err := foldControlEpisode(policy, control.episode, rows)
	if err != nil || live.Revision != control.revision {
		return controllerState{}, provider.ErrConflict
	}
	index := slices.IndexFunc(spec.States, func(state controllerState) bool { return state.Address == live.State })
	if index < 0 {
		return controllerState{}, provider.ErrConflict
	}
	return spec.States[index], nil
}

func (p *runtimeOwner) verifyDeliveryHistory(ctx context.Context, history []json.RawMessage, selected []byte, archived map[string]admission.Fragment) error {
	policies, err := controlPolicyDocuments(archived)
	if err != nil {
		return err
	}
	_, err = boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(context.Context) (struct{}, error) {
		cut := controlHistoryAdmission{policies: policies}
		for _, event := range history {
			cut.records = append(cut.records, event)
		}
		if componentPresent(p.controlContext) {
			cut.declarations, cut.targets = p.controlContext.ControlDeclarations(), p.controlContext.ControlTargets()
			if trusted, ok := p.controlContext.(admission.ControlOccurrenceHistoryContext); ok {
				cut.available = trusted.ControlAvailableTargets()
			}
		}
		for _, fragment := range p.mixed.legacy {
			var declaration admission.ControlDeclaration
			if encodeErr := encodeTo(fragment.Document(), &declaration); encodeErr != nil {
				return struct{}{}, encodeErr
			}
			cut.declarations = append(cut.declarations, declaration)
		}
		_, validateErr := p.validator.Validate("participant-control-occurrence-v2", selected, snapshotLimits(), cut)
		return struct{}{}, validateErr
	})
	return err
}

func (p *runtimeOwner) resolveDeliveryControlCut(ctx context.Context, snapshot binding.RuntimeSnapshotV1,
	policy admission.Fragment, application binding.ParticipantInjectApplicationV1) (LiveCut, error) {
	resolver, ok := p.mixed.resolver.(DeliveryCutResolver)
	if !ok || !componentPresent(resolver) {
		return LiveCut{}, provider.ErrConflict
	}
	cut, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (LiveCut, error) {
		var detached binding.ParticipantInjectApplicationV1
		if err := encodeTo(application, &detached); err != nil {
			return LiveCut{}, err
		}
		before, err := isolatedSnapshot(snapshot)
		if err != nil {
			return LiveCut{}, err
		}
		return resolver.ResolveDeliveryCut(ctx, policy, detached, before)
	})
	if err != nil || !validLiveControlCut(cut) {
		return LiveCut{}, provider.ErrConflict
	}
	return cut, nil
}
