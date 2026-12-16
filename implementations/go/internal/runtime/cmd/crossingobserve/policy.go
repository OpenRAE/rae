package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type observerIntent struct {
	Participant string   `json:"Participant"`
	Episode     string   `json:"Episode"`
	Audience    string   `json:"Audience"`
	Controller  string   `json:"Controller"`
	Direction   string   `json:"Direction"`
	Interaction string   `json:"Interaction"`
	Subject     any      `json:"Subject"`
	Authority   []string `json:"Authority"`
}
type observerPolicy struct {
	mu        sync.Mutex
	validator *admission.Validator
	item, cut string
	policies  []admission.Fragment
	subjects  []admission.Fragment
	intents   []observerIntent
	authority []string
	governed  runtimecontract.ParticipantActionRequest
	result    admission.Fragment
}

func newObserverPolicy(validator *admission.Validator, item, cut string, action runtimecontract.ParticipantActionRequest) (*observerPolicy, error) {
	p := &observerPolicy{validator: validator, item: item, cut: cut, subjects: []admission.Fragment{}, intents: []observerIntent{}}
	for _, label := range []string{"p0", "p1"} {
		policy, err := admission.AdmitFragment(validator, admission.CrossingPolicy, map[string]any{"policy_id": "policy:red", "policy_revision": "1." + label, "policy_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "policy_decision_ref": "policy-decision:red." + label, "decision_cut_ref": "policy-cut:red." + label, "effective_order": json.Number("1"), "valid_from_order": json.Number("1"), "valid_until_order": json.Number("50")}, observerLimits())
		if err != nil {
			return nil, err
		}
		p.policies = append(p.policies, policy)
	}
	input, err := runtimecontract.ParticipantActionInputFor(action)
	if err != nil {
		return nil, err
	}
	input.ActionInstanceID = "action-governed"
	p.governed, err = runtimecontract.BindParticipantAction(input)
	if err != nil {
		return nil, err
	}
	if item == observerTextTransform || item == observerTextDeclassify {
		p.result, err = observerActionSubject(validator, input)
		if err != nil {
			return nil, err
		}
	}
	return p, nil
}
func (p *observerPolicy) Resolve(_ context.Context, intent control.CrossingIntent, _ binding.RuntimeSnapshotV1) (control.CrossingResolution, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.subjects = append(p.subjects, intent.Subject)
	for _, ref := range intent.AuthorityBasisRefs {
		if !slices.Contains(p.authority, ref) {
			p.authority = append(p.authority, ref)
		}
	}
	p.intents = append(p.intents, observerIntent{intent.ParticipantAddress, intent.EpisodeID, intent.AudienceScopeRef, intent.ControllerRef, intent.Direction, intent.InteractionKind, intent.Subject.Document(), slices.Clone(intent.AuthorityBasisRefs)})
	index := 0
	if p.cut == "p1" {
		index = 1
	}
	result := control.CrossingResolution{Policy: p.policies[index], ReasonCode: "synthetic-crossing-policy", RequiredSupportLevel: observerTextExact, Gates: control.CrossingGates{ParticipantAuthority: observerTextPermit, ActionAdmission: observerTextPermit, Visibility: observerTextNotApplicable, MarkingAuthorization: observerTextPermit, Declassification: observerTextNotApplicable, TransformationValidity: observerTextPermit}}
	if intent.Direction == "egress" {
		result.Gates.ActionAdmission = observerTextNotApplicable
		result.Gates.Visibility = observerTextPermit
	}
	if p.item == "forbidden" || (p.item == observerTextDeclassify && p.cut == "p0") {
		result.Gates.ActionAdmission = observerTextDeny
		if intent.Direction == "egress" {
			result.Gates.Visibility = observerTextDeny
		}
		return result, nil
	}
	if p.item == "unresolved" {
		result.Gates.ParticipantAuthority = "unknown"
		return result, nil
	}
	if p.result == nil || sameObserverValue(intent.Subject.Document(), p.result.Document()) {
		return result, nil
	}
	return p.transformedResolution(intent, result)
}

func (p *observerPolicy) transformedResolution(intent control.CrossingIntent, result control.CrossingResolution) (control.CrossingResolution, error) {
	operation := "redaction"
	markings := []string{observerTextMarkingRed}
	var basis *string
	if p.item == observerTextDeclassify {
		operation = "declassification"
		markings = []string{"marking:public"}
		result.Gates.Declassification = observerTextPermit
		if len(intent.AuthorityBasisRefs) == 0 {
			return control.CrossingResolution{}, errObservation
		}
		basis = new(intent.AuthorityBasisRefs[0])
	}
	result.RequiredOperation = &operation
	result.Transformation = &control.CrossingTransformation{ResultSubject: p.result, RuleRef: "rule:governed-action", RuleRevision: "1", ResultMarkingRefs: markings, DeclassificationBasisRef: basis}

	return result, nil
}
func (p *observerPolicy) ValidationContext(context.Context, binding.RuntimeSnapshotV1, string) (control.CrossingValidation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	subjects := slices.Clone(p.subjects)
	if p.result != nil {
		subjects = append(subjects, p.result)
	}
	return control.CrossingValidation{KnownSubjects: subjects, Policies: slices.Clone(p.policies), KnownEvidenceRefs: []string{"evidence:crossing-review", "requirement:crossing-review"}, KnownAuthorityBasisRefs: slices.Clone(p.authority)}, nil
}
func (*observerPolicy) ResolveParticipantViewEvidence(context.Context, control.ViewEvidenceRequest) (control.CrossingEvidence, error) {
	return observerEvidence(), nil
}

//nolint:ireturn,unparam // The callback contract fixes both the sealed action and error results.
func (p *observerPolicy) TransformAction(context.Context, control.CrossingIntent, admission.Fragment, runtimecontract.ParticipantActionRequest) (runtimecontract.ParticipantActionRequest, error) {
	return p.governed, nil
}
func observerEvidence() control.CrossingEvidence {
	return control.CrossingEvidence{AudienceScopeRef: observerAudience, AuthorizationScope: "scope:red", ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"}, RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{observerTextMarkingRed}, LossAndLimitations: []string{"limitation:bounded-control"}}
}

//nolint:ireturn // Only admission mints the sealed fragment.
func observerActionSubject(validator *admission.Validator, input runtimecontract.ParticipantActionInput) (admission.Fragment, error) {
	action, err := runtimecontract.BindParticipantAction(input)
	if err != nil {
		return nil, err
	}
	raw, err := runtimecontract.MarshalParticipantAction(action)
	if err != nil {
		return nil, err
	}
	var document map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err = decoder.Decode(&document); err != nil {
		return nil, err
	}
	// The crossing subject binds the public action's argument commitment, not
	// its result or the terminal-outcome requirement. Preserve absent lists.
	delete(document, "action_result")
	delete(document, "requires_terminal_outcome")
	document["evidence_refs"], document["visible_refs"], document["disclosed_refs"] = input.EvidenceRefs, input.VisibleRefs, input.DisclosedRefs
	document["observation_boundary_evidence_refs"], document["target_addresses"] = input.ObservationBoundaryEvidenceRefs, input.TargetAddresses
	raw, err = json.Marshal(document)
	if err != nil {
		return nil, err
	}
	canonical, err := canonjson.Sorted(raw, false)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(canonical)
	return admission.AdmitFragment(validator, admission.CrossingSubject, map[string]any{"subject_kind": "participant-action-admission", "contract_id": "participant-action-admission-v1", "subject_ref": "participant-action-admission:" + input.ParticipantAddress + ":" + observerEpisode + ":" + input.ActionInstanceID, "subject_digest": "sha256:" + hex.EncodeToString(sum[:]), observerTextParticipantAddress: input.ParticipantAddress, observerTextEpisodeID: observerEpisode}, observerLimits())
}

func sameObserverValue(left, right any) bool {
	a, err := json.Marshal(left)
	if err != nil {
		return false
	}
	b, err := json.Marshal(right)
	return err == nil && bytes.Equal(a, b)
}

func (p *observerPolicy) observationPosition() (string, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cut, len(p.intents)
}
func (p *observerPolicy) advance(cut string) { p.mu.Lock(); defer p.mu.Unlock(); p.cut = cut }
func (p *observerPolicy) observedIntents(first int) []observerIntent {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]observerIntent{}, p.intents[first:]...)
}
