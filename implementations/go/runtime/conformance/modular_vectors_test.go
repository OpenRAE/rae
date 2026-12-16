package conformance

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"strings"
	"testing"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type modularJudgmentVector struct {
	Name         string            `json:"name"`
	Obligation   string            `json:"obligation"`
	Participant  string            `json:"participant"`
	Evaluations  []map[string]any  `json:"evaluations"`
	Counts       map[string]int    `json:"counts"`
	Outcomes     map[string]string `json:"outcomes"`
	Observations []struct {
		EffectID     string   `json:"effect_id"`
		ReceiptRef   string   `json:"receipt_ref"`
		Disposition  string   `json:"disposition"`
		EvidenceRefs []string `json:"evidence_refs"`
	} `json:"observations"`
	Records map[string]struct {
		ID      string         `json:"id"`
		State   string         `json:"state"`
		Parent  *string        `json:"parent"`
		Payload map[string]any `json:"payload"`
		Inject  bool           `json:"inject"`
	} `json:"records"`
	Effect              bool     `json:"effect"`
	ParentStates        []string `json:"parent_states"`
	ParentIDs           []string `json:"parent_ids"`
	Refusals            int      `json:"refusals"`
	ExactReplays        int      `json:"exact_replays"`
	Reopened            bool     `json:"reopened"`
	ReplayedAfterReopen bool     `json:"replayed_after_reopen"`
	DuplicateStable     bool     `json:"duplicate_stable"`
	Audit               []struct {
		Action      string         `json:"action"`
		Target      string         `json:"target"`
		Reason      string         `json:"reason"`
		Allowed     bool           `json:"allowed"`
		OperationID string         `json:"operation_id"`
		Details     map[string]any `json:"details"`
	} `json:"audit"`
	Resolutions []struct {
		Parent  string         `json:"parent"`
		Request map[string]any `json:"request"`
	} `json:"resolutions"`
	IntegritySlots [][2]string `json:"integrity_slots"`
	Accepted       bool        `json:"accepted"`
	Negative       bool        `json:"negative"`
}

func readModularJudgments(t *testing.T) []modularJudgmentVector {
	t.Helper()
	file, err := os.Open("testdata/modular-judgment-vectors.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	compressed, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := compressed.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	var vectors []modularJudgmentVector
	decoder := json.NewDecoder(compressed)
	decoder.UseNumber()
	if err = decoder.Decode(&vectors); err != nil {
		t.Fatal(err)
	}
	return vectors
}
func (v modularJudgmentVector) measurement() *modularMeasurement {
	measured := newModularMeasurement()
	measured.evaluations = v.Evaluations
	measured.counts.calls = v.Counts
	measured.outcomes = v.Outcomes
	for _, observation := range v.Observations {
		measured.observations = append(measured.observations, portable.ModularOwnerObservation{EffectID: observation.EffectID, ReceiptRef: observation.ReceiptRef, Disposition: observation.Disposition, EvidenceRefs: observation.EvidenceRefs})
	}
	measured.parentStates = v.ParentStates
	measured.parentIDs = v.ParentIDs
	measured.refusals = v.Refusals
	measured.exactReplays = v.ExactReplays
	measured.reopened = v.Reopened
	measured.replayedAfterReopen = v.ReplayedAfterReopen
	measured.duplicateStable = v.DuplicateStable
	for _, event := range v.Audit {
		measured.audit = append(measured.audit, provider.AuditEvent{Action: event.Action, Target: event.Target, Reason: event.Reason, Allowed: event.Allowed, OperationID: event.OperationID, Details: event.Details})
	}
	for _, resolution := range v.Resolutions {
		measured.resolutions = append(measured.resolutions, modularResolution{resolution.Parent, resolution.Request})
	}
	for _, slot := range v.IntegritySlots {
		measured.integritySlots[slot[0]+":"+slot[1]] = true
	}
	return measured
}
func TestModularJudgmentsMatchPythonReference(t *testing.T) {
	vectors := readModularJudgments(t)
	if len(vectors) < 10 {
		t.Fatal("finite reference corpus is incomplete")
	}
	for _, vector := range vectors {
		t.Run(vector.Name, func(t *testing.T) {
			measured := vector.measurement()
			actual := vector.judgment(measured)
			if actual != vector.Accepted {
				t.Fatalf("Go judgment %t, reference %t", actual, vector.Accepted)
			}
		})
	}
}

func (v modularJudgmentVector) judgment(measured *modularMeasurement) bool {
	var actual bool
	switch {
	case v.Effect || v.Obligation == "final-sink":
		records := make(map[string]modularOwnerRecord, len(v.Records))
		for key, record := range v.Records {
			records[key] = modularOwnerRecord{id: record.ID, state: record.State, parent: record.Parent, payload: record.Payload, inject: record.Inject, hasResult: record.Payload != nil}
		}
		if v.Effect {
			actual = modularEffectEvidenceChecks(strings.TrimPrefix(v.Obligation, "effect:"), measured, records)
		} else {
			actual = modularFinalSinkEvidence(measured, records)
		}
	case v.Negative:
		actual = modularNegativeCause(ModularCase{Obligation: v.Obligation, Participant: v.Participant}, measured)
	default:
		actual = modularObligationHolds(v.Obligation, measured)
	}
	return actual
}
