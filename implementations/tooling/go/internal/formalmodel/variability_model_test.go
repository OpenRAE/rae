package formalmodel

import (
	"errors"
)

// This file is the bounded model of IFC-01 to IFC-07. See
// specs/formal/participant-semantics/ifc-profile-variability.md.
//
// The encoding fragment has independent obligations with one token each.
// Coverage, grants, and guarantees are trusted inputs.

var (
	errExpression  = errors.New("the profile cannot express the requirement")
	errSupport     = errors.New("the realization does not support the requirement")
	errReleaseAuth = errors.New("the grant does not cover the exact obligation, sink, and cut")
)

type flowRequirement struct{ confidentiality, integrity, coverage, guarantees set }

type obligationPair struct{ owner, token string }

type flowEncoding struct {
	profile                    flowProfile
	confidentiality, integrity []obligationPair
	digest                     string
}

type profilePin struct{ id, revision, digest string }

func (e flowEncoding) pin() profilePin { return profilePin{e.profile.id, e.profile.revision, e.digest} }

type flowSupport struct {
	pin                  profilePin
	configuration        string
	coverage, guarantees set
	unresolved           bool
}

// expresses needs one different known token for each required obligation.
func expresses(required set, pairs []obligationPair, universe set, reserved string) bool {
	tokens := map[string]string{}
	for _, item := range pairs {
		tokens[item.owner] = item.token
	}
	targets := set{}
	for owner := range required {
		token, found := tokens[owner]
		if !found || !universe[token] || token == reserved {
			return false
		}
		targets[token] = true
	}
	return len(tokens) == len(pairs) && len(targets) == len(required)
}

func (r flowRequirement) admit(encoding flowEncoding, support flowSupport) error {
	profile := encoding.profile
	if !expresses(r.confidentiality, encoding.confidentiality, profile.confidentiality, unresolvedConfidentiality) ||
		!expresses(r.integrity, encoding.integrity, profile.integrity, unresolvedIntegrity) {
		return errExpression
	}
	supported := !support.unresolved && support.pin == encoding.pin() && support.configuration != "" &&
		r.coverage.within(support.coverage) && r.guarantees.within(support.guarantees)
	if !supported {
		return errSupport
	}
	return nil
}

// observe compares an execution with the admitted support, not with the floor
// that the author asked for.
func (s flowSupport) observe(actual flowSupport) string {
	if actual.unresolved || actual.pin != s.pin || actual.configuration != s.configuration {
		return "unsupported"
	}
	if !s.coverage.within(actual.coverage) || !s.guarantees.within(actual.guarantees) {
		return "weakened"
	}
	return "resolved"
}

type releaseGrant struct {
	authority                  string
	confidentiality, integrity set
	sink, cut, source          string
	profile, revision          string
}

// release needs a grant that covers each discharged obligation.
func (g releaseGrant) release(profile flowProfile, value flowValue, request rewrite) (flowValue, error) {
	covers := g.sink == request.sink && g.cut == request.cut && g.source == value.ref &&
		g.profile == profile.id && g.revision == profile.revision &&
		request.removedConfidentiality.within(g.confidentiality) && request.removedIntegrity.within(g.integrity)
	if !covers {
		return flowValue{}, errReleaseAuth
	}
	request.authority = g.authority
	return profile.rewriteCoordinate(value, request)
}
