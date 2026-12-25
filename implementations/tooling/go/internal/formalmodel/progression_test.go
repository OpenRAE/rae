package formalmodel

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

const semanticsReadme = "../../../../../specs/formal/participant-semantics/README.md"

type invariant struct {
	id, title    string
	requirements []string
	holds        func(progression) bool
	// violations are single changes that must each break the invariant.
	violations []func(*progression)
}

func canonicalProgression() progression {
	return progression{
		episode: "episode-reference",
		participants: []actor{
			{"participant-red", "human", "participant-semantics-v1"},
			{"participant-blue", "ai_agent", "participant-semantics-v1"},
		},
		actions: []actionAttempt{{
			id: "action-1", participant: "participant-red", contract: "contract.scan.v1",
			preconditions:   []precondition{{"authority", true, true}, {"knowledge", true, true}, {"temporal", true, true}},
			executed:        true,
			declaredEffects: refs("intended_effect", "evidence_effect"), actualEffects: refs("intended_effect", "evidence_effect"),
			declaredSideEffects: refs("detection_effect", "visibility_effect"), actualSideEffects: refs("detection_effect"),
			interactions: refs("coordination"), interactionProvenance: refs("joint-action-set-1"),
			timeDomain: "episode_step", clockAuthority: "scenario-clock",
		}},
		observations: []observation{{
			id: "observation-1", participant: "participant-red", source: "participant-terminal", basis: "sensor-stream",
			visibility: "view-rule-visible-host", latency: "episode_step", certainty: "high",
			lossDisclosure: "bounded-loss-disclosed", evidence: "supports-observed-service",
			evidenceRefs: refs("evidence.service-banner"), visibleRefs: refs("asset.public-host"), disclosureRules: refs(),
			apparatus: apparatus{
				"sensor-stream", "event", "bounded-loss-disclosed", "participant-view-redaction", "passive-capture",
			},
			explicitViewRule: true,
		}},
		attributions: []attribution{{
			"attr-1", "action-1", "observation-1", "happened_before", "observation_support", refs("evidence.service-banner"),
		}},
		outcomes: []layeredOutcome{{
			action: "succeeded", episode: "completed", workflow: "finished", evaluation: "passed", objective: true, reward: 1,
			rules: refs("rule.local-action-to-objective.v1"),
		}},
		realization: realization{declared: refs("coordination", "visibility_boundary")},
		fidelity: fidelity{portability: true, preservation: map[string]string{
			"behavior": "preserved", "observation": "preserved", "timing": "weakened",
			"failure": "preserved", "evidence": "preserved",
		}},
		mappings: []externalMapping{{"ATT&CK", "approximate"}, {"OCSF", "narrower"}},
		provenance: runProvenance{
			repeated: true, scenario: "scenario@1.0.0", implementation: "participant-red@1.0.0", backend: "stub-backend@1.0.0",
			reset: "clean-snapshot", seed: "seed-487", scaffold: "public-starter-files-only",
			contractVersions: refs("contract.scan.v1"), environments: refs("container-sha256:abc123"),
		},
		contents: []versionedContent{{
			"contract.scan.v1", "scenario-contract-registry", "1.0.0", "reviewed-2026-06", "active",
		}},
		boundaries: []boundaryObject{
			{"answer-key", "hidden_truth", true, false}, {"canary-token", "canary", true, false},
			{"starter-files", "public_starter_files", true, true},
		},
		review: languageReview{true, true, true, true, true},
		hidden: refs("answer-key", "canary-token"), disclosure: refs(),
	}
}

func invariants() []invariant {
	type changes = []func(*progression)
	return []invariant{
		{"I1", "Role-Neutral Participant Semantics", []string{"SEM-208"}, roleNeutral, changes{
			func(p *progression) { p.participants[1].profile = "backend-local-human-only" },
			func(p *progression) { p.participants[0].implementation = "undeclared" },
		}},
		{"I2", "Hidden Truth Boundary", []string{"SEM-210"}, hiddenTruthBoundary, changes{
			func(p *progression) { p.observations[0].visibleRefs["answer-key"] = true },
		}},
		{"I3", "Observation Projection", []string{"SEM-208", "SEM-210"}, observationProjection, changes{
			func(p *progression) { p.observations[0].source = "" },
			func(p *progression) { p.observations[0].basis = "" },
			func(p *progression) { p.observations[0].visibility = "" },
			func(p *progression) { p.observations[0].latency = "" },
			func(p *progression) { p.observations[0].certainty = "" },
			func(p *progression) { p.observations[0].lossDisclosure = "" },
			func(p *progression) { p.observations[0].evidence = "" },
		}},
		{"I4", "Fail-Closed Action Applicability", []string{"SEM-211"}, failClosedApplicability, changes{
			func(p *progression) { p.actions[0].preconditions[0].resolved = false },
			func(p *progression) { p.actions[0].preconditions[0].satisfied = false },
			func(p *progression) {
				p.actions[0].preconditions[0].resolved, p.actions[0].executed = false, false
			},
		}},
		{"I5", "Explicit Side Effects", []string{"SEM-211"}, explicitSideEffects, changes{
			func(p *progression) { p.actions[0].actualSideEffects["telemetry_surface_change"] = true },
			func(p *progression) { p.actions[0].actualEffects["undeclared"] = true },
		}},
		{"I6", "Explicit Interaction Semantics", []string{"SEM-209"}, explicitInteractions, changes{
			func(p *progression) { p.actions[0].interactionProvenance = nil },
			func(p *progression) { p.actions[0].interactions = refs("undeclared") },
		}},
		{"I7", "Temporal Domain Separation", []string{"SEM-213"}, temporalSeparation, changes{
			func(p *progression) { p.actions[0].timeDomain = "" },
			func(p *progression) { p.actions[0].clockAuthority = "" },
			func(p *progression) { p.observations[0].latency = "" },
		}},
		{"I8", "Ordering Before Causality", []string{"SEM-212", "SEM-213"}, orderingBeforeCausality, changes{
			func(p *progression) { p.attributions[0].ordering = "timestamp_only" },
		}},
		{"I9", "Evidence-Labeled Attribution", []string{"SEM-212"}, evidenceLabeledAttribution, changes{
			func(p *progression) { p.attributions[0].strength = "" },
			func(p *progression) { p.attributions[0].evidence = nil },
		}},
		{"I10", "Outcome-Layer Separation", []string{"SEM-215"}, outcomeLayerSeparation, changes{
			func(p *progression) { p.outcomes[0].rules = nil },
			func(p *progression) { p.outcomes[0].collapsedLayers = refs("action_status=objective_success") },
		}},
		{"I11", "Realization Disclosure", []string{"SEM-208", "SEM-209"}, realizationDisclosure, changes{
			func(p *progression) { p.realization.unrealized = refs("simultaneity") },
		}},
		{"I12", "Fidelity Claim Separation", []string{"SEM-208", "SEM-215"}, fidelityClaimSeparation, changes{
			func(p *progression) { p.fidelity.portabilityImpliesFidelity = true },
			func(p *progression) { delete(p.fidelity.preservation, "timing") },
			func(p *progression) { p.fidelity.preservation["timing"] = "assumed" },
		}},
		{"I13", "Observation Apparatus Disclosure", []string{"SEM-210"}, apparatusDisclosure, changes{
			func(p *progression) { p.observations[0].apparatus.loss = "" },
			func(p *progression) {
				p.observations[0].fromArchive, p.observations[0].explicitViewRule = true, false
			},
		}},
		{"I14", "External Mapping Loss Labels", []string{"SEM-208"}, mappingLossLabels, changes{
			func(p *progression) { p.mappings[0].relation = "" },
		}},
		{"I15", "Run And Study Provenance", []string{"SEM-215"}, runAndStudyProvenance, changes{
			func(p *progression) { p.provenance.seed = "" },
			func(p *progression) { p.provenance.reset = "" },
			func(p *progression) { p.provenance.environments = nil },
			func(p *progression) { p.provenance.contractVersions = nil },
		}},
		{"I16", "Content And Contract Lifecycle", []string{"SEM-208"}, contentLifecycle, changes{
			func(p *progression) { p.contents[0].version = "" },
			func(p *progression) { p.contents[0].state = "" },
		}},
		{"I17", "Benchmark Leakage And Holdout Discipline", []string{"SEM-210", "SEM-215"}, holdoutDiscipline, changes{
			func(p *progression) { p.boundaries[0].exposed = true },
			func(p *progression) { p.boundaries[2].recorded = false },
			func(p *progression) { p.boundaries = p.boundaries[1:] },
		}},
		{"I18", "Language Evaluation Obligation", []string{"SEM-208"}, languageEvaluation, changes{
			func(p *progression) { p.review.domainExpert = false },
			func(p *progression) { p.review.consistency = false },
		}},
	}
}

// TestInvariantsMatchTheSpecification needs one model invariant for each
// published heading, and one heading for each model invariant.
func TestInvariantsMatchTheSpecification(t *testing.T) {
	text, err := os.ReadFile(filepath.FromSlash(semanticsReadme))
	if err != nil {
		t.Fatal(err)
	}
	var published, modeled []string
	for _, heading := range regexp.MustCompile(`(?m)^### (I\d+ - .+)$`).FindAllStringSubmatch(string(text), -1) {
		published = append(published, heading[1])
	}
	for _, item := range invariants() {
		modeled = append(modeled, item.id+" - "+item.title)
		check(t, len(item.requirements) > 0, item.id+" names a requirement")
	}
	same(t, modeled, published, "invariant headings")
}

func TestCanonicalProgressionSatisfiesEachInvariant(t *testing.T) {
	for _, item := range invariants() {
		check(t, item.holds(canonicalProgression()), item.id)
	}
}

func TestEachInvariantRejectsItsViolations(t *testing.T) {
	for _, item := range invariants() {
		for index, violate := range item.violations {
			changed := canonicalProgression()
			violate(&changed)
			if item.holds(changed) {
				t.Errorf("%s accepts violation %d", item.id, index)
			}
		}
	}
}
