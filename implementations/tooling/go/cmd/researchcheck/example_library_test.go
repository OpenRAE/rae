package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const exampleCLITool = "example-library"
const exampleCLICatalog = "examples/library/catalog.yaml"
const exampleCLIScenario = "examples/library/templates/scenario/minimal-validated-scenario.yaml"
const exampleCLIExperiment = "examples/library/templates/run/seeded-run-plan.yaml"
const exampleCLIPattern = "examples/library/patterns/scenario-reference-integrity.yaml"
const exampleCLIScenarioName = "  name: library-scenario-template\n"
const exampleCLIWorked = "examples/scenarios/cross-backend-minimal.sdl.yaml"
const exampleCLIWorkedPath = "        path: " + exampleCLIWorked + "\n"
const exampleCLIValidation = "validation must be a non-empty list of mappings with non-empty command and expected strings"

func TestExampleLibraryCLIReference(t *testing.T) {
	repoRoot, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter != "" && !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
	}
	observer, digest := buildCompletenessCLIObserver(t, repoRoot)
	t.Setenv("PATH", t.TempDir())
	base := []string{"--tool", exampleCLITool, "--observer-path", observer, "--observer-sha256", digest}
	const missing = "missing " + exampleCLICatalog
	for _, test := range []struct {
		name, root, option, rule, path, text string
	}{
		{name: "accepted-json", root: repoRoot, option: "--json"},
		{name: "rejected-text", root: t.TempDir(), rule: "example-library-missing", path: exampleCLICatalog, text: missing},
		{name: "rejected-json", root: t.TempDir(), option: "--json", rule: "example-library-missing", path: exampleCLICatalog, text: missing},
	} {
		t.Run(test.name, func(t *testing.T) {
			exampleCheckCLI(t, base, repoRoot, interpreter, test.root, test.option, exampleCLIExpectation{test.rule, test.path, test.text, 1})
		})
	}
}

func TestExampleLibraryCLIReferenceRegressions(t *testing.T) {
	repoRoot, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter != "" && !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
	}
	observer, digest := buildCompletenessCLIObserver(t, repoRoot)
	t.Setenv("PATH", t.TempDir())
	base := []string{"--tool", exampleCLITool, "--observer-path", observer, "--observer-sha256", digest}
	for _, test := range []struct {
		name, path, old, new, rule, message string
		compareLive                         bool
	}{
		{"wrong-requirement", exampleCLICatalog, "requirement_refs: [AUT-806]\n", "requirement_refs: [OTHER-001]\n", "requirement-ref", "requirement_refs must include AUT-806", true},
		{"pattern-surface-mismatch", exampleCLIPattern, "surface: scenario\n", "surface: workflow\n", "pattern-surface", "pattern surface must match catalog surface 'scenario'; got 'workflow'", true},
		{"missing-validation", exampleCLIScenario, "\nvalidation:\n", "\nunused_validation:\n", "template-field", "missing required template field: validation", true},
		{"empty-validation", exampleCLIScenario, "\nvalidation:\n", "\nvalidation: []\nunused_validation:\n", "template-validation", exampleCLIValidation, false},
		{"validation-not-a-list", exampleCLIScenario, "\nvalidation:\n", "\nvalidation: validate-input\nunused_validation:\n", "template-validation", exampleCLIValidation, false},
		{"validation-step-not-a-mapping", exampleCLIScenario, "\nvalidation:\n", "\nvalidation: [validate-input]\nunused_validation:\n", "template-validation", exampleCLIValidation, false},
		{"missing-expected", exampleCLIScenario, "    expected: Exits 0", "    unchecked: Exits 0", "template-validation", exampleCLIValidation, false},
		{"blank-command", exampleCLIScenario, "\nvalidation:\n", "\nvalidation: [{command: '  ', expected: 'exits 0'}]\nunused_validation:\n", "template-validation", exampleCLIValidation, false},
		{"invalid-interval", exampleCLIScenario, "      interval: 30\n", "      interval: '0o36'\n", "template-body", "interval must be an integer", true},
		{"sdl-duplicate-key", exampleCLIScenario, exampleCLIScenarioName, exampleCLIScenarioName + exampleCLIScenarioName, "parse", "sdl.mapping_key_conflict", true},
		{"sdl-merge-key", exampleCLIScenario, exampleCLIScenarioName, "  <<: {name: hidden}\n" + exampleCLIScenarioName, "parse", "sdl.noncanonical_merge", false},
		{"sdl-explicit-tag", exampleCLIScenario, exampleCLIScenarioName, "  name: !!str library-scenario-template\n", "parse", "Explicit YAML tags", false},
		{"experiment-duplicate-key", exampleCLIExperiment, "  title: Seeded run plan\n", "  title: Seeded run plan\n  title: Second title\n", "parse", "", false},
		{"experiment-alias", exampleCLIExperiment, "  title: Seeded run plan\n  description: Ten seeded runs of one task with sequential turns and a fixed step limit.\n", "  title: &text Seeded run plan\n  description: *text\n", "parse", "", false},
		{"experiment-merge-key", exampleCLIExperiment, "      turn_order: sequential\n", "      <<: {turn_order: sequential}\n", "parse", "", false},
		{"experiment-invalid-date", exampleCLIExperiment, "  title: Seeded run plan\n", "  title: 2026-02-30\n", "parse", "", false},
		{"experiment-missing-task-ref", exampleCLIExperiment, "  task_ref:\n", "  unrelated:\n", "template-body", "template body is not a valid experiment-authoring-input-v1 document", true},
		{"worked-path-traversal", exampleCLICatalog, exampleCLIWorkedPath, "        path: ../worked.sdl.yaml\n", "path", "path must be repo-relative: ../worked.sdl.yaml", true},
		{"worked-path-missing", exampleCLICatalog, exampleCLIWorkedPath, "        path: examples/missing.sdl.yaml\n", "path-missing", "referenced path does not exist: examples/missing.sdl.yaml", false},
		{"worked-undeclared-section", exampleCLICatalog, "        sdl_sections: [nodes, infrastructure]\n", "        sdl_sections: [nodes, stories]\n", "entry-sections", "sdl_sections of entry 'cross-backend-minimal' lists sections absent from the validated SDL: ['stories']", true},
		{"worked-duplicate-section", exampleCLICatalog, "        sdl_sections: [nodes, infrastructure]\n", "        sdl_sections: [nodes, nodes]\n", "entry-sections", "sdl_sections must be a non-empty list of distinct names", false},
		{"worked-invalid-section", exampleCLICatalog, "        sdl_sections: [nodes, infrastructure]\n", "        sdl_sections: [nodes, tasks]\n", "entry-sections", "sdl_sections names values that are not SDL sections: ['tasks']", false},
		{"experiment-contract-on-worked", exampleCLICatalog, exampleCLIWorkedPath, exampleCLIWorkedPath + "        contract: experiment-authoring-input-v1\n", "entry-contract", ".contract must be one of ['sdl-yaml/v1']", false},
		{"worked-advisory", exampleCLIWorked, "    resources:\n      ram: 1 GiB\n      cpu: 1\n", "", "worked-example-advisory", "worked example produced advisories: Node 'workload' is compute without 'resources'", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			root := exampleCLIFixture(t, repoRoot, test.path)
			exampleMutateCLIFile(t, root, test.path, test.old, test.new)
			reference := ""
			if test.compareLive {
				reference = interpreter
			}
			// The fixture deliberately leaves five surfaces and two entry lists empty.
			exampleCheckCLI(t, base, repoRoot, reference, root, "--json", exampleCLIExpectation{"example-library-" + test.rule, exampleCLIFindingPath(test.name, test.path), test.message, 8})
		})
	}
}

func exampleCLIFindingPath(name, editedPath string) string {
	switch name {
	case "worked-path-traversal":
		return "../worked.sdl.yaml"
	case "worked-path-missing":
		return "examples/missing.sdl.yaml"
	case "worked-undeclared-section":
		return exampleCLIWorked
	default:
		return editedPath
	}
}

func exampleCLIFixture(t *testing.T, repoRoot, editedPath string) string {
	t.Helper()
	const catalogHeader = `library: raes-example-pattern-library
version: 1
requirement_refs: [AUT-806]
source_refs: []
surfaces:
`
	const surfaceBody = `    summary: A focused fixture for the example library policy check.
    worked_examples: []
    templates: []
    patterns: []
`
	artifact := editedPath
	if artifact == exampleCLICatalog {
		artifact = exampleCLIWorked
	}
	surface, list, id, metadata := exampleCLIFixtureVariant(artifact)
	entry := "    " + list + ":\n" +
		"      - id: " + id + "\n" +
		"        path: " + artifact + "\n" +
		"        limits: [Policy fixture only.]\n" + metadata
	catalog := catalogHeader + "  " + surface + ":\n" + strings.Replace(surfaceBody, "    "+list+": []\n", entry, 1)
	source, err := os.ReadFile(filepath.Join(repoRoot, artifact)) // #nosec G304 -- Fixed source artifact selected by the test table.
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	semanticCLISeed(t, root, artifact, string(source))
	semanticCLISeed(t, root, exampleCLICatalog, catalog)
	return root
}

func exampleCLIFixtureVariant(artifact string) (surface, list, id, metadata string) {
	const sdlAuthor = "        intended_user: sdl-author\n"
	const validated = "        validation_status: validated\n"
	const nodes = "        sdl_sections: [nodes]\n"
	switch artifact {
	case exampleCLIExperiment:
		return "run", "templates", "seeded-run-plan", validated + "        contract: experiment-authoring-input-v1\n        intended_user: experiment-author\n"
	case exampleCLIPattern:
		return "scenario", "patterns", "scenario-reference-integrity", sdlAuthor + "        validation_status: guidance\n" + nodes
	case exampleCLIScenario:
		return "scenario", "templates", "minimal-validated-scenario", sdlAuthor + validated + nodes
	default:
		return "scenario", "worked_examples", "cross-backend-minimal", sdlAuthor + validated + "        sdl_sections: [nodes, infrastructure]\n"
	}
}

func exampleMutateCLIFile(t *testing.T, root, path, old, replacement string) {
	t.Helper()
	original, err := os.ReadFile(filepath.Join(root, path)) // #nosec G304 -- Fixed, copied fixture selected by the test table.
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(original), old) != 1 {
		t.Fatalf("expected one mutation anchor %q in %s", old, path)
	}
	semanticCLISeed(t, root, path, strings.Replace(string(original), old, replacement, 1))
}

type exampleCLIExpectation struct {
	rule, path, message string
	findingCount        int
}
type exampleCLIExecution struct {
	code           int
	stdout, stderr string
}

func exampleCheckCLI(t *testing.T, base []string, repoRoot, interpreter, root, option string, expected exampleCLIExpectation) {
	t.Helper()
	args := append(append([]string{}, base...), "--repo-root", root)
	var options []string
	if option != "" {
		options = append(options, option)
	}
	var stdout, stderr bytes.Buffer
	code := run(append(args, options...), &stdout, &stderr)
	if interpreter != "" {
		exampleCompareCLIReference(t, repoRoot, interpreter, root, options, exampleCLIExecution{code, stdout.String(), stderr.String()})
	}
	if expected.rule == "" {
		if code != 0 || stdout.Len() != 0 || stderr.Len() != 0 {
			t.Errorf("exit %d, stdout %q, stderr %q, want exit 0 and silence", code, stdout.String(), stderr.String())
		}
		return
	}
	if code != 1 {
		t.Errorf("exit %d, want exit 1", code)
	}
	if option == "" {
		want := "[" + expected.rule + "] " + expected.path + ": " + expected.message + "\n"
		if stdout.Len() != 0 || stderr.String() != want {
			t.Errorf("stdout %q, stderr %q, want empty stdout and stderr %q", stdout.String(), stderr.String(), want)
		}
		return
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr %q, want silence", stderr.String())
	}
	exampleCheckJSONFinding(t, stdout.Bytes(), expected.rule, expected.path, expected.message, expected.findingCount)
}

func exampleCheckJSONFinding(t *testing.T, stdout []byte, rule, path, message string, findingCount int) {
	t.Helper()
	var findings []map[string]string
	if err := json.Unmarshal(stdout, &findings); err != nil {
		t.Fatalf("invalid findings %q: %v", stdout, err)
	}
	matches := 0
	for _, finding := range findings {
		if len(finding) == 3 && finding["rule_id"] == rule && finding["path"] == path &&
			finding["message"] != "" && strings.Contains(finding["message"], message) {
			matches++
		}
	}
	if len(findings) != findingCount || matches != 1 {
		t.Errorf("findings = %#v, want %d findings including one %q at %q with message containing %q", findings, findingCount, rule, path, message)
	}
}

func exampleCompareCLIReference(t *testing.T, repoRoot, interpreter, root string, options []string, observed exampleCLIExecution) {
	t.Helper()
	script := filepath.Join(repoRoot, "tools/check_example_library.py")
	wantCode, wantOut, wantErr := semanticRunPython(t, interpreter, script, root, options)
	if observed.code != wantCode || observed.stderr != wantErr {
		t.Errorf("Go exit %d and stderr %q, Python exit %d and stderr %q", observed.code, observed.stderr, wantCode, wantErr)
	}
	if len(options) != 0 && wantOut != "" {
		semanticCompareJSON(t, observed.stdout, wantOut)
	} else if observed.stdout != wantOut {
		t.Errorf("Go stdout %q, Python stdout %q", observed.stdout, wantOut)
	}
}
