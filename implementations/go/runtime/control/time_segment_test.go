package control

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestRuntimeTimeEventsPreserveExactSegmentMovement(t *testing.T) {
	before := json.RawMessage(`{"coordinate":{"segment":3,"tick":0,"microstep":0},"state":"running","history":[]}`)
	for _, row := range []struct {
		action   TimeAction
		segment  int64
		accepted bool
	}{{ResetTime, 4, true}, {ResetTime, 3, false}, {ResetTime, 5, false}, {AdvanceTime, 3, true}, {AdvanceTime, 4, false}} {
		after := json.RawMessage(fmt.Sprintf(`{"coordinate":{"segment":%d,"tick":0,"microstep":0},"state":"running","history":[{"kind":%q}]}`, row.segment, string(row.action)))
		if got := hasTimeEvent(before, after, TimeRequest{Action: row.action}); got != row.accepted {
			t.Fatalf("%s segment 3 -> %d accepted=%v", row.action, row.segment, got)
		}
	}
}
