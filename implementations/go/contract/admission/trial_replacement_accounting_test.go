package admission

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type replacementAccountingVector struct {
	Name     string            `json:"name"`
	Root     json.RawMessage   `json:"root"`
	Plans    []json.RawMessage `json:"plans"`
	Runs     []json.RawMessage `json:"runs"`
	Receipts []json.RawMessage `json:"receipts"`
	Expected *struct {
		Analysis  []string `json:"analysis_run_ids"`
		Shortfall []string `json:"shortfall_entry_ids"`
		Exhausted []string `json:"exhausted_entry_ids"`
	} `json:"expected"`
}

func TestReplacementAccountingMatchesTheReference(t *testing.T) {
	file, err := os.Open("testdata/replacement-accounting.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	stream, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Cases []replacementAccountingVector `json:"cases"`
	}
	if err = json.NewDecoder(stream).Decode(&reference); err != nil {
		t.Fatal(err)
	}
	if len(reference.Cases) == 0 {
		t.Fatal("no accounting case")
	}
	owner := boundTestOwner(t)
	structural := schemaOnlyTestOwner(t, owner)
	for _, vector := range reference.Cases {
		t.Run(vector.Name, func(t *testing.T) { vector.check(t, owner, structural) })
	}
}

func (vector replacementAccountingVector) check(t *testing.T, owner *Validator, structural *validation.Validator) {
	t.Helper()
	values := func(id string, documents ...json.RawMessage) []validation.Value {
		t.Helper()
		result := make([]validation.Value, len(documents))
		for index, raw := range documents {
			value, err := structural.Validate(id, raw, ingress.Limits{MaxBytes: 32 << 20, MaxDepth: 64}, nil)
			if err != nil {
				t.Fatal(err)
			}
			result[index] = value
		}
		return result
	}
	root := values(trialPlanContract, vector.Root)[0]
	accounting, err := ReconcileReplacementTrials(owner, root, values(trialPlanContract, vector.Plans...), values(termExperimentRunV1, vector.Runs...), values(termTrialCleanupReceiptV1, vector.Receipts...))
	if vector.Expected == nil {
		if err == nil {
			t.Fatal("an incomplete lineage was accepted")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	analysis := []string{}
	for _, run := range accounting.AnalysisRuns {
		var document struct {
			ID string `json:"run_id"`
		}
		if err := json.Unmarshal(run.JSON(), &document); err != nil {
			t.Fatal(err)
		}
		analysis = append(analysis, document.ID)
	}
	if diff := cmp.Diff(vector.Expected.Analysis, analysis); diff != "" {
		t.Error("analysis runs", diff)
	}
	if diff := cmp.Diff(vector.Expected.Shortfall, append([]string{}, accounting.ShortfallEntryIDs...)); diff != "" {
		t.Error("shortfall", diff)
	}
	if diff := cmp.Diff(vector.Expected.Exhausted, append([]string{}, accounting.ExhaustedEntryIDs...)); diff != "" {
		t.Error("exhausted", diff)
	}
}
