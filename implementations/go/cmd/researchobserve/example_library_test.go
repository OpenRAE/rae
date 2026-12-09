package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

const exampleSDLTestOperation = "admit-sdl-example"
const exampleExperimentTestOperation = "admit-experiment-example"
const exampleSDLTestEntry = "examples/main.sdl.yaml"
const exampleExperimentTestEntry = "examples/experiment.exp.yaml"

func TestExampleLibraryObserverSDLProjection(t *testing.T) {
	const clean = "name: example\nnodes: {app: {type: compute, resources: {ram: 1 GiB, cpu: 1}}}\n"
	const special = " a \x7f \u0085 \u2028 \u2029 \ufeff \ufffe \uffff 😀 b "
	for _, test := range []struct{ name, source, description string }{
		{"basic", clean, ""},
		{"yaml-core-date", clean + "description: 2026-02-30\n", "2026-02-30"},
		{"yaml-core-equals", clean + "description: =\n", "="},
		{"acyclic-alias", strings.Replace(clean, "name: example\n", "name: &text example\ndescription: *text\n", 1), "example"},
		{"unicode-scalar-round-trip", clean + `description: " a \x7f \x85 \L \P \uFEFF \uFFFE \uFFFF 😀 b "` + "\n", special},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := exampleSDLObserverInput("scenario", test.source)
			response := runCompletenessObservation(t, exampleSDLTestOperation, input)
			document := exampleObservedDocument(t, response)
			if document["name"] != "example" || test.description != "" && document["description"] != test.description {
				t.Errorf("name %q and description %q, want %q and %q", document["name"], document["description"], "example", test.description)
			}
			if diagnostics, ok := (*response.Result)["diagnostics"].([]any); !ok || len(diagnostics) != 0 {
				t.Errorf("diagnostics = %#v, want an empty array", (*response.Result)["diagnostics"])
			}
		})
	}
}

func TestExampleLibraryObserverTemplateProjectsOnlyAuthoredFields(t *testing.T) {
	const source = "template: raes-library-template\nbody: {name: scenario-test, description: 2026-02-30}\n"
	response := runCompletenessObservation(t, exampleSDLTestOperation, exampleSDLObserverInput("template", source))
	document := exampleObservedDocument(t, response)
	body, ok := document["body"].(map[string]any)
	if !ok || body["name"] != "scenario-test" || body["description"] != "2026-02-30" {
		t.Errorf("unexpected template body %#v", document["body"])
	}
	fields, ok := (*response.Result)["authored_fields"].([]any)
	if !ok || len(fields) != 2 || fields[0] != "template" || fields[1] != "body" {
		t.Errorf("authored_fields = %#v, want the two authored keys in source order", (*response.Result)["authored_fields"])
	}
}

func TestExampleLibraryObserverSDLAdvisory(t *testing.T) {
	const source = "name: advisory\nnodes:\n  vm:\n    type: compute\n"
	const message = "Node 'vm' is compute without 'resources'. This is valid SDL, but may be undeployable unless the backend supplies defaults."
	response := runCompletenessObservation(t, exampleSDLTestOperation, exampleSDLObserverInput("scenario", source))
	if got := exampleObservedDocument(t, response)["name"]; got != "advisory" {
		t.Errorf("document name = %q, want advisory", got)
	}
	diagnostics, ok := (*response.Result)["diagnostics"].([]any)
	if !ok || len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %#v, want one native advisory", (*response.Result)["diagnostics"])
	}
	diagnostic, ok := diagnostics[0].(map[string]any)
	if !ok || diagnostic["message"] != message {
		t.Errorf("diagnostic = %#v, want message %q", diagnostics[0], message)
	}
}

func TestExampleLibraryObserverRejectsBadSDL(t *testing.T) {
	tooDeep := strings.Repeat("[", 129) + "0" + strings.Repeat("]", 129)
	longInteger := strings.Repeat("1", 4301)
	for _, test := range []struct{ name, source string }{
		{"duplicate-key", "name: first\nname: second\n"},
		{"merge-key", "name: test\n<<: {description: hidden}\n"},
		{"explicit-tag", "name: !!str test\n"},
		{"cyclic-alias", "name: test\nvariables: &vars {self: *vars}\n"},
		{"invalid-sdl", "name: invalid\nnodes: [not-a-map]\n"},
		{"not-utf8", "name: \xff\n"},
		{"quoted-octal-is-a-string", "name: test\nconditions: {test: {interval: '0o36'}}\n"},
		{"nested-beyond-parser-limit", "name: test\nvariables: {n: " + tooDeep + "}\n"},
		{"integer-beyond-digit-limit", "name: test\nvariables: {n: " + longInteger + "}\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := runCompletenessObservation(t, exampleSDLTestOperation, exampleSDLObserverInput("scenario", test.source))
			exampleObservedRefusal(t, response, longInteger)
		})
	}
}

func TestExampleLibraryObserverSDLUsesOnlySuppliedFiles(t *testing.T) {
	const child = "examples/parts/module.yaml"
	const main = "name: root\nimports:\n- source: local:parts/module.yaml\n  namespace: demo\n  version: '>=1,<2'\n"
	for _, test := range []struct {
		name, source string
		supplyChild  bool
	}{
		{"local-import", main, true},
		{"missing-import", main, false},
		{"remote-import", strings.Replace(main, "local:parts/module.yaml", "oci://registry.invalid/demo/module:1", 1), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			sources := map[string][]byte{exampleSDLTestEntry: []byte(test.source)}
			if test.supplyChild {
				sources[child] = []byte("name: module\nmodule: {id: example/demo, version: '1.2', exports: {nodes: [web]}}\nnodes: {web: {type: compute}}\n")
			}
			response := runCompletenessObservation(t, exampleSDLTestOperation, map[string]any{
				"entry": exampleSDLTestEntry, "sources": sources, "kind": "scenario",
			})
			if test.supplyChild {
				if got := exampleObservedDocument(t, response)["name"]; got != "root" {
					t.Errorf("document name = %q, want root", got)
				}
				return
			}
			exampleObservedRefusal(t, response, "")
		})
	}
}

func TestExampleLibraryObserverExperimentAdmission(t *testing.T) {
	const limit = 64 * 1024
	const title = "title: TechVault smoke run\n"
	const turnOrder = "    turn_order: sequential\n"
	const description = "description: >-\n  Minimal deterministic design: five runs of the TechVault task to\n  smoke-test the apparatus before a full comparison sweep.\n"
	source := string(claimObserverFixture(t, "examples/experiments/techvault-smoke-run.exp.yaml"))
	if !strings.Contains(source, title) || !strings.Contains(source, turnOrder) || !strings.Contains(source, description) {
		t.Fatal("experiment fixture is missing the reference mutation anchors")
	}
	atLimit := source + "#" + strings.Repeat(" ", limit-len(source)-1)
	for _, test := range []struct {
		name, source string
		accept       bool
	}{
		{"accepted", source, true},
		{"at-byte-limit", atLimit, true},
		{"above-byte-limit", atLimit + " ", false},
		{"duplicate-key", strings.Replace(source, title, title+"title: Second title\n", 1), false},
		{"scalar-alias", strings.Replace(strings.Replace(source, title, "title: &text original\n", 1), description, "description: *text\n", 1), false},
		{"merge-key", strings.Replace(source, turnOrder, "    <<: {turn_order: sequential}\n", 1), false},
		{"invalid-date", strings.Replace(source, description, "description: 2026-02-30\n", 1), false},
		{"missing-task-ref", strings.Replace(source, "task_ref:", "omitted_task_ref:", 1), false},
		{"sdl-under-experiment-contract", "name: test\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := runCompletenessObservation(t, exampleExperimentTestOperation, map[string]any{
				"entry": exampleExperimentTestEntry, "sources": map[string][]byte{exampleExperimentTestEntry: []byte(test.source)},
			})
			if !test.accept {
				exampleObservedRefusal(t, response, "")
				return
			}
			document := exampleObservedDocument(t, response)
			if document["spec_id"] != "spec-techvault-smoke-run-v1" || document["schema_version"] != "experiment-authoring-input/v1" {
				t.Errorf("unexpected experiment document: %#v", document)
			}
		})
	}
}

func TestExampleLibraryObserverRejectsMalformedRequests(t *testing.T) {
	for _, test := range []struct{ name, operation, input string }{
		{"missing-kind", exampleSDLTestOperation, `{"entry":"a.yaml","sources":{"a.yaml":"e30="}}`},
		{"invalid-kind", exampleSDLTestOperation, `{"entry":"a.yaml","kind":"unrecognized","sources":{"a.yaml":"e30="}}`},
		{"extra-member", exampleExperimentTestOperation, `{"entry":"a.yaml","sources":{"a.yaml":"e30="},"task_path":"x.yaml"}`},
		{"duplicate-source", exampleSDLTestOperation, `{"entry":"a.yaml","kind":"scenario","sources":{"a.yaml":"e30=","a.yaml":"e30="}}`},
		{"invalid-base64", exampleExperimentTestOperation, `{"entry":"a.yaml","sources":{"a.yaml":"***"}}`},
		{"null-source", exampleExperimentTestOperation, `{"entry":"a.yaml","sources":{"a.yaml":null}}`},
		{"absolute-entry", exampleSDLTestOperation, `{"entry":"/a.yaml","kind":"scenario","sources":{"/a.yaml":"e30="}}`},
		{"parent-source", exampleSDLTestOperation, `{"entry":"a.yaml","kind":"scenario","sources":{"a.yaml":"e30=","../b.yaml":"e30="}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := fmt.Sprintf(`{"version":1,"operation":%q,"input":%s}`, test.operation, test.input)
			var stdout, stderr bytes.Buffer
			if code := run(t.Context(), strings.NewReader(request), &stdout, &stderr); code == 0 || stdout.Len() != 0 || stderr.Len() == 0 {
				t.Errorf("malformed request: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func exampleSDLObserverInput(kind, source string) map[string]any {
	return map[string]any{"entry": exampleSDLTestEntry, "kind": kind, "sources": map[string][]byte{exampleSDLTestEntry: []byte(source)}}
}

func exampleObservedDocument(t *testing.T, response claimObservedResponse) map[string]any {
	t.Helper()
	if response.Result == nil || response.Refusal != nil {
		t.Fatalf("result = %+v, refusal = %+v, want an admitted document", response.Result, response.Refusal)
	}
	document, ok := (*response.Result)["document"].(map[string]any)
	if !ok {
		t.Fatalf("document = %#v, want an object", (*response.Result)["document"])
	}
	return document
}

func exampleObservedRefusal(t *testing.T, response claimObservedResponse, suppressed string) {
	t.Helper()
	refusal := response.Refusal
	if response.Result != nil || refusal == nil || refusal.Code == "" || refusal.Message == "" ||
		!bytes.HasPrefix(refusal.Diagnostics, []byte("[")) {
		t.Fatalf("result = %+v, refusal = %+v, want a classified refusal with a diagnostics array", response.Result, refusal)
	}
	if suppressed != "" && (strings.Contains(refusal.Message, suppressed) || bytes.Contains(refusal.Diagnostics, []byte(suppressed))) {
		t.Error("refusal repeated the out-of-bounds input")
	}
}
