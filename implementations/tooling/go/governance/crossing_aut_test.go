package governance

import (
	"bytes"
	"strings"
	"testing"
)

func TestCrossingAUTRefusesMalformedAndOverBudgetInputs(t *testing.T) {
	for _, raw := range []string{"", "des (0, 0, 0)\n", "des (1, 0, 1)\n", "des (0, 1, 1)\n", "des (0, 1, 1)\n(0,\"tau\",0)\n", "des (0, 1, 1)\n(0,\"error\",0)\n", "des (0, 1, 1)\n(0,\"internal\",1)\n", "des (0, 2, 1)\n(0,\"internal\",0)\n(0,\"internal\",0)\n", "des (0, 0, 1)\né"} {
		if _, err := parseCrossingAUT([]byte(raw), false, 4096, 2<<20); err == nil {
			t.Fatalf("unsafe AUT accepted: %q", raw)
		}
	}
	valid := []byte("des (0, 1, 1)\n(0,\"crossing.observation\",0)\n")
	if _, err := parseCrossingAUT(valid, false, 1, len(valid)-1); err == nil {
		t.Fatal("byte ceiling ignored")
	}
	if _, err := parseCrossingAUT([]byte("des (0, 0, 2)\n"), false, 1, 100); err == nil {
		t.Fatal("state ceiling ignored")
	}
	if _, err := parseCrossingAUT(bytes.ReplaceAll(valid, []byte("\n"), []byte("\r\n")), false, 1, 100); err != nil {
		t.Fatal(err)
	}
}

func TestCrossingAUTProjectsOnlyDeclaredInternalLabels(t *testing.T) {
	graph, err := buildCrossingGraph(false, true, 4096)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := renderCrossingAUT(graph, false, 4096, 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseCrossingAUT(encoded, false, 4096, 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.states) != len(graph.states) || parsed.initial != 0 || !strings.Contains(string(encoded), "crossing.observation") || strings.Contains(string(encoded), "internal.validate") {
		t.Fatal("projection changed the visible carrier")
	}
	graph.edges = append(graph.edges, crossingEdge{0, "error", 0})
	if _, err = renderCrossingAUT(graph, false, 4096, 2<<20); err == nil {
		t.Fatal("undeclared label silently hidden")
	}
}
