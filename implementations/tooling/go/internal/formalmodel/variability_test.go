package formalmodel

import (
	"testing"
)

func ownerProfile() flowProfile {
	return flowProfile{
		id: "example-owner-ifc", revision: "rev1", authority: "ifc-profile-variability/rev1",
		confidentiality: refs("conf:A", "conf:B", unresolvedConfidentiality),
		integrity:       refs("int:A", "int:B", unresolvedIntegrity),
	}
}

func ownerEncoding() flowEncoding {
	return flowEncoding{
		ownerProfile(), []obligationPair{{"A", "conf:A"}, {"B", "conf:B"}}, []obligationPair{{"A", "int:A"}, {"B", "int:B"}},
		"digest:synthetic-owner-publication",
	}
}

func ownerRequirement() flowRequirement {
	return flowRequirement{
		refs("A", "B"), refs("A", "B"), refs("source:A", "source:B", "flow:memory", "sink:action"),
		refs("explicit-boundary-flow"),
	}
}

func ownerSupport() flowSupport {
	required := ownerRequirement()
	return flowSupport{
		pin: ownerEncoding().pin(), configuration: "configuration:1", coverage: required.coverage, guarantees: required.guarantees,
	}
}

func ownerPlace(participant, episode string) place {
	return place{participant, episode, "policy:1", "rev1", "cut:1"}
}

func combinedValue() flowValue {
	owned := func(owner string) flowValue {
		return flowValue{
			ref: "value:" + owner, label: must(ownerProfile().label(refs("conf:"+owner), refs("int:"+owner))),
			provenance: refs("source:" + owner), influence: refs("writer:" + owner),
			place: ownerPlace("participant:1", "episode:1"), supported: true,
		}
	}
	return must(ownerProfile().derive("summary:AB", ownerPlace("participant:1", "episode:1"), owned("A"), owned("B")))
}

func ownerSink(confidentiality, integrity set) sinkPolicy {
	return sinkPolicy{
		"sink:action", "destination:1", ownerProfile().id, "rev1", "policy:1", "rev1", "cut:1", confidentiality, integrity,
	}
}

func grantA() releaseGrant {
	return releaseGrant{
		"authority:A", refs("conf:A"), refs("int:A"), "sink:action", "cut:1", "summary:AB", ownerProfile().id, "rev1",
	}
}

func releaseRequest(operation string, confidentiality, integrity set) rewrite {
	return rewrite{
		operation: operation, result: "released", removedConfidentiality: confidentiality, removedIntegrity: integrity,
		sink: "sink:action", cut: "cut:1",
	}
}

func TestEncodingNeedsEvidenceForEachCoverage(t *testing.T) {
	check(t, ownerRequirement().admit(ownerEncoding(), ownerSupport()) == nil, "complete support is admitted")
	for missing := range ownerRequirement().coverage {
		support := ownerSupport()
		support.coverage = support.coverage.minus(refs(missing))
		refused(t, ownerRequirement().admit(ownerEncoding(), support), errSupport, "missing "+missing)
	}
	unresolved, bare := ownerSupport(), ownerSupport()
	unresolved.unresolved, bare.guarantees = true, nil
	refused(t, ownerRequirement().admit(ownerEncoding(), unresolved), errSupport, "unresolved support")
	refused(t, ownerRequirement().admit(ownerEncoding(), bare), errSupport, "no guarantees")
}

func TestObligationsCannotCollapse(t *testing.T) {
	for prefix, reserved := range map[string]string{"conf": unresolvedConfidentiality, "int": unresolvedIntegrity} {
		first, second := prefix+":A", prefix+":B"
		for name, pairs := range map[string][]obligationPair{
			"collapsed":  {{"A", first}, {"B", first}},
			"missing":    {{"A", first}},
			"unknown":    {{"A", first}, {"B", prefix + ":C"}},
			"unresolved": {{"A", first}, {"B", reserved}},
			"duplicate":  {{"A", first}, {"A", second}, {"B", second}},
		} {
			encoding := ownerEncoding()
			if prefix == "conf" {
				encoding.confidentiality = pairs
			} else {
				encoding.integrity = pairs
			}
			refused(t, ownerRequirement().admit(encoding, ownerSupport()), errExpression, name+" "+prefix)
		}
	}
}

func TestWeakeningIsRelativeToTheAdmittedSupport(t *testing.T) {
	stronger, weaker := ownerSupport(), ownerSupport()
	stronger.guarantees = stronger.guarantees.union(refs("extra-instrumentation"))
	weaker.coverage = weaker.coverage.minus(refs("flow:memory"))
	same(t, ownerSupport().observe(ownerSupport()), "resolved", "equal execution")
	same(t, stronger.observe(ownerSupport()), "weakened", "lost admitted guarantee")
	same(t, ownerSupport().observe(weaker), "weakened", "lost coverage")
	exact := ownerRequirement()
	exact.guarantees = stronger.guarantees
	refused(t, exact.admit(ownerEncoding(), ownerSupport()), errSupport, "missing exact guarantee")
}

func TestChangedBindingNeedsANewAdmission(t *testing.T) {
	for _, change := range []func(*flowSupport){
		func(s *flowSupport) { s.pin.id = "another-profile" }, func(s *flowSupport) { s.pin.digest = "digest:other" },
		func(s *flowSupport) { s.configuration = "configuration:2" }, func(s *flowSupport) { s.unresolved = true },
	} {
		changed := ownerSupport()
		change(&changed)
		same(t, ownerSupport().observe(changed), "unsupported", "changed binding")
	}
	other := ownerSupport()
	other.pin.revision = "rev2"
	refused(t, ownerRequirement().admit(ownerEncoding(), other), errSupport, "other profile revision")
}

func TestCombinedValueNeedsEachOwner(t *testing.T) {
	for _, item := range []struct {
		satisfied set
		want      bool
	}{{refs("conf:A"), false}, {refs("conf:A", "conf:B"), true}, {refs("conf:B"), false}} {
		sink := ownerSink(item.satisfied, refs("int:A", "int:B"))
		same(t, ownerProfile().mayFlow(combinedValue(), sink, openGates()), item.want, "permitted reader")
	}
}

func TestReleaseKeepsTheOtherOwner(t *testing.T) {
	profile, value := ownerProfile(), combinedValue()
	released := must(grantA().release(profile, value, releaseRequest(declassify, refs("conf:A"), nil)))
	check(t, released.label.equal(must(profile.label(refs("conf:B"), refs("int:A", "int:B")))), "released label")
	endorsed := must(grantA().release(profile, value, releaseRequest(endorse, nil, refs("int:A"))))
	check(t, endorsed.label.equal(must(profile.label(refs("conf:A", "conf:B"), refs("int:B")))), "endorsed label")
	for _, result := range []flowValue{released, endorsed} {
		check(t, result.influence.equal(value.influence), "a release keeps the influences")
		check(t, value.provenance.within(result.provenance), "a release keeps the sources")
	}
	check(t, value.label.equal(combinedValue().label), "the source keeps its label")
	check(t, profile.mayFlow(released, ownerSink(refs("conf:B"), refs("int:A", "int:B")), openGates()), "released value flows")
	check(t, profile.mayFlow(endorsed, ownerSink(refs("conf:A", "conf:B"), refs("int:B")), openGates()), "endorsed value flows")
	check(t, !profile.mayFlow(endorsed, ownerSink(refs("conf:A", "conf:B"), nil), openGates()), "the other influence stays")
}

func TestReleaseGrantIsExact(t *testing.T) {
	discharge := releaseRequest(declassify, refs("conf:A"), nil)
	for _, change := range []func(*releaseGrant, *flowValue, *flowProfile, *rewrite){
		func(_ *releaseGrant, _ *flowValue, _ *flowProfile, r *rewrite) {
			r.removedConfidentiality = refs("conf:B")
		},
		func(_ *releaseGrant, _ *flowValue, _ *flowProfile, r *rewrite) {
			*r = releaseRequest(endorse, nil, refs("int:B"))
		},
		func(g *releaseGrant, _ *flowValue, _ *flowProfile, _ *rewrite) { g.cut = "cut:2" },
		func(g *releaseGrant, _ *flowValue, _ *flowProfile, _ *rewrite) { g.sink = "sink:other" },
		func(_ *releaseGrant, v *flowValue, _ *flowProfile, _ *rewrite) { v.ref = "different:source" },
		func(_ *releaseGrant, v *flowValue, p *flowProfile, _ *rewrite) {
			p.id, v.label.profile = "different-profile", "different-profile"
		},
	} {
		grant, value, profile, request := grantA(), combinedValue(), ownerProfile(), discharge
		change(&grant, &value, &profile, &request)
		_, err := grant.release(profile, value, request)
		refused(t, err, errReleaseAuth, "inexact grant")
	}
}

func TestRetainedMemoryKeepsOwnerObligations(t *testing.T) {
	profile, value := ownerProfile(), combinedValue()
	retained := must(profile.derive("memory:next", ownerPlace("participant:2", "episode:2"), value))
	check(t, retained.label.equal(value.label), "memory keeps the label")
	check(t, value.influence.within(retained.influence), "memory keeps the influences")
	open := ownerSink(profile.confidentiality, profile.integrity)
	check(t, profile.mayFlow(retained, open, openGates()), "a known memory can flow")
	retained.supported = false
	check(t, !profile.mayFlow(retained, open, openGates()), "an unknown memory cannot flow")
	check(t, len(retained.rewrites) == 0, "memory adds no release")
}
