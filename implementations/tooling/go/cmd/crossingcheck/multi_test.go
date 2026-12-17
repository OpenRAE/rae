package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

func testDigest(raw []byte) string { v := sha256.Sum256(raw); return hex.EncodeToString(v[:]) }

func TestMultiReferenceClosureAndShards(t *testing.T) {
	for _, side := range []string{"abstract", "concrete"} {
		t.Run(side, func(t *testing.T) {
			checkMultiReference(t, side)
		})
	}
}

func TestMultiRetryPreservesResultsAndEffects(t *testing.T) {
	for _, side := range []string{"abstract", "concrete"} {
		g, err := multiModel(t.Context(), side, 100000)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range g.Edges {
			before, after := g.States[e.From], g.States[e.To]
			if before.HasIntent && before.Mode == "retry" && (before.Effects != after.Effects || before.Head != after.Head || before.Ledger != after.Ledger) {
				t.Fatal("retry changed retained state")
			}
			if after.Count > 2 || after.Head > 2 || after.Effects > 2 || after.Known >= 1<<after.Count {
				t.Fatal("state outside declared domain")
			}
		}
	}
}

func checkMultiReference(t *testing.T, side string) {
	t.Helper()
	g, err := multiModel(t.Context(), side, 100000)
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		States     int               `json:"states"`
		Edges      int               `json:"edges"`
		EdgeDigest string            `json:"edge_digest"`
		Maps       map[string]string `json:"maps"`
	}
	// #nosec G304 -- side is one of the two literal authority names in this test.
	raw, err := os.ReadFile("testdata/multi-" + side + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	if len(g.States) != reference.States || len(g.Edges) != reference.Edges {
		t.Fatal("multi closure differs", len(g.States), len(g.Edges))
	}
	edges, err := encoded(map[string]any{"edges": edgeRows(g.Edges)})
	if err != nil || testDigest(edges) != reference.EdgeDigest {
		t.Fatal("multi edge ordering differs", err)
	}
	maps, err := multiStateMaps(g, side)
	if err != nil {
		t.Fatal(err)
	}
	if len(maps) != len(reference.Maps) {
		t.Fatal("multi inventory differs")
	}
	for name, pin := range reference.Maps {
		if testDigest(maps[name]) != pin {
			t.Fatalf("multi state map differs: %s", name)
		}
	}
	if _, err = multiModel(t.Context(), side, 1); err == nil {
		t.Fatal("accepted graph exhaustion")
	}
}
