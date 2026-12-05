package processor

import (
	"encoding/json"
	"math/big"
	"strconv"
	"testing"
)

func replayBoundary(explicit bool, snapshots int) participantBoundary {
	transition := compiledViewTransition{id: "t", integerOrder: big.NewInt(1), order: json.Number("1")}
	if explicit {
		transition.informationRef, transition.to = "fact", "visible"
	}
	boundary := participantBoundary{transitions: []compiledViewTransition{transition}}
	for index := range snapshots {
		boundary.ViewRelationTimeline = append(boundary.ViewRelationTimeline, viewSnapshot{
			EffectiveOrder: json.Number(strconv.Itoa(index)), ViewRelation: map[string]string{"fact": "hidden", "other": strconv.Itoa(index)},
		})
	}
	return boundary
}

// The replay of a boundary is prepared once per analysis. The timeline scan
// runs, and is charged, only when a transition falls back to it.
func TestBoundaryReplayIsPreparedOnceAndCharged(t *testing.T) {
	for _, explicit := range []bool{true, false} {
		analysis := newParticipantHistoryAnalysis(participantHistoryAuthority{})
		boundary := replayBoundary(explicit, 100)
		before := analysis.violations.work.remaining
		first, ready := analysis.replay(boundary, "boundary")
		if !ready || len(first.transitions) != 1 || (first.deltas == nil) != explicit {
			t.Fatalf("explicit %v: replay = %+v, ready %v", explicit, first, ready)
		}
		spent := before - analysis.violations.work.remaining
		if explicit && spent != 1 || !explicit && spent < 300 {
			t.Errorf("explicit %v: replay charged %d work units", explicit, spent)
		}
		remaining := analysis.violations.work.remaining
		if _, ready = analysis.replay(boundary, "boundary"); !ready || analysis.violations.work.remaining != remaining {
			t.Errorf("explicit %v: a second replay was not reused", explicit)
		}
	}
}

// A timeline larger than the remaining work budget stops the analysis.
func TestBoundaryReplayStopsAtTheWorkBudget(t *testing.T) {
	analysis := newParticipantHistoryAnalysis(participantHistoryAuthority{})
	analysis.violations.work.remaining = 50
	if _, ready := analysis.replay(replayBoundary(false, 100), "boundary"); ready || analysis.violations.err == nil {
		t.Errorf("replay ready = %v, error = %v; want a budget refusal", ready, analysis.violations.err)
	}
}
