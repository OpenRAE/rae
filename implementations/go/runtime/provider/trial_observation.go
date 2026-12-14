package provider

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

func validateTrialObservation(input operationWire) error {
	const maximum = 16 << 20
	var observed struct {
		Version  string          `json:"schema_version"`
		Attempt  string          `json:"execution_attempt_id"`
		Kind     string          `json:"kind"`
		Payload  json.RawMessage `json:"observation"`
		Snapshot json.RawMessage `json:"snapshot"`
	}
	kind, _ := input.Status.Context.Value()
	state, _ := input.Status.State.Value()
	operation, _ := kind.OperationKind.Value()
	raw := input.TrialObservation
	if len(raw) > maximum || state != stateSucceeded || operation != compositionPhaseKind ||
		decodeDecisionFields(raw, &observed) != nil || observed.Version != "raes-trial-phase-observation/v1" ||
		!validText(observed.Attempt, 256) ||
		!slices.Contains([]string{"configuration", "capture", "cleanup", "stop", "retry"}, observed.Kind) {
		return invalidRecord()
	}
	limits := ingress.Limits{MaxBytes: maximum, MaxDepth: 64}
	for _, value := range []json.RawMessage{observed.Payload, observed.Snapshot} {
		if _, err := ingress.Parse(value, limits, ingress.Object); err != nil {
			return invalidRecord()
		}
	}
	key, err := canonical([]string{observed.Attempt, observed.Kind})
	if err != nil || input.IdempotencyKey != "trial-phase:"+strings.TrimPrefix(digest.SHA256(key), "sha256:") {
		return invalidRecord()
	}
	return nil
}
