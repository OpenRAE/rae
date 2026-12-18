package main

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"go.yaml.in/yaml/v3"
)

type planGuide struct{ page, scenario string }

func readPlanGuide(t *testing.T) planGuide {
	t.Helper()
	root := guideRoot(t, "../../../..")
	return planGuide{guideRead(t, root, "docs/public/sdl/validate-compile-plan.md"),
		guideRead(t, root, "examples/scenarios/guided-web-probe.sdl.yaml")}
}

func (g planGuide) block(t *testing.T, name string) string {
	t.Helper()
	start := "<!-- scenario-plan:" + name + ":start -->\n"
	end := "<!-- scenario-plan:" + name + ":end -->"
	if strings.Count(g.page, start) != 1 || strings.Count(g.page, end) != 1 {
		t.Fatalf("guide block %q must occur once", name)
	}
	_, text, _ := strings.Cut(g.page, start)
	text, _, _ = strings.Cut(text, end)
	header, body, found := strings.Cut(text, "\n")
	if !found || !strings.HasPrefix(header, "```") || !strings.HasSuffix(body, "```\n") {
		t.Fatalf("guide block %q has an invalid fence", name)
	}
	return strings.TrimSuffix(body, "```\n")
}

func mergeGuideStep(t *testing.T, document, step map[string]any) {
	t.Helper()
	for key, value := range step {
		prior, exists := document[key]
		before, beforeMap := prior.(map[string]any)
		after, afterMap := value.(map[string]any)
		if beforeMap && afterMap {
			mergeGuideStep(t, before, after)
			continue
		}
		if exists {
			t.Fatalf("guide step replaces %q", key)
		}
		document[key] = value
	}
}

func TestPublicPlanGuideStepsAndOutputs(t *testing.T) {
	g := readPlanGuide(t)
	directory := t.TempDir()
	root := guideRoot(t, directory)
	t.Chdir(directory)
	document := map[string]any{}
	for _, name := range []string{"topology", "condition", "condition-binding", "evidence", "attacker-behavior", "participants", "objectives"} {
		t.Run(name, func(t *testing.T) {
			mergeGuideStep(t, document, guideYAML(t, g.block(t, name)))
			text, err := yaml.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			guideWrite(t, root, "guided-web-probe.sdl.yaml", string(text))
			result := guideCLI(t, []string{"semantic", "validate", "guided-web-probe.sdl.yaml"}, "")
			if result != (guideResult{0, g.block(t, "validate-output"), ""}) {
				t.Fatalf("intermediate guide step: %+v", result)
			}
		})
	}
	if !cmp.Equal(document, guideYAML(t, g.scenario)) {
		t.Fatal("guide steps do not reconstruct the corpus example")
	}
	compiled := guideCLI(t, []string{"semantic", "compile", "guided-web-probe.sdl.yaml", "--output", "json"}, "")
	if compiled.code != 0 || !strings.Contains(compiled.out, g.block(t, "compile-output")) {
		t.Fatalf("guide compile excerpt: %+v", compiled)
	}
	planned := guideCLI(t, []string{"processor", "plan", "guided-web-probe.sdl.yaml", "--format", "json"}, "")
	// The reference manifest has no capture offers; retain that refusal.
	if planned.code != 1 {
		t.Fatalf("planning invented capture support: %+v", planned)
	}
	guideWrite(t, root, "plan.json", planned.out)
	// #nosec G204 -- Execute the reviewed checkout's jq projection over its private plan.json.
	command := exec.CommandContext(t.Context(), "bash", "-eu", "-c", g.block(t, "plan-script"))
	output, err := command.CombinedOutput()
	if err != nil || string(output) != g.block(t, "plan-output") {
		t.Fatalf("guide plan projection: %v %s", err, output)
	}
}

func TestPublicPlanGuideDuplicateKeyAndParseBoundary(t *testing.T) {
	g := readPlanGuide(t)
	directory := t.TempDir()
	root := guideRoot(t, directory)
	t.Chdir(directory)
	guideWrite(t, root, "guided-web-probe.sdl.yaml", g.scenario+"\n"+g.block(t, "condition-binding"))
	args := []string{"semantic", "validate", "guided-web-probe.sdl.yaml"}
	result := guideCLI(t, args, "")
	if result.code != 1 || result.out+result.errors != g.block(t, "invalid-output") {
		t.Fatalf("duplicate-key example: %+v", result)
	}
	structured := guideCLI(t, append(args, "--output", "json"), "")
	if structured.code != 1 || guideReport(t, structured.out)["status"] != "invalid" ||
		strings.TrimSpace(g.block(t, "diagnostics-script")) != "raes semantic validate guided-web-probe.sdl.yaml --output json" {
		t.Fatalf("duplicate-key diagnostics: %+v", structured)
	}
	checkGuideFailureRow(t, g, "sdl.mapping_key_conflict", "Duplicate mapping key 'nodes'.")
	for _, text := range []string{g.scenario, strings.Replace(g.scenario, "        - web-down-at-end\n", "        - web-offline-at-end\n", 1)} {
		guideWrite(t, root, "guided-web-probe.sdl.yaml", text)
		parsed := guideCLI(t, []string{"semantic", "parse", "guided-web-probe.sdl.yaml"}, "")
		if parsed != (guideResult{0, g.block(t, "parse-output"), ""}) {
			t.Fatalf("parsing ran semantic validation: %+v", parsed)
		}
	}
	validated := guideCLI(t, args, "")
	if validated.code != 1 || validated.out != "validate: invalid\n" {
		t.Fatalf("semantic validation missed the broken assertion: %+v", validated)
	}
}

func checkGuideFailureRow(t *testing.T, g planGuide, code, message string) {
	t.Helper()
	if !strings.Contains(g.page, "| `"+code+"` | `"+message+"` |") {
		t.Fatalf("guide failure row %q is missing", code)
	}
}

func TestPublicPlanGuideCommonFailures(t *testing.T) {
	g := readPlanGuide(t)
	for _, row := range []struct{ name, old, replacement, code, message string }{
		{"missing-scope", "    scope_refs:\n      - nodes.web.services.http\n", "", "sdl.model.invalid", "evidence requirement must declare scope_refs or scope"},
		{"closed-value", "retention: run_lifetime", "retention: forever", "sdl.model.invalid", "retention must be one of: not_retained, run_lifetime, study_lifetime, archival, policy_defined, other"},
		{"undefined-condition", "      web-alive: operator\n", "      web-alive-check: operator\n", "sdl.validation", "Node 'web' references undefined condition 'web-alive-check'"},
		{"undeclared-action", "    actions:\n      - stop-web\n    initial_knowledge:", "    initial_knowledge:", "sdl.validation", "Objective 'take-web-offline' action 'stop-web' is not declared by agent 'red-agent'"},
		{"undefined-assertion", "        - web-down-at-end\n", "        - web-offline-at-end\n", "sdl.validation", "Objective 'take-web-offline' references undefined assertion 'web-offline-at-end' in success criteria"},
	} {
		t.Run(row.name, func(t *testing.T) {
			if strings.Count(g.scenario, row.old) != 1 {
				t.Fatal("refusal edit must change exactly one declaration")
			}
			directory := t.TempDir()
			root := guideRoot(t, directory)
			guideWrite(t, root, "guided-web-probe.sdl.yaml", strings.Replace(g.scenario, row.old, row.replacement, 1))
			t.Chdir(directory)
			result := guideCLI(t, []string{"semantic", "validate", "guided-web-probe.sdl.yaml"}, "")
			if result.code != 1 || result.out != "validate: invalid\n" || !strings.HasPrefix(result.errors, "error ["+row.code+"] ") {
				t.Fatalf("guide refusal: %+v", result)
			}
			checkGuideFailureRow(t, g, row.code, row.message)
		})
	}
}
