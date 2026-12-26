package formalmodel

import (
	"errors"
	"maps"
	"slices"
)

// This file is the bounded model of the SEM-233 revision 1 label algebra. See
// specs/formal/participant-semantics/adversarial-flow-control.md.

const (
	declassify = "declassification"
	endorse    = "endorsement"

	unresolvedConfidentiality = "conf:deny-unresolved"
	unresolvedIntegrity       = "int:deny-unresolved"
)

var (
	errProfileCoordinates = errors.New("profile coordinates are missing or do not match")
	errOpenUniverse       = errors.New("a profile universe must contain its deny-unresolved obligation")
	errUnknownObligation  = errors.New("obligation outside the closed profile universe")
	errUnresolvedSource   = errors.New("an unresolved source label cannot change")
	errFreshResult        = errors.New("a rewrite requires a fresh result identity")
	errRewriteCoordinates = errors.New("a rewrite requires exact authority, sink, and cut references")
	errWrongCoordinate    = errors.New("the operation cannot rewrite that coordinate")
	errAbsentObligation   = errors.New("the rewrite names an absent obligation")
	errNotRewriting       = errors.New("the operation cannot rewrite flow coordinates")
)

type flowLabel struct {
	profile, revision          string
	confidentiality, integrity set
}

func (l flowLabel) equal(other flowLabel) bool {
	return l.profile == other.profile && l.revision == other.revision &&
		l.confidentiality.equal(other.confidentiality) && l.integrity.equal(other.integrity)
}

func (l flowLabel) within(other flowLabel) (bool, error) {
	if l.profile != other.profile || l.revision != other.revision {
		return false, errProfileCoordinates
	}
	return l.confidentiality.within(other.confidentiality) && l.integrity.within(other.integrity), nil
}

type flowProfile struct {
	id, revision, authority    string
	confidentiality, integrity set
}

func newFlowProfile(profile flowProfile) (flowProfile, error) {
	if profile.id == "" || profile.revision == "" || profile.authority == "" {
		return flowProfile{}, errProfileCoordinates
	}
	if !profile.confidentiality[unresolvedConfidentiality] || !profile.integrity[unresolvedIntegrity] {
		return flowProfile{}, errOpenUniverse
	}
	return profile, nil
}

func (p flowProfile) label(confidentiality, integrity set) (flowLabel, error) {
	if !confidentiality.within(p.confidentiality) || !integrity.within(p.integrity) {
		return flowLabel{}, errUnknownObligation
	}
	return flowLabel{p.id, p.revision, confidentiality.union(), integrity.union()}, nil
}

// top is also the label of an unresolved value.
func (p flowProfile) top() flowLabel {
	return flowLabel{p.id, p.revision, p.confidentiality.union(), p.integrity.union()}
}

func (p flowProfile) admits(label flowLabel) error {
	if label.profile != p.id || label.revision != p.revision {
		return errProfileCoordinates
	}
	if !label.confidentiality.within(p.confidentiality) || !label.integrity.within(p.integrity) {
		return errUnknownObligation
	}
	return nil
}

func (p flowProfile) join(labels ...flowLabel) (flowLabel, error) {
	joined := flowLabel{p.id, p.revision, set{}, set{}}
	for _, label := range labels {
		if err := p.admits(label); err != nil {
			return flowLabel{}, err
		}
		maps.Copy(joined.confidentiality, label.confidentiality)
		maps.Copy(joined.integrity, label.integrity)
	}
	return joined, nil
}

type rewrite struct {
	operation, source, result                 string
	profile, revision, policy, policyRevision string
	removedConfidentiality, removedIntegrity  set
	authority, sink, cut                      string
}

// place gives the participant, episode, policy, and cut of a value.
type place struct {
	participant, episode, policy, policyRevision, cut string
}

type flowValue struct {
	place

	ref                   string
	label                 flowLabel
	provenance, influence set
	// supported is false when the label is not resolved.
	supported bool
	rewrites  []rewrite
}

func (v flowValue) withoutLabel() flowValue {
	v.label, v.supported = flowLabel{}, false
	return v
}

// derive carries each label, source, influence, and rewrite of its inputs.
func (p flowProfile) derive(result string, at place, inputs ...flowValue) (flowValue, error) {
	derived := flowValue{ref: result, place: at, provenance: set{}, influence: set{}, supported: len(inputs) > 0}
	labels := make([]flowLabel, 0, len(inputs))
	for _, input := range inputs {
		derived.supported = derived.supported && input.supported
		labels = append(labels, input.label)
		derived.provenance = derived.provenance.union(input.provenance, refs("derived-from:"+input.ref))
		derived.influence = derived.influence.union(input.influence, refs("possible-influence:"+input.ref))
		derived.rewrites = append(derived.rewrites, input.rewrites...)
	}
	if !derived.supported {
		derived.label = p.top()
		derived.provenance["provenance:unresolved-label"] = true
		derived.influence["influence:unresolved-label"] = true
		return derived, nil
	}
	var err error
	derived.label, err = p.join(labels...)
	return derived, err
}

// change applies the coordinate limits of one rewrite operation.
func (r rewrite) change(label flowLabel) (flowLabel, error) {
	removed, foreign, current := r.removedConfidentiality, r.removedIntegrity, label.confidentiality
	switch r.operation {
	case declassify:
	case endorse:
		removed, foreign, current = foreign, removed, label.integrity
	default:
		return flowLabel{}, errNotRewriting
	}
	if len(foreign) > 0 {
		return flowLabel{}, errWrongCoordinate
	}
	if !removed.within(current) {
		return flowLabel{}, errAbsentObligation
	}
	if r.operation == declassify {
		label.confidentiality = current.minus(removed)
	} else {
		label.integrity = current.minus(removed)
	}
	return label, nil
}

// rewriteCoordinate gives a new value. The request supplies the operation, the
// result, the removed obligations, the authority, the sink, and the cut.
func (p flowProfile) rewriteCoordinate(source flowValue, request rewrite) (flowValue, error) {
	if !source.supported {
		return flowValue{}, errUnresolvedSource
	}
	if err := p.admits(source.label); err != nil {
		return flowValue{}, err
	}
	if request.result == "" || request.result == source.ref {
		return flowValue{}, errFreshResult
	}
	if request.authority == "" || request.sink == "" || request.cut == "" {
		return flowValue{}, errRewriteCoordinates
	}
	label, err := request.change(source.label)
	if err != nil {
		return flowValue{}, err
	}
	request.source, request.profile, request.revision = source.ref, p.id, p.revision
	request.policy, request.policyRevision = source.policy, source.policyRevision
	result := source
	result.ref, result.label, result.cut = request.result, label, request.cut
	result.provenance = source.provenance.union(refs(source.ref, "rewrite:"+request.operation+":"+request.authority))
	result.rewrites = append(slices.Clone(source.rewrites), request)
	return result, nil
}

type sinkPolicy struct {
	sink, destination          string
	profile, revision          string
	policy, policyRevision     string
	cut                        string
	confidentiality, integrity set
}

// flowGates are the independent gates at the final sink.
type flowGates struct {
	authenticated, authorized, admitted, capable, crossed, fresh bool
}

func openGates() flowGates { return flowGates{true, true, true, true, true, true} }

func (g flowGates) allow() bool { return g == openGates() }

func (s sinkPolicy) bindsRewrite(item rewrite) bool {
	return item.profile == s.profile && item.revision == s.revision && item.policy == s.policy &&
		item.policyRevision == s.policyRevision && item.sink == s.sink && item.cut == s.cut
}

func (s sinkPolicy) binds(profile flowProfile, value flowValue) bool {
	return s.profile == profile.id && s.revision == profile.revision && s.policy == value.policy &&
		s.policyRevision == value.policyRevision && s.cut == value.cut &&
		s.confidentiality.within(profile.confidentiality) && s.integrity.within(profile.integrity) &&
		!slices.ContainsFunc(value.rewrites, func(item rewrite) bool { return !s.bindsRewrite(item) })
}

func (p flowProfile) mayFlow(value flowValue, sink sinkPolicy, gates flowGates) bool {
	complete := value.supported && len(value.provenance) > 0 && len(value.influence) > 0
	if !complete || p.admits(value.label) != nil || !sink.binds(p, value) {
		return false
	}
	return value.label.confidentiality.within(sink.confidentiality) &&
		value.label.integrity.within(sink.integrity) && gates.allow()
}
