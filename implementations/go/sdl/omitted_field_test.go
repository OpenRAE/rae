package sdl_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type omittedFieldCase struct {
	Name           string          `json:"name"`
	Source         json.RawMessage `json:"source"`
	Explicitness   []string        `json:"explicitness"`
	SnapshotDigest string          `json:"snapshot_digest"`
}

func omittedFieldCases(t *testing.T) []omittedFieldCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/omitted-field-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []omittedFieldCase
	if err = json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("the reference has %d cases: %v", len(cases), err)
	}
	return cases
}

// A concrete scenario records no classification for a field that its
// constructor drops. The snapshot digest commits to that provenance.
func TestInstantiationDropsTheRecordsOfOmittedFields(t *testing.T) {
	for _, tc := range omittedFieldCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			scenario, err := sdl.Parse(tc.Source, sdl.DefaultParseOptions())
			if err != nil {
				t.Fatal(err)
			}
			instance, err := sdl.Instantiate(scenario, nil)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.Explicitness, explicitnessPaths(t, instance)); diff != "" {
				t.Error(diff)
			}
			if got, err := sdl.CanonicalDigest(instance); err != nil || got != tc.SnapshotDigest {
				t.Errorf("snapshot digest %s, %v; want %s", got, err, tc.SnapshotDigest)
			}
		})
	}
}

func explicitnessPaths(t *testing.T, instance sdl.InstantiatedScenario) []string {
	t.Helper()
	document, err := sdl.DocumentBytes(instance)
	if err != nil {
		t.Fatal(err)
	}
	var concrete struct {
		Provenance struct {
			Explicitness []struct {
				Path string `json:"model_path"`
			} `json:"explicitness"`
		} `json:"instantiation_provenance"`
	}
	if err = json.Unmarshal(document, &concrete); err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(concrete.Provenance.Explicitness))
	for _, record := range concrete.Provenance.Explicitness {
		paths = append(paths, record.Path)
	}
	return paths
}
