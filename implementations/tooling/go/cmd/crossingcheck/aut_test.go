package main

import (
	"bytes"
	"testing"
)

func TestAUTStrictReferenceGrammar(t *testing.T) {
	for _, raw := range []string{
		"", "des (0, 0, 0)\n", "des (0, 1, 1)\n(0,\"tau\",0)\n",
		"des (0, 1, 1)\n(0,\"crossing.request\",1)\n",
		"des (0, 2, 1)\n(0,\"crossing.request\",0)\n(0,\"crossing.request\",0)\n",
		"des (0, 1, 1)\n(0,\"error.secret\",0)\n", "des (0, 0, 1)\né",
	} {
		if _, err := parseAUT([]byte(raw), singleVisible(), 4096, 2<<20); err == nil {
			t.Fatalf("accepted invalid AUT %q", raw)
		}
	}
	if _, err := parseAUT(bytes.Repeat([]byte("x"), 65537), singleVisible(), 512, 65536); err == nil {
		t.Fatal("accepted byte overflow")
	}
	for _, side := range []string{"abstract", "concrete"} {
		g, err := singleModel(t.Context(), side, 4096)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := renderAUT(len(g.States), g.Edges, singleVisible(), 4096, 2<<20)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := parseAUT(raw, singleVisible(), 4096, 2<<20)
		if err != nil || parsed.States != len(g.States) || len(parsed.Edges) != len(g.Edges) {
			t.Fatal("AUT readback differs", err)
		}
	}
	if _, err := renderAUT(1, []edge{{0, "runtime.error", 0}}, singleVisible(), 4096, 2<<20); err == nil {
		t.Fatal("hid undeclared label")
	}
}

func TestSemanticErrorsAndNativeTauCannotBeHidden(t *testing.T) {
	for _, label := range []string{"error", "tau", "internal", "internal.unregistered"} {
		if _, err := renderAUT(1, []edge{{0, label, 0}}, singleVisible(), 4096, 2<<20); err == nil {
			t.Fatal("undeclared label became a hidden transition")
		}
	}
}
