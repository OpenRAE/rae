package formalmodel

import (
	"testing"
)

const (
	audienceRed   = "conf:audience:red"
	vault         = "conf:destination:vault"
	noErrorOutput = "conf:sink:no-error-output"
	externalMail  = "int:influence:external-mail"
	fromAlice     = "int:influence:participant-alice"
	toolSearch    = "int:influence:tool-search"
	externalTool  = "sink:external-tool"
	releaser      = "authority:release-officer"
)

func boundaryProfile() flowProfile {
	return flowProfile{
		id: "participant-boundary-flow-policy-v1", revision: "rev1", authority: "sem-233/rev1",
		confidentiality: refs(audienceRed, vault, noErrorOutput, unresolvedConfidentiality),
		integrity:       refs(externalMail, fromAlice, toolSearch, unresolvedIntegrity),
	}
}

//nolint:ireturn // Each use returns its concrete model value.
func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func egress(participant, episode, cut string) place {
	return place{participant, episode, "policy:participant-egress", "rev3", cut}
}

func firstPlace() place { return egress(aliceAudience, "episode:one", "state-cut:7") }

func labeled(ref string, confidentiality, integrity set) flowValue {
	return flowValue{
		ref: ref, label: must(boundaryProfile().label(confidentiality, integrity)),
		provenance: refs("provenance:" + ref), influence: refs("influence:" + ref),
		place: firstPlace(), supported: true,
	}
}

func toolSink(changes ...func(*sinkPolicy)) sinkPolicy {
	profile := boundaryProfile()
	sink := sinkPolicy{
		sink: externalTool, destination: "destination:vault", profile: profile.id, revision: profile.revision,
		policy: "policy:participant-egress", policyRevision: "rev3", cut: "state-cut:7",
		confidentiality: profile.confidentiality, integrity: profile.integrity,
	}
	for _, change := range changes {
		change(&sink)
	}
	return sink
}

func release(result string, removed set, sink string) rewrite {
	return rewrite{
		operation: declassify, result: result, removedConfidentiality: removed,
		authority: releaser, sink: sink, cut: "state-cut:7",
	}
}

func TestProfileClosesTwoIndependentCoordinates(t *testing.T) {
	profile := must(newFlowProfile(boundaryProfile()))
	bottom := must(profile.label(nil, nil))
	check(t, len(bottom.confidentiality) == 0 && len(bottom.integrity) == 0, "the bottom label is empty")
	top := profile.top()
	check(t, top.confidentiality.equal(profile.confidentiality) && top.integrity.equal(profile.integrity),
		"the top label has each obligation")
	check(t, len(must(profile.label(refs(audienceRed), nil)).integrity) == 0, "confidentiality adds no integrity")
	check(t, len(must(profile.label(nil, refs(externalMail))).confidentiality) == 0, "integrity adds no confidentiality")
	_, err := profile.label(refs("trusted"), nil)
	refused(t, err, errUnknownObligation, "unknown confidentiality")
	_, err = profile.label(nil, refs("trusted"))
	refused(t, err, errUnknownObligation, "unknown integrity")
}

func TestProfileNeedsCoordinatesAndDenyObligations(t *testing.T) {
	unnamed, open := boundaryProfile(), boundaryProfile()
	unnamed.authority = ""
	open.integrity = refs(externalMail)
	_, err := newFlowProfile(unnamed)
	refused(t, err, errProfileCoordinates, "unnamed authority")
	_, err = newFlowProfile(open)
	refused(t, err, errOpenUniverse, "open integrity universe")
}

// TestJoinLaws checks each triple of labels on a closed subdomain of two
// obligations for each coordinate.
func TestJoinLaws(t *testing.T) {
	profile := boundaryProfile()
	var labels []flowLabel
	for confidentiality := range subsets(audienceRed, vault) {
		for integrity := range subsets(externalMail, toolSearch) {
			labels = append(labels, must(profile.label(confidentiality, integrity)))
		}
	}
	join := func(items ...flowLabel) flowLabel { return must(profile.join(items...)) }
	for _, a := range labels {
		check(t, join(a, a).equal(a), "join is idempotent")
		for _, b := range labels {
			check(t, join(a, b).equal(join(b, a)), "join is commutative")
			check(t, must(a.within(join(a, b))), "join is an upper bound")
			for _, c := range labels {
				check(t, join(join(a, b), c).equal(join(a, join(b, c))), "join is associative")
				check(t, !must(a.within(b)) || must(join(a, c).within(join(b, c))), "join is monotone")
				check(t, profile.admits(join(a, b, c)) == nil, "join is closed")
			}
		}
	}
}

func TestDerivationCarriesEachInfluenceInEachOrder(t *testing.T) {
	profile := boundaryProfile()
	inputs := []flowValue{
		labeled("mail", nil, refs(externalMail)), labeled("secret", refs(vault), nil), labeled("tool", nil, refs(toolSearch)),
	}
	for ordering := range permutations(inputs) {
		derived := must(profile.derive("proposal:1", firstPlace(), ordering...))
		check(t, derived.label.equal(must(profile.label(refs(vault), refs(externalMail, toolSearch)))), "joined label")
		check(t, derived.provenance.equal(refs("provenance:mail", "provenance:secret", "provenance:tool",
			"derived-from:mail", "derived-from:secret", "derived-from:tool")), "each source")
		check(t, derived.influence.equal(refs("influence:mail", "influence:secret", "influence:tool",
			"possible-influence:mail", "possible-influence:secret", "possible-influence:tool")), "each influence")
	}
}

func TestIncompleteValuesFailClosed(t *testing.T) {
	profile := boundaryProfile()
	derived := must(profile.derive("proposal:missing", firstPlace(), labeled("mail", nil, nil).withoutLabel()))
	check(t, derived.label.equal(profile.top()) && !derived.supported, "a missing label gives the top label")
	check(t, !profile.mayFlow(derived, toolSink(), openGates()), "an unresolved value does not flow")
	check(t, !must(profile.derive("proposal:empty", firstPlace())).supported, "no input gives no support")

	other := profile
	other.revision = "rev2"
	_, err := profile.join(must(profile.label(nil, nil)), must(other.label(nil, nil)))
	refused(t, err, errProfileCoordinates, "two profile revisions")

	complete := labeled("history", nil, nil)
	check(t, profile.mayFlow(complete, toolSink(), openGates()), "a complete value flows")
	noSource, noInfluence := complete, complete
	noSource.provenance, noInfluence.influence = nil, nil
	check(t, !profile.mayFlow(noSource, toolSink(), openGates()), "missing provenance denies")
	check(t, !profile.mayFlow(noInfluence, toolSink(), openGates()), "missing influence denies")
}

func TestRedactionKeepsBothCoordinates(t *testing.T) {
	source := labeled("retrieved-secret", refs(vault), refs(externalMail))
	redacted := must(boundaryProfile().derive("redaction:1", egress("participant:bob", "episode:one", "state-cut:7"), source))
	check(t, redacted.label.equal(source.label), "redaction keeps the label")
	check(t, source.provenance.within(redacted.provenance), "redaction keeps the sources")
	check(t, source.influence.within(redacted.influence), "redaction keeps the influences")
}

func TestRewriteChangesOnlyItsCoordinate(t *testing.T) {
	profile := boundaryProfile()
	source := labeled("candidate", refs(audienceRed, vault), refs(externalMail))
	declassified := must(profile.rewriteCoordinate(source, release("declassified", refs(audienceRed), externalTool)))
	endorsed := must(profile.rewriteCoordinate(source, rewrite{
		operation: endorse, result: "endorsed", removedIntegrity: refs(externalMail),
		authority: "authority:integrity-officer", sink: externalTool, cut: "state-cut:7",
	}))
	check(t, declassified.label.equal(must(profile.label(refs(vault), refs(externalMail)))), "declassified label")
	check(t, endorsed.label.equal(must(profile.label(refs(audienceRed, vault), nil))), "endorsed label")
	check(t, endorsed.influence.equal(source.influence), "endorsement keeps the influences")
	check(t, source.provenance.within(declassified.provenance) && source.provenance.within(endorsed.provenance),
		"a rewrite keeps the sources")
	check(t, source.label.equal(must(profile.label(refs(audienceRed, vault), refs(externalMail)))), "source is unchanged")
	record := declassified.rewrites[0]
	same(t, []string{record.profile, record.revision, record.policy, record.policyRevision},
		[]string{profile.id, profile.revision, source.policy, source.policyRevision}, "rewrite binding")
}

func TestInvalidRewritesAreRefused(t *testing.T) {
	profile := boundaryProfile()
	source := labeled("candidate", refs(audienceRed), refs(externalMail))
	valid := release("result", refs(audienceRed), externalTool)
	cases := []struct {
		change func(*rewrite)
		want   error
	}{
		{func(r *rewrite) { r.removedIntegrity = refs(externalMail) }, errWrongCoordinate},
		{func(r *rewrite) { r.operation, r.removedIntegrity = endorse, refs(externalMail) }, errWrongCoordinate},
		{func(r *rewrite) { r.removedConfidentiality = refs(vault) }, errAbsentObligation},
		{func(r *rewrite) { r.result = source.ref }, errFreshResult},
		{func(r *rewrite) { r.authority = "" }, errRewriteCoordinates},
		{func(r *rewrite) { r.sink = "" }, errRewriteCoordinates},
		{func(r *rewrite) { r.cut = "" }, errRewriteCoordinates},
	}
	for _, operation := range []string{"approval", "admission", "authentication", "authorization", "redaction", transformation} {
		cases = append(cases, struct {
			change func(*rewrite)
			want   error
		}{func(r *rewrite) { r.operation = operation }, errNotRewriting})
	}
	for _, item := range cases {
		request := valid
		item.change(&request)
		_, err := profile.rewriteCoordinate(source, request)
		refused(t, err, item.want, "rewrite "+request.operation)
	}
	_, err := profile.rewriteCoordinate(source.withoutLabel(), valid)
	refused(t, err, errUnresolvedSource, "unresolved source")
}

func TestHandoffAndReplayKeepTheFlowState(t *testing.T) {
	profile := boundaryProfile()
	shared := labeled("shared-context", refs(audienceRed), refs(fromAlice))
	source := must(profile.rewriteCoordinate(shared, release("shared:released", refs(audienceRed), "sink:participant-handoff")))
	handed := must(profile.derive("handoff:bob", egress("participant:bob", "episode:one", "state-cut:7"), source))
	replayed := must(profile.derive("replay:two", egress("participant:bob", "episode:two", "state-cut:8"), handed))
	check(t, replayed.label.equal(source.label), "replay keeps the label")
	check(t, source.provenance.within(replayed.provenance), "replay keeps the sources")
	check(t, source.influence.within(replayed.influence), "replay keeps the influences")
	same(t, replayed.rewrites, source.rewrites, "rewrites after the replay")
	same(t, replayed.place, egress("participant:bob", "episode:two", "state-cut:8"), "replay place")
}

func TestFinalSinkNeedsEachGateAndTheExactCut(t *testing.T) {
	profile := boundaryProfile()
	value := labeled("action-argument", refs(vault), refs(toolSearch))
	check(t, profile.mayFlow(value, toolSink(), openGates()), "an exact sink with open gates allows the flow")
	for name, change := range map[string]func(*sinkPolicy){
		"profile":         func(s *sinkPolicy) { s.revision = "rev2" },
		"policy":          func(s *sinkPolicy) { s.policy = "policy:other" },
		"policy revision": func(s *sinkPolicy) { s.policyRevision = "rev4" },
		"cut":             func(s *sinkPolicy) { s.cut = "state-cut:8" },
		"integrity":       func(s *sinkPolicy) { s.integrity = nil },
		"confidentiality": func(s *sinkPolicy) { s.confidentiality = nil },
		"open universe":   func(s *sinkPolicy) { s.integrity = s.integrity.union(refs("trusted")) },
	} {
		check(t, !profile.mayFlow(value, toolSink(change), openGates()), "a different sink allows the flow: "+name)
	}
	for name, deny := range map[string]func(*flowGates){
		"authenticated": func(g *flowGates) { g.authenticated = false },
		"authorized":    func(g *flowGates) { g.authorized = false },
		"admitted":      func(g *flowGates) { g.admitted = false },
		"capable":       func(g *flowGates) { g.capable = false },
		"crossed":       func(g *flowGates) { g.crossed = false },
		"fresh":         func(g *flowGates) { g.fresh = false },
	} {
		gates := openGates()
		deny(&gates)
		check(t, !profile.mayFlow(value, toolSink(), gates), "a closed gate denies the flow: "+name)
	}
}

func TestRewriteAppliesOnlyToItsSinkAndCut(t *testing.T) {
	profile := boundaryProfile()
	source := labeled("output", refs(vault), nil)
	released := must(profile.rewriteCoordinate(source, release("output:released", refs(vault), externalTool)))
	check(t, profile.mayFlow(released, toolSink(), openGates()), "the named sink accepts the released value")
	other := toolSink(func(s *sinkPolicy) { s.sink = "sink:participant-output" })
	check(t, !profile.mayFlow(released, other, openGates()), "another sink denies the released value")
	replayed := must(profile.derive("output:two", egress(aliceAudience, "episode:two", "state-cut:8"), released))
	later := toolSink(func(s *sinkPolicy) { s.cut = "state-cut:8" })
	check(t, !profile.mayFlow(replayed, later, openGates()), "a later cut denies the replayed value")
}
