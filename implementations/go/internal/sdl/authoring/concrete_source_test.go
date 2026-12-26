package authoring

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// The concrete document gives an unnamed service its empty default name.
func TestInstantiationKeepsUnnamedServices(t *testing.T) {
	parser := operationParser(t)
	for _, services := range []string{"[{port: 80}]", "[{port: 80}, {port: 443, name: api}]", "[{port: 8080}, {port: 80}]"} {
		document := operationDocument(t, parser, "name: unnamed\nnodes:\n  first: {type: compute, os: linux, services: "+services+"}\n")
		instantiated, err := parser.Instantiate(document, nil, "")
		if err != nil {
			t.Fatalf("%s: %v", services, err)
		}
		if !bytes.Contains(instantiated.JSON(), []byte(`"name":""`)) {
			t.Errorf("%s: the concrete document has no unnamed service", services)
		}
		if _, err = parser.AdmitInstantiated(instantiated.JSON()); err != nil {
			t.Errorf("%s: the concrete document is not admitted again: %v", services, err)
		}
	}
}

// Authored text cannot state the empty name, and concrete text cannot carry
// an identifier that its models refuse.
func TestServiceNamesKeepTheirAuthoredRules(t *testing.T) {
	parser := operationParser(t)
	source := "name: unnamed\nnodes:\n  first: {type: compute, os: linux, services: [{port: 80, name: %s}]}\n"
	for _, name := range []string{`""`, "Not Portable"} {
		if _, err := parser.Decode(Request{Source: fmt.Appendf(nil, source, name)}); err == nil {
			t.Errorf("authored service name %s was admitted", name)
		}
	}
	instantiated, err := parser.Instantiate(operationDocument(t, parser, fmt.Sprintf(source, "api")), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(instantiated.JSON()), `"name":"api"`, `"name":"Not Portable"`, 1)
	if _, err = parser.AdmitInstantiated([]byte(changed)); err == nil {
		t.Error("a concrete document with an invalid service name was admitted")
	}
}

// Defaults and provenance make the concrete document larger than its source.
// The composed byte limit bounds it, not the token limits of authored text.
func TestInstantiationAdmitsADenseSource(t *testing.T) {
	const nodes, variables = 32, 50
	var source strings.Builder
	source.WriteString("name: dense\nnodes:\n")
	for node := range nodes {
		fmt.Fprintf(&source, "  node-%d:\n    type: compute\n    runtime:\n      environment:\n", node)
		for index := range variables {
			fmt.Fprintf(&source, "      - {name: MODE_%d, value: fixture, value_classification: plain, provenance: runtime, source: fixture}\n", index)
		}
	}
	parser := operationParser(t)
	if _, err := parser.Instantiate(operationDocument(t, parser, source.String()), nil, ""); err != nil {
		t.Fatal(err)
	}
}
