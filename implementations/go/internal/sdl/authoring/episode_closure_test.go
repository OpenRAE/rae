package authoring

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

func TestEpisodeClosureResolvedAssertions(t *testing.T) {
	raw, err := os.ReadFile("../../../../../contracts/fixtures/sdl/participant-episode-policy-v1/valid/analyst-shift-episode.yaml")
	if err != nil {
		t.Fatal(err)
	}
	parser, err := New(source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, proposition, role, polarity, refs string
		reverse, rejected                       bool
	}{
		{name: "original"},
		{"alias", "ticket-closed", "postcondition", "", "duplicate", false, true},
		{"alias-reversed", "ticket-closed", "postcondition", "", "duplicate", true, true},
		{"explicit-positive", "ticket-closed", "postcondition", "positive", "duplicate", false, true},
		{"alias-multiplicity", "ticket-closed", "postcondition", "", "duplicate, ticket-closed", false, true},
		{"opposite-polarity", "ticket-closed", "postcondition", "negative", "duplicate", false, false},
		{"different-role", "ticket-closed", "invariant", "", "duplicate", false, false},
		{"different-proposition", "queue-stalled", "postcondition", "", "duplicate", false, false},
		{"partial-overlap", "ticket-closed", "postcondition", "", "duplicate, queue-stalled", false, false},
		{"unresolved-member", "${closure}", "postcondition", "", "duplicate", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			text := string(raw)
			if test.proposition != "" {
				alias := "  duplicate:\n    proposition: '" + test.proposition + "'\n    role: " + test.role + "\n"
				if test.polarity != "" {
					alias += "    polarity: " + test.polarity + "\n"
				}
				text = strings.Replace(text, "assertions:\n", "assertions:\n"+alias, 1)
				text = strings.Replace(text, "          assertion_refs: [queue-stalled]\n", "          assertion_refs: ["+test.refs+"]\n", 1)
			}
			if test.proposition == "${closure}" {
				text += "variables:\n  closure: {type: string, default: ticket-closed}\n"
			}
			if test.reverse {
				start := strings.Index(text, "      terminal_conditions:\n")
				middle := strings.Index(text, "      truncation_conditions:\n")
				end := strings.Index(text, "      reset_policy:\n")
				text = text[:start] + text[middle:end] + text[start:middle] + text[end:]
			}
			document, decodeErr := parser.Decode(Request{Source: []byte(text), Name: "episode.yaml"})
			if decodeErr != nil {
				t.Fatal(decodeErr)
			}
			admitted, _, validateErr := parser.Validate(document)
			if !test.rejected {
				if validateErr != nil || admitted == nil {
					t.Fatalf("admission: %v", validateErr)
				}
				if test.proposition == "${closure}" {
					concrete, bindErr := parser.Instantiate(admitted, nil, "")
					if bindErr == nil || concrete != nil {
						t.Fatal("post-binding assertion alias was admitted")
					}
					assertInstantiationFindings(t, bindErr, []string{"Behavior specification 'analyst-triage' episode policy truncation conditions must not reuse the resolved assertions of a completion condition: queue-stalled"})
				}
				return
			}
			var refusal diagnostic.Error
			if admitted != nil || !errors.As(validateErr, &refusal) {
				t.Fatalf("alias admitted; want fatal semantic diagnostic: %v", validateErr)
			}
			found := false
			for _, finding := range refusal.Diagnostics() {
				found = found || strings.Contains(finding.Message, "must not reuse the resolved assertions of a completion condition: queue-stalled")
			}
			if !found {
				t.Fatalf("missing alias diagnostic: %+v", refusal.Diagnostics())
			}
		})
	}
}

func episodeCompositionData(t *testing.T, parser *Parser) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../../../../../contracts/fixtures/sdl/participant-episode-policy-v1/valid/analyst-shift-episode.yaml")
	if err != nil {
		t.Fatal(err)
	}
	document, err := parser.Decode(Request{Source: raw})
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err = json.Unmarshal(document.JSON(), &data); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestEpisodePolicyCompositionKeepsModuleReferences(t *testing.T) {
	parser := operationParser(t)
	for _, name := range []string{"valid", "aliases", "ambiguous-node", "ambiguous-agent"} {
		t.Run(name, func(t *testing.T) {
			aliases := name == "aliases"
			ambiguous := strings.HasPrefix(name, "ambiguous-")
			child := episodeCompositionData(t, parser)
			policy := object(object(object(child[behaviorSection])["analyst-triage"])["episode_policy"])
			reset := object(policy["reset_policy"])
			reset["participant_memory_scope"] = "episode_local_reset"
			reset["memory_reset_authority_ref"] = "nodes.siem.services.console"
			if ambiguous {
				object(child[nodesSection])["analyst"] = map[string]any{"type": "compute"}
				reset["memory_reset_authority_ref"] = "analyst"
			}
			if aliases {
				object(child[assertionsSection])["duplicate"] = map[string]any{"proposition": "ticket-closed", "role": "postcondition"}
				object(object(policy["truncation_conditions"])["queue-stalled"])["assertion_refs"] = []any{"duplicate"}
			}
			exports := map[string]any{}
			for _, section := range []string{nodesSection, "entities", propositionsField, assertionsSection, "time_domains", "clocks", "temporal_constraints", evidenceRequirementsSection, actionsSection, agentsSection, behaviorSection} {
				names := []string{}
				for name := range object(child[section]) {
					names = append(names, name)
				}
				exports[section] = names
			}
			if name == "ambiguous-node" {
				exports[nodesSection] = []string{"siem"}
			}
			if name == "ambiguous-agent" {
				exports[agentsSection] = []string{}
			}
			child["module"] = map[string]any{"id": "example/episode", "version": "1.0.0", "exports": exports}
			root := episodeCompositionData(t, parser)
			object(root[assertionsSection])["duplicate"] = map[string]any{"proposition": "queue-stalled", "role": "postcondition"}
			root[importsField] = []any{map[string]any{"path": "episode.yaml", "namespace": "lib"}}
			childBytes, err := json.Marshal(child)
			if err != nil {
				t.Fatal(err)
			}
			rootBytes, err := json.Marshal(root)
			if err != nil {
				t.Fatal(err)
			}
			document, err := parser.Decode(Request{Source: rootBytes, Name: "main.yaml", FS: fstest.MapFS{"episode.yaml": {Data: childBytes}}})
			if ambiguous {
				if err == nil {
					t.Fatal("composition admitted an ambiguous unit reset authority")
				}
				var refusal diagnostic.Error
				if !errors.As(err, &refusal) {
					t.Fatalf("missing reset ambiguity diagnostics: %v", err)
				}
				if len(refusal.Diagnostics()) != 1 || !strings.Contains(refusal.Diagnostics()[0].Message, "memory_reset_authority_ref 'analyst' is ambiguous") {
					t.Fatalf("unexpected reset refusal: %+v", refusal.Diagnostics())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			admitted, _, err := parser.Validate(document)
			if aliases {
				assertInstantiationFindings(t, err, []string{"Behavior specification 'lib.analyst-triage' episode policy truncation conditions must not reuse the resolved assertions of a completion condition: queue-stalled"})
				return
			}
			if err != nil || admitted == nil {
				t.Fatalf("module policy admission: %v", err)
			}
			var combined map[string]any
			if admitted.expanded == nil {
				t.Fatal("missing composed document")
			}
			if err = json.Unmarshal(admitted.expanded.modelBytes(), &combined); err != nil {
				t.Fatal(err)
			}
			got := object(object(object(combined[behaviorSection])["lib.analyst-triage"])["episode_policy"])
			checkEpisodeModuleReferences(t, got)
		})
	}
}

func checkEpisodeModuleReferences(t *testing.T, policy map[string]any) {
	t.Helper()
	checks := []struct {
		record      map[string]any
		field, want string
	}{
		{object(policy["initialization"]), "assertion_refs", "lib.console-ready"},
		{object(policy["interaction_structure"]), "action_contract_refs", "lib.triage-alert"},
		{object(object(policy["terminal_conditions"])["ticket-closed"]), "assertion_refs", "lib.ticket-closed"},
		{object(object(policy["terminal_conditions"])["ticket-closed"]), "evidence_requirement_refs", "lib.ticket-evidence"},
		{object(object(policy["terminal_conditions"])["shift-ended"]), "temporal_constraint_ref", "lib.shift-deadline"},
		{object(object(policy["terminal_conditions"])["shift-ended"]), "evidence_requirement_refs", "lib.shift-clock-evidence"},
		{object(object(policy["truncation_conditions"])["queue-stalled"]), "assertion_refs", "lib.queue-stalled"},
		{object(object(policy["truncation_conditions"])["queue-stalled"]), "evidence_requirement_refs", "lib.queue-evidence"},
		{object(policy["reset_policy"]), "memory_reset_authority_ref", "nodes.lib.siem.services.console"},
		{object(policy["reset_policy"]), "evidence_requirement_refs", "lib.reset-evidence"},
	}
	for _, check := range checks {
		value := check.record[check.field]
		if values, ok := value.([]any); ok && len(values) == 1 {
			value = values[0]
		}
		if value != check.want {
			t.Errorf("%s = %v; want %s", check.field, value, check.want)
		}
	}
}
