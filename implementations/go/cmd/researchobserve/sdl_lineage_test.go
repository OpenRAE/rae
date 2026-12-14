package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const lineageObservation = "runtime-families"

type lineageFamilyFixture struct {
	Collection string                 `json:"collection"`
	Identity   string                 `json:"identity"`
	Children   []lineageFamilyFixture `json:"children"`
}

func TestSDLLineageObserverRuntimeFamiliesReference(t *testing.T) {
	data := claimObserverFixture(t, "implementations/go/internal/contract/sdlrules/testdata/runtime-inventory.json")
	var reference struct {
		Collections []lineageFamilyFixture `json:"Collections"`
	}
	if err := json.Unmarshal(data, &reference); err != nil {
		t.Fatal(err)
	}
	if len(reference.Collections) != 17 {
		t.Fatal("incomplete independent runtime collection fixture")
	}
	response := runCompletenessObservation(t, lineageObservation, map[string]any{})
	if response.Result == nil || len(*response.Result) != 1 {
		t.Fatalf("expected runtime_families result, got %+v", response)
	}
	want, err := json.Marshal(lineageFamilyArrays(reference.Collections))
	if err != nil {
		t.Fatal(err)
	}
	var expected any
	if err := json.Unmarshal(want, &expected); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(expected, (*response.Result)["runtime_families"]); diff != "" {
		t.Errorf("runtime family records (-reference +observer):\n%s", diff)
	}
}

func lineageFamilyArrays(values []lineageFamilyFixture) []lineageFamilyFixture {
	if values == nil {
		return []lineageFamilyFixture{}
	}
	for i := range values {
		values[i].Children = lineageFamilyArrays(values[i].Children)
	}
	return values
}

func TestSDLLineageObserverRejectsNonemptyRuntimeInput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	request := `{"version":1,"operation":"runtime-families","input":{"collection":"accounts"}}`
	if code := run(t.Context(), strings.NewReader(request), &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "empty input") {
		t.Errorf("runtime request with an override: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestSDLLineageObserverAdmitsAndRefusesLedgerFixtures(t *testing.T) {
	const contract = "sdl-lineage-ledger-v1"
	const ledger = "contracts/provenance/sdl-lineage-ledger-v2.json"
	const unpinned = "contracts/fixtures/provenance/sdl-lineage-ledger-v1/invalid/unpinned-git-source.json"
	data := claimObserverFixture(t, ledger)
	badNotice := bytes.Replace(data, []byte(`"notice_decision": "required_included"`), []byte(`"notice_decision": "unknown"`), 1)
	if bytes.Equal(badNotice, data) {
		t.Fatal("notice case must change the ledger")
	}
	for _, tc := range []struct {
		name  string
		doc   []byte
		admit bool
	}{
		{"current-ledger", data, true},
		{"short-revision", claimObserverFixture(t, unpinned), false},
		{"notice-decision-conflict", badNotice, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := observeCompletenessFixture(t, contract, "valid", tc.doc)
			if tc.admit {
				if response.Result == nil || len(*response.Result) != 0 {
					t.Errorf("ledger should admit with an empty result: %+v", response)
				}
				return
			}
			if response.Refusal == nil || response.Refusal.Code == "" || response.Refusal.Message == "" || !bytes.HasPrefix(response.Refusal.Diagnostics, []byte("[")) {
				t.Errorf("invalid ledger should return a structured refusal: %+v", response)
			}
		})
	}
}
