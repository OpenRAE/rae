package runtime

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

// outcomeReplayCase is one Python reference snapshot and the findings that
// the reference replay gives for it (ACT-618).
type outcomeReplayCase struct {
	Name     string          `json:"name"`
	Snapshot json.RawMessage `json:"snapshot"`
	Findings [][2]string     `json:"findings"`
}

func loadOutcomeReplay(t *testing.T) []outcomeReplayCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/participant-outcome-replay.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Cases []outcomeReplayCase `json:"cases"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	return reference.Cases
}

// TestParticipantOutcomeHistoryMatchesTheReferenceReplay applies the
// contract gate and then the replay. The reference replay also runs the
// report model rules, which the contract gate owns here.
func TestParticipantOutcomeHistoryMatchesTheReferenceReplay(t *testing.T) {
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range loadOutcomeReplay(t) {
		t.Run(item.Name, func(t *testing.T) {
			gated := validator.CheckPortable("runtime-snapshot-v1", item.Snapshot, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}) != nil
			if item.Name == "excluded" && !gated {
				t.Fatal("the contract gate admitted a report that its model rules refuse")
			}
			refused := gated || CheckParticipantOutcomeHistory(item.Snapshot) != nil
			if refused != (len(item.Findings) != 0) {
				t.Fatalf("refused = %t, want %t", refused, len(item.Findings) != 0)
			}
			if !gated && refused != (CheckSnapshotResults(item.Snapshot) != nil) {
				t.Fatal("the snapshot result check does not apply the outcome replay")
			}
		})
	}
}

func TestProjectParticipantOutcomeMatchesTheRecordedReport(t *testing.T) {
	recorded := loadOutcomeReplay(t)[0]
	var document outcomeHistories
	if err := json.Unmarshal(recorded.Snapshot, &document); err != nil {
		t.Fatal(err)
	}
	for participant, reports := range document.Outcomes {
		var report outcomeReport
		if err := json.Unmarshal(reports[0], &report); err != nil {
			t.Fatal(err)
		}
		history := document.Behaviors[participant][:report.CutLength]
		projection, err := ProjectParticipantOutcome(report.RuleSpec, history, participant, report.Episode, report.Excluded)
		if err != nil {
			t.Fatal(err)
		}
		digest, err := ParticipantBehaviorHistoryDigest(history)
		if err != nil || digest != report.CutDigest || projection.HistoryDigest != report.CutDigest || projection.RuleDigest != report.RuleDigest ||
			projection.Attainment != report.Attainment || projection.Knowledge != report.Knowledge ||
			!slices.Equal(projection.EvidenceRefs, report.EvidenceRefs) || !slices.Equal(projection.ObservationRefs, report.ObservationRefs) {
			t.Fatalf("projection = %+v (%v), want the recorded report", projection, err)
		}
		if _, err = ProjectParticipantOutcome(report.RuleSpec, history, "participant.behavior.other", report.Episode, nil); err == nil {
			t.Fatal("a history of another participant was projected")
		}
	}
}
