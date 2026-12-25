package formalmodel

import (
	"slices"
)

// This file states the invariants I1 to I18 of
// specs/formal/participant-semantics/README.md on one participant progression.

type actor struct{ id, implementation, profile string }

type precondition struct {
	id                  string
	resolved, satisfied bool
}

type actionAttempt struct {
	id, participant, contract              string
	preconditions                          []precondition
	executed                               bool
	failure                                string
	declaredEffects, actualEffects         set
	declaredSideEffects, actualSideEffects set
	interactions, interactionProvenance    set
	timeDomain, clockAuthority             string
}

type apparatus struct{ basis, granularity, loss, redaction, observerEffects string }

type observation struct {
	id, participant                            string
	source, basis, visibility, latency         string
	certainty, lossDisclosure, evidence        string
	evidenceRefs, visibleRefs, disclosureRules set
	apparatus                                  apparatus
	fromArchive, explicitViewRule              bool
}

type attribution struct {
	id, cause, effect, ordering, strength string
	evidence                              set
}

type layeredOutcome struct {
	action, episode, workflow, evaluation string
	objective                             bool
	reward                                int
	rules, collapsedLayers                set
}

type realization struct {
	declared, unrealized, disclosedWeakened set
	validationFailed                        bool
}

type fidelity struct {
	portability, portabilityImpliesFidelity bool
	preservation                            map[string]string
}

type externalMapping struct{ vocabulary, relation string }

type runProvenance struct {
	repeated                          bool
	scenario, implementation, backend string
	reset, seed, scaffold             string
	contractVersions, environments    set
}

type versionedContent struct{ id, source, version, freshness, state string }

type boundaryObject struct {
	id, class         string
	recorded, exposed bool
}

type languageReview struct {
	concreteSyntax, ambiguity, maintainability, domainExpert, consistency bool
}

type progression struct {
	episode            string
	participants       []actor
	actions            []actionAttempt
	observations       []observation
	attributions       []attribution
	outcomes           []layeredOutcome
	realization        realization
	fidelity           fidelity
	mappings           []externalMapping
	provenance         runProvenance
	contents           []versionedContent
	boundaries         []boundaryObject
	review             languageReview
	hidden, disclosure set
}

// every reports whether each item holds. An empty list holds.
func every[T any](items []T, holds func(T) bool) bool {
	return !slices.ContainsFunc(items, func(item T) bool { return !holds(item) })
}

func stated(values ...string) bool { return !slices.Contains(values, "") }

func roleNeutral(p progression) bool {
	known := refs("human", "ai_agent", "script", "playbook", "simulated_actor", "human_control_proxy")
	return every(p.participants, func(a actor) bool {
		return known[a.implementation] && a.profile == p.participants[0].profile
	})
}

func hiddenTruthBoundary(p progression) bool {
	return every(p.observations, func(o observation) bool {
		return !slices.ContainsFunc(keys(o.visibleRefs), func(ref string) bool { return p.hidden[ref] && !p.disclosure[ref] })
	})
}

func keys(values set) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	return result
}

func observationProjection(p progression) bool {
	return every(p.observations, func(o observation) bool {
		return stated(o.source, o.basis, o.visibility, o.latency, o.certainty, o.lossDisclosure, o.evidence)
	})
}

func failClosedApplicability(p progression) bool {
	closed := refs("rejected", "withheld", "unknown", "unsafe_withheld")
	return every(p.actions, func(a actionAttempt) bool {
		applicable := every(a.preconditions, func(c precondition) bool { return c.resolved && c.satisfied })
		return applicable || !a.executed && closed[a.failure]
	})
}

func explicitSideEffects(p progression) bool {
	return every(p.actions, func(a actionAttempt) bool {
		return a.actualSideEffects.within(a.declaredSideEffects) && a.actualEffects.within(a.declaredEffects)
	})
}

func explicitInteractions(p progression) bool {
	known := refs("coordination", "contention", "interference", "shared_state_change")
	return every(p.actions, func(a actionAttempt) bool {
		return len(a.interactions) == 0 || a.interactions.within(known) && len(a.interactionProvenance) > 0
	})
}

func temporalSeparation(p progression) bool {
	return every(p.actions, func(a actionAttempt) bool { return stated(a.timeDomain, a.clockAuthority) }) &&
		every(p.observations, func(o observation) bool { return stated(o.latency) })
}

func orderingBeforeCausality(p progression) bool {
	bases := refs("happened_before", "workflow", "episode", "backend_event_order")
	return every(p.attributions, func(a attribution) bool { return bases[a.ordering] })
}

func evidenceLabeledAttribution(p progression) bool {
	support := refs("declared_association", "temporal_support", "contract_support", "observation_support",
		"counterfactual_support", "intervention_support")
	return every(p.attributions, func(a attribution) bool { return support[a.strength] && len(a.evidence) > 0 })
}

func outcomeLayerSeparation(p progression) bool {
	return every(p.outcomes, func(o layeredOutcome) bool { return len(o.rules) > 0 && len(o.collapsedLayers) == 0 })
}

func realizationDisclosure(p progression) bool {
	return p.realization.validationFailed || p.realization.unrealized.within(p.realization.disclosedWeakened)
}

func fidelityClaimSeparation(p progression) bool {
	states := refs("preserved", "weakened", "simulated", "unavailable")
	aspects := set{}
	for aspect, state := range p.fidelity.preservation {
		if !states[state] {
			return false
		}
		aspects[aspect] = true
	}
	return !p.fidelity.portabilityImpliesFidelity &&
		aspects.equal(refs("behavior", "observation", "timing", "failure", "evidence"))
}

func apparatusDisclosure(p progression) bool {
	return every(p.observations, func(o observation) bool {
		a := o.apparatus
		return stated(a.basis, a.granularity, a.loss, a.redaction, a.observerEffects) &&
			(!o.fromArchive || o.explicitViewRule)
	})
}

func mappingLossLabels(p progression) bool {
	relations := refs("exact", "narrower", "broader", "approximate", "lossy", "advisory")
	return every(p.mappings, func(m externalMapping) bool { return relations[m.relation] })
}

func runAndStudyProvenance(p progression) bool {
	r := p.provenance
	return !r.repeated || stated(r.scenario, r.implementation, r.backend, r.reset, r.seed, r.scaffold) &&
		len(r.contractVersions) > 0 && len(r.environments) > 0
}

func contentLifecycle(p progression) bool {
	return every(p.contents, func(c versionedContent) bool { return stated(c.source, c.version, c.freshness, c.state) })
}

func holdoutDiscipline(p progression) bool {
	protected := refs("hidden_truth", "canary", "private_reference", "holdout_variant")
	recorded := set{}
	for _, object := range p.boundaries {
		recorded[object.id] = true
	}
	return p.hidden.within(recorded) && every(p.boundaries, func(o boundaryObject) bool {
		secret := p.hidden[o.id] || protected[o.class]
		return o.recorded && (!secret || !o.exposed || p.disclosure[o.id])
	})
}

func languageEvaluation(p progression) bool {
	r := p.review
	return !r.concreteSyntax || r.ambiguity && r.maintainability && r.domainExpert && r.consistency
}
