package conformance

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

// seedProbeSnapshot admits a runner-authored fixture only into a fresh store.
// A store with prior runtime state or operations is never overwritten.
func seedProbeSnapshot(ctx context.Context, options control.Options, snapshot binding.RuntimeSnapshotV1) error {
	if options.Store == nil {
		return invalid()
	}
	state, err := options.Store.LoadSnapshotState(ctx)
	if err != nil {
		return err
	}
	records, err := options.Store.LoadRecords(ctx)
	if err != nil {
		return err
	}
	if state.Revision != 0 || len(records) > 0 {
		return invalid()
	}
	_, err = options.Store.SaveSnapshot(ctx, snapshot, state.Revision)
	return err
}
