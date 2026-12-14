package authoring

import (
	"encoding/json"
	"maps"
	"os"
	"strings"
	"testing"
)

func TestResearchModelPathChecksNativeFieldsWithRetainedRegistryAndProse(t *testing.T) {
	parser := operationParser(t)
	const path = "nodes.*.features[]"
	root, err := os.OpenRoot("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	registry, err := root.ReadFile("implementations/go/cmd/researchobserve/sdl_reference_edges.json")
	if err != nil {
		t.Fatal(err)
	}
	prose, err := root.ReadFile("specs/sdl/references.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(registry), path) || !strings.Contains(string(prose), path) {
		t.Fatal("the regression must retain both registered and catalogued source paths")
	}
	if !parser.ResearchModelPath(path) {
		t.Fatal("current native model lost its source field")
	}
	changed := *parser
	changed.schemas = maps.Clone(parser.schemas)
	schema := maps.Clone(parser.schemas[authoringContract])
	definitions := maps.Clone(object(schema["$defs"]))
	node := maps.Clone(object(definitions["Node"]))
	properties := maps.Clone(object(node["properties"]))
	delete(properties, "features")
	node["properties"] = properties
	definitions["Node"] = node
	schema["$defs"] = definitions
	changed.schemas[authoringContract] = schema
	if changed.ResearchModelPath(path) {
		t.Fatal("registry and prose hid a removed nested native model field")
	}
}

func TestResearchModelPathTraversesEveryRegisteredReference(t *testing.T) {
	parser := operationParser(t)
	root, err := os.OpenRoot("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	raw, err := root.ReadFile("implementations/go/cmd/researchobserve/sdl_reference_edges.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Source string `json:"source"`
	}
	if err = json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if !parser.ResearchModelPath(row.Source) {
			t.Errorf("current native model does not traverse %s", row.Source)
		}
	}
	for _, path := range []string{"nodes.*.missing", "nodes.*.source.missing", "nodes.$key", "nodes.*.$key.extra", "instantiation_provenance", "nodes."} {
		if parser.ResearchModelPath(path) {
			t.Errorf("non-model path admitted: %s", path)
		}
	}
}

func TestResearchModelPathDoesNotGivePresentationOrderValidationAuthority(t *testing.T) {
	parser := operationParser(t)
	changed := *parser
	changed.layouts = maps.Clone(parser.layouts)
	shared := maps.Clone(parser.layouts[sharedLayoutKey])
	node := shared["#/$defs/Node"]
	node.Fields = nil
	shared["#/$defs/Node"] = node
	changed.layouts[sharedLayoutKey] = shared
	if !changed.ResearchModelPath("nodes.*.features[]") {
		t.Fatal("presentation order must not remove a native construction field")
	}
}
