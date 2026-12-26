package sdl_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const answerKeyRule = `      - information_ref: content.private-answer-key
        boundary_class: private_answer_key
        disposition: hidden
`

const scanTransitionEnd = `        evidence_refs: [evidence.scan-output]
        certainty: high
        latency_profile: terminal observation latency
`

// boundaryEdit replaces text of the accepted participant scenario.
// Each edit breaks one authored rule of SEM-208, SEM-209, or SEM-210.
type boundaryEdit struct {
	name     string
	old, new string
	finding  string
}

func participantBoundarySource(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/participant-boundary.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// boundaryFindings joins the code, pointer, and message of each finding of a refusal.
func boundaryFindings(err error) string {
	var refused diagnostic.Error
	if !errors.As(err, &refused) {
		return ""
	}
	var lines []string
	for _, finding := range refused.Diagnostics() {
		lines = append(lines, finding.Code+" "+finding.Pointer+" "+finding.Message)
	}
	return strings.Join(lines, "\n")
}

func checkBoundaryRefusals(t *testing.T, edits []boundaryEdit) {
	t.Helper()
	source := participantBoundarySource(t)
	if _, err := sdl.ParseWithContext(t.Context(), []byte(source), sdl.DefaultParseOptions()); err != nil {
		t.Fatalf("the unedited scenario was refused: %v", err)
	}
	for _, edit := range edits {
		t.Run(edit.name, func(t *testing.T) {
			if !strings.Contains(source, edit.old) {
				t.Fatal("the edit does not match the scenario")
			}
			_, err := sdl.ParseWithContext(t.Context(), []byte(strings.ReplaceAll(source, edit.old, edit.new)), sdl.DefaultParseOptions())
			if found := boundaryFindings(err); !strings.Contains(found, edit.finding) {
				t.Errorf("ParseWithContext() findings = %s; want a refusal that contains %q", found, edit.finding)
			}
		})
	}
}

func TestParticipantReferencesResolveToDeclarations(t *testing.T) {
	checkBoundaryRefusals(t, []boundaryEdit{
		{"undeclared-action", "actions: [scan]", "actions: [scan, exploit]", "'exploit'"},
		{"undeclared-participant", "participant_refs: [red-agent]", "participant_refs: [blue-agent]", "'blue-agent'"},
		{"undeclared-contract", "action_contract_refs: [scan]", "action_contract_refs: [exploit]", "'exploit'"},
		{"undeclared-boundary", "observation_boundary_refs: [red-view]", "observation_boundary_refs: [leaked-view]", "'leaked-view'"},
		{"undeclared-scope", "authority_scope_refs: [nodes.web.services.http]", "authority_scope_refs: [nodes.missing.services.http]", "'nodes.missing.services.http'"},
		{"undeclared-information", "information_ref: nodes.web", "information_ref: nodes.db", "'nodes.db'"},
	})
}

func TestBehaviorSpecificationTermsAreGoverned(t *testing.T) {
	const policy = "    extension_policy: governed-extension\n"
	checkBoundaryRefusals(t, []boundaryEdit{
		{"behavior-mode", "behavior_mode: policy-directed", "behavior_mode: supervised", "participant-decision-surface-modes"},
		{"backend-feature", policy, "    backend_feature_support_refs: [participant-behavior-history]\n" + policy, "'participant-behavior-history'"},
		{"evidence-contract", policy, "    evidence_contract_refs: [raw-terminal-log-v1]\n" + policy, "'raw-terminal-log-v1'"},
		{"offensive-classification", policy, "    offensive_behavior_refs: [x-acme:custom-term]\n" + policy, "sdl.classification-migration-required"},
		{"ai-offensive-classification", policy, "    ai_offensive_behavior_refs: [x-acme:custom-term]\n" + policy, "sdl.classification-migration-required"},
		{"defensive-classification", policy, "    defensive_behavior_refs: [x-acme:custom-term]\n" + policy, "sdl.classification-migration-required"},
	})
}

func TestParticipantInteractionsNameTheirOperands(t *testing.T) {
	const operand = "        shared_state_refs: [nodes.web.services.http]\n"
	interaction := func(class, tail string) string {
		return "      - interaction_class: " + class + "\n        target: nodes.web.services.http\n" +
			"        rationale: scan reads and updates participant-visible service knowledge\n" + tail
	}
	shared := interaction("shared_state_change", operand)
	checkBoundaryRefusals(t, []boundaryEdit{
		{"shared-state", shared, interaction("shared_state_change", ""), "/action_contracts/scan/interactions"},
		{"coordination", shared, interaction("coordination", ""), "/action_contracts/scan/interactions"},
		{"contention", shared, interaction("contention", ""), "/action_contracts/scan/interactions"},
	})
}

func TestHiddenInformationNeedsAnExplicitDisclosure(t *testing.T) {
	const rule = "/observation_boundaries/red-view"
	exposed := func(class, disposition string) string {
		return strings.NewReplacer("private_answer_key", class, "disposition: hidden", "disposition: "+disposition).Replace(answerKeyRule)
	}
	checkBoundaryRefusals(t, []boundaryEdit{
		{"hidden-is-observable", "observable_refs: []", "observable_refs: [content.private-answer-key]", rule},
		{"evidence-only-is-observable", "observable_refs: []", "observable_refs: [evidence.scan-output]", rule},
		{"hidden-is-evidence", "    evidence_refs: [evidence.scan-output]\n    redaction", "    evidence_refs: [evidence.scan-output, content.private-answer-key]\n    redaction", rule},
		{"answer-key-disclosed", answerKeyRule, exposed("private_answer_key", "disclosed"), rule},
		{"answer-key-observable", answerKeyRule, exposed("private_answer_key", "observable"), rule},
		{"hidden-truth-observable", answerKeyRule, exposed("hidden_truth", "observable"), rule},
		{"canary-observable", answerKeyRule, exposed("canary", "observable"), rule},
		{"holdout-observable", answerKeyRule, exposed("holdout_variant", "observable"), rule},
	})
}

func TestViewTransitionsKeepTheirKindAndDisclosureRule(t *testing.T) {
	const rule = "/observation_boundaries/red-view"
	added := func(kind, target, event, identity string) string {
		return scanTransitionEnd + "      - transition_id: expose-answer-key\n        transition_kind: " + kind +
			"\n        information_ref: content.private-answer-key\n        trigger: exposure\n        effective_from: later" +
			"\n        effective_order: 100\n        history_event_type: " + event + "\n" + identity +
			"        from_disposition: hidden\n        to_disposition: " + target + "\n" + scanTransitionEnd
	}
	const action = "        action_instance_id: scan-0001\n"
	const disclosure = "        disclosure_rule: evaluator release\n"
	source := strings.Replace(participantBoundarySource(t), scanTransitionEnd, added("disclosure", "disclosed", "episode_close", disclosure), 1)
	if _, err := sdl.ParseWithContext(t.Context(), []byte(source), sdl.DefaultParseOptions()); err != nil {
		t.Fatalf("an explicit disclosure was refused: %v", err)
	}
	checkBoundaryRefusals(t, []boundaryEdit{
		{"disclosure-without-rule", scanTransitionEnd, added("disclosure", "disclosed", "episode_close", ""), rule},
		{"inference-without-rule", scanTransitionEnd, added("inference", "inferred", "observation_emitted", action), rule},
		{"discovery-to-inferred", "to_disposition: discovered", "to_disposition: inferred", rule},
	})
}

// Interactive access is authored for a participant. It is never inferred, and
// it carries no locator or credential.
func TestInteractiveAccessIsAuthoredAndHoldsNoSecret(t *testing.T) {
	const base = "name: interactive-access\nnodes:\n  workstation:\n    type: compute\n    os: windows\n" +
		"    resources: {ram: 2 GiB, cpu: 2}\n    services: [{name: ssh, port: 22}]\n" +
		"accounts: {operator: {username: operator, node: workstation}}\nentities: {team: {role: ROLE}}\n" +
		"agents:\n  participant:\n    affiliations: [team]\n    starting_accounts: [operator]\n"
	const access = "    interactive_access:\n      console: {target_ref: workstation, channel: ssh, account_ref: operator}\n"
	declared := func(t *testing.T, source string) map[string]any {
		t.Helper()
		scenario, err := sdl.ParseWithContext(t.Context(), []byte(source), sdl.DefaultParseOptions())
		if err != nil {
			t.Fatal(err)
		}
		agents, _ := scenario.Document()["agents"].(map[string]any)
		participant, _ := agents["participant"].(map[string]any)
		result, _ := participant["interactive_access"].(map[string]any)
		return result
	}
	for _, role := range []string{"red", "blue", "white"} {
		source := strings.Replace(base, "ROLE", role, 1)
		if found := declared(t, source); len(found) != 0 {
			t.Errorf("role %s: access was inferred: %v", role, found)
		}
		if found := declared(t, source+access); len(found) != 1 || found["console"] == nil {
			t.Errorf("role %s: access = %v; want the authored console", role, found)
		}
	}
	for _, field := range []string{"host", "port", "url", "credential", "password", "secret_ref"} {
		source := strings.Replace(base+access, "account_ref: operator}", "account_ref: operator, "+field+": forbidden}", 1)
		_, err := sdl.ParseWithContext(t.Context(), []byte(source), sdl.DefaultParseOptions())
		if found := boundaryFindings(err); !strings.Contains(found, "/agents/participant/interactive_access/console") {
			t.Errorf("field %s: findings = %q; want a refusal at the console", field, found)
		}
	}
}
