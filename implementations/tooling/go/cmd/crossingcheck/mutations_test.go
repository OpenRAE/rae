package main

import (
	"bytes"
	"os"
	"testing"
)

func TestMutationExactReversibleReferenceDeltas(t *testing.T) {
	g, err := singleModel(t.Context(), "concrete", 4096)
	if err != nil {
		t.Fatal(err)
	}
	mutations, err := buildMutations(g)
	if err != nil {
		t.Fatal(err)
	}
	if len(mutations) != 5 {
		t.Fatal("wrong mutation inventory")
	}
	docs := map[string]any{}
	for _, m := range mutations {
		if err = validateDelta(g, m); err != nil {
			t.Fatal(err)
		}
		docs[m.ID] = mutationDocument(m)
		bad := m
		bad.Added = nil
		bad.Removed = nil
		if validateDelta(g, bad) == nil {
			t.Fatal("accepted empty delta")
		}
	}
	raw, err := encoded(docs)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/mutations.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, want) {
		t.Fatal("mutation declarations differ from Python")
	}
	checkCalibrationShapes(t)
}

func checkCalibrationShapes(t *testing.T) {
	t.Helper()
	var err error
	for _, c := range calibrations() {
		if len(c.Expected) != 4 {
			t.Fatal("missing calibration mode")
		}
		if _, err = parseAUT(c.Left, singleVisible(), 512, 65536); err != nil {
			t.Fatal(err)
		}
	}
}
