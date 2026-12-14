package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

// collectInjectCapture collects the capture of an applied world effect.
// A failed optional collection gives no evidence and does not fail the capture.
// A failed required collection, a failed description or an expired budget fails the capture.
func (p *runtimeOwner) collectInjectCapture(ctx context.Context, snapshot binding.RuntimeSnapshotV1, steps []observationStep) (*completedObservation, error) {
	if len(steps) == 0 {
		return &completedObservation{}, nil
	}
	return boundedCall(ctx, p, execution.Control, p.supervision.Observation, func(ctx context.Context) (*completedObservation, error) {
		captured := &completedObservation{}
		for _, step := range steps {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			selected := &completedObservation{}
			err := p.collectObservation(ctx, snapshot, step, selected)
			if err == nil {
				appendObservation(captured, selected)
				continue
			}
			if step.demand.Required || step.demand.Purpose == descriptionPurpose || ctx.Err() != nil {
				return nil, err
			}
		}
		return captured, nil
	})
}

func appendObservation(into, from *completedObservation) {
	into.metadata.Collected = append(into.metadata.Collected, from.metadata.Collected...)
	into.metadata.Retained = append(into.metadata.Retained, from.metadata.Retained...)
	into.metadata.Exported = append(into.metadata.Exported, from.metadata.Exported...)
	into.metadata.Disclosures = append(into.metadata.Disclosures, from.metadata.Disclosures...)
	into.metadata.OperationalCount += from.metadata.OperationalCount
	into.retained = append(into.retained, from.retained...)
}
