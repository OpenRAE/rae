package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"go.yaml.in/yaml/v3"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
	"github.com/OpenRAE/rae/implementations/go/runtime/command"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type guideResult struct {
	code        int
	out, errors string
}

func guideRoot(t *testing.T, path string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	return root
}

func guideRead(t *testing.T, root *os.Root, path string) string {
	t.Helper()
	data, err := root.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func guideWrite(t *testing.T, root *os.Root, path, text string) {
	t.Helper()
	if err := root.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func guideCLI(t *testing.T, args []string, input string) guideResult {
	t.Helper()
	var out, diagnostics bytes.Buffer
	code := command.Run(t.Context(), args, authoring.Streams{In: strings.NewReader(input), Out: &out, Err: &diagnostics}, "1.2.3")
	return guideResult{code, out.String(), diagnostics.String()}
}

func guideBlocks(text, language string) []string {
	pattern := regexp.MustCompile("(?s)```" + regexp.QuoteMeta(language) + "\n(.*?)```")
	var result []string
	for _, block := range pattern.FindAllStringSubmatch(text, -1) {
		result = append(result, block[1])
	}
	return result
}

func guideSection(t *testing.T, text, heading string) string {
	t.Helper()
	_, section, found := strings.Cut(text, "## "+heading+"\n")
	if !found {
		t.Fatalf("guide section %q is missing", heading)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	return section
}

func guideConsole(t *testing.T, root *os.Root, text string) guideResult {
	t.Helper()
	var result guideResult
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\\\n", " "), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "raes ") {
			result = guideEdit(t, line)
			continue
		}
		command, output, _ := strings.Cut(line, " > ")
		command, input, _ := strings.Cut(command, " < ")
		var source string
		if input != "" {
			source = guideRead(t, root, strings.TrimSpace(input))
		}
		result = guideCLI(t, strings.Fields(command)[1:], source)
		if output != "" {
			guideWrite(t, root, strings.TrimSpace(output), result.out)
		}
	}
	return result
}

func guideEdit(t *testing.T, line string) guideResult {
	t.Helper()
	if !strings.HasPrefix(line, "sed ") && !strings.HasPrefix(line, "mv ") {
		t.Fatalf("uncovered tutorial command: %s", line)
	}
	// #nosec G204 -- Execute only the reviewed checkout tutorial's sed/mv lines in t.TempDir.
	command := exec.CommandContext(t.Context(), "bash", "-eu", "-c", line)
	var out, diagnostics bytes.Buffer
	command.Stdout, command.Stderr = &out, &diagnostics
	if err := command.Run(); err != nil {
		t.Fatalf("tutorial edit: %v %s", err, diagnostics.String())
	}
	return guideResult{0, out.String(), diagnostics.String()}
}

func guideReport(t *testing.T, text string) map[string]any {
	t.Helper()
	var report map[string]any
	if err := json.Unmarshal([]byte(text), &report); err != nil {
		t.Fatal(err)
	}
	return report
}

func guideYAML(t *testing.T, text string) map[string]any {
	t.Helper()
	var document map[string]any
	if err := yaml.Unmarshal([]byte(text), &document); err != nil {
		t.Fatal(err)
	}
	return document
}

func guideMap(t *testing.T, value any) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("expected a guide document object, found %T", value)
	}
	return object
}

func guideScenario(t *testing.T, text string) map[string]any {
	t.Helper()
	scenario, err := sdl.Parse([]byte(text), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	return scenario.Document()
}

func TestPublicCLIGuideSamples(t *testing.T) {
	repo := guideRoot(t, "../../../..")
	page, _, found := strings.Cut(guideRead(t, repo, "docs/public/guides/cli.md"), "## Check the Go port in a checkout\n")
	if !found {
		t.Fatal("checkout examples need their separate parity test")
	}
	directory := t.TempDir()
	root := guideRoot(t, directory)
	guideWrite(t, root, "scenario.sdl.yaml", guideRead(t, repo, "docs/public/_static/examples/first-scenario.sdl.yaml"))
	guideWrite(t, root, "operation-status.json", guideRead(t, repo, "contracts/fixtures/control-plane/operation-status-v1/valid/succeeded.json"))
	t.Chdir(directory)
	var operations []string
	for _, block := range guideBlocks(page, "console") {
		result := guideConsole(t, root, block)
		if result.code != 0 {
			t.Fatalf("guide command: %+v", result)
		}
		if strings.Contains(block, "--output json") && guideReport(t, result.out)["status"] != "success" {
			t.Fatalf("guide command did not succeed: %s", result.out)
		}
		operations = append(operations, strings.Fields(block)[2])
	}
	if !slices.Equal(operations, []string{"--help", "parse", "validate", "normalize", "compile", "transform"}) {
		t.Fatalf("guide coverage changed: %v", operations)
	}
}

func TestPublicFirstScenarioLearningAndFormat(t *testing.T) {
	repo := guideRoot(t, "../../../..")
	page := guideRead(t, repo, "docs/public/tutorials/first-scenario.md")
	directory := t.TempDir()
	root := guideRoot(t, directory)
	guideWrite(t, root, "first-scenario.sdl.yaml", guideRead(t, repo, "docs/public/_static/examples/first-scenario.sdl.yaml"))
	t.Chdir(directory)
	before, _, _ := strings.Cut(page, "## Check the file format\n")
	var results []guideResult
	for _, block := range guideBlocks(before, "console") {
		results = append(results, guideConsole(t, root, block))
	}
	want := []guideResult{{0, "validate: success\n", ""}, {0, "", ""},
		{1, "validate: invalid\n", "error [sdl.validation] SDL semantic validation reported errors.\n"},
		{0, "", ""}, {0, "validate: success\n", ""}}
	if !slices.Equal(results, want) {
		t.Fatalf("learning steps: %+v", results)
	}
	checkTutorialFormat(t, root, page)
	document := guideScenario(t, guideRead(t, root, "first-scenario.sdl.yaml"))
	canonical := guideScenario(t, guideRead(t, root, "canonical.sdl.yaml"))
	if !cmp.Equal(document, canonical) {
		t.Fatal("formatting changed the authored document")
	}
	nodes := guideMap(t, document["nodes"])
	resources := guideMap(t, guideMap(t, nodes["web"])["resources"])
	infrastructure := guideMap(t, document["infrastructure"])
	links := guideMap(t, infrastructure["web"])["links"]
	advisories, _ := document["advisories"].([]any)
	if fmt.Sprint(resources["ram"]) != "4294967296" || !cmp.Equal(links, []any{"lab-network"}) || len(advisories) != 0 {
		t.Fatalf("tutorial lost its intended edit or reference repair: %v", document)
	}
	inspection := guideBlocks(guideSection(t, page, "Inspect the admitted declarations"), "console")
	if len(inspection) != 1 {
		t.Fatal("tutorial inspection needs one command")
	}
	result := guideConsole(t, root, inspection[0])
	report := guideReport(t, result.out)
	payload := guideMap(t, report["payload"])
	if result.code != 0 || result.errors != "" || report["status"] != "success" || payload["scenario_name"] != document["name"] || payload["declaration_count"] != float64(5) {
		t.Fatalf("tutorial inspection: %+v", result)
	}
}

func checkTutorialFormat(t *testing.T, root *os.Root, page string) {
	t.Helper()
	section := guideSection(t, page, "Check the file format")
	parts := regexp.MustCompile("(?s)```console\n(.*?)```").FindAllStringSubmatchIndex(section, -1)
	if len(parts) != 2 {
		t.Fatal("tutorial must check and then repair formatting")
	}
	for i, part := range parts {
		end := len(section)
		if i+1 < len(parts) {
			end = parts[i+1][0]
		}
		statement := section[part[1]:end]
		codes := regexp.MustCompile("exits with code `(\\d+)`").FindAllStringSubmatch(statement, -1)
		if len(codes) != 1 {
			t.Fatal("tutorial format step needs its exact exit code")
		}
		code, err := strconv.Atoi(codes[0][1])
		if err != nil {
			t.Fatal(err)
		}
		var diagnostics string
		if outputs := guideBlocks(statement, "text"); len(outputs) == 1 {
			diagnostics = outputs[0]
		}
		result := guideConsole(t, root, section[part[2]:part[3]])
		if result != (guideResult{code, "", diagnostics}) || i == len(parts)-1 && code != 0 {
			t.Fatalf("format step: %+v, want exit=%d diagnostics=%q", result, code, diagnostics)
		}
	}
}
