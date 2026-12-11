package control

import (
	"context"
	"maps"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// Published record maps are immutable so readers can keep using their exact
// operation cut after another call refreshes it.
type controlOperationView struct {
	mu      sync.Mutex
	cut     *controlOperationCut
	settled controlSettledDrain
}

type controlOperationCut struct {
	cursor   uint64
	revision *int64
	records  map[string]provider.OperationRecord
}

func (p *runtimeOwner) loadControlOperationRecords(ctx context.Context) (map[string]provider.OperationRecord, error) {
	cut, err := p.loadControlOperationCut(ctx)
	return cut.records, err
}

func (p *runtimeOwner) loadControlOperationCut(ctx context.Context) (*controlOperationCut, error) {
	reader, ok := p.store.(provider.OperationChangeReader)
	if !ok {
		records, err := storeCall(ctx, p, p.store.LoadRecords)
		return &controlOperationCut{records: records}, err
	}
	view := &p.controlRecords
	view.mu.Lock()
	defer view.mu.Unlock()
	var after *uint64
	if view.cut != nil {
		after = new(view.cut.cursor)
	}
	changes, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationChanges, error) {
		return reader.LoadOperationChanges(ctx, after)
	})
	if err != nil {
		return &controlOperationCut{}, err
	}
	if !p.validControlOperationChanges(after, changes) {
		view.cut, view.settled = nil, controlSettledDrain{}
		return &controlOperationCut{}, fault.New(fault.EvidenceIntegrity, "runtime-operation-changes-invalid", nil)
	}
	view.adopt(changes)
	return view.cut, nil
}

func (view *controlOperationView) adopt(changes provider.OperationChanges) {
	current := view.cut
	if !changes.Reset && current.cursor == changes.Cursor && sameControlRevision(current.revision, changes.SnapshotRevision) {
		return
	}
	next := &controlOperationCut{cursor: changes.Cursor}
	if changes.SnapshotRevision != nil {
		next.revision = new(*changes.SnapshotRevision)
	}
	switch {
	case changes.Reset:
		next.records = maps.Clone(changes.Records)
	case len(changes.Records) == 0:
		next.records = current.records
	default:
		next.records = make(map[string]provider.OperationRecord, len(current.records)+len(changes.Records))
		maps.Copy(next.records, current.records)
		maps.Copy(next.records, changes.Records)
	}
	view.cut, view.settled = next, controlSettledDrain{}
}

func sameControlRevision(left, right *int64) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}

func (p *runtimeOwner) validControlOperationChanges(previous *uint64, changes provider.OperationChanges) bool {
	if changes.SnapshotRevision != nil && *changes.SnapshotRevision < 0 {
		return false
	}
	if !changes.Reset && (previous == nil || changes.Cursor < *previous || changes.Cursor == *previous && len(changes.Records) != 0) {
		return false
	}
	for id := range changes.Records {
		record := retainedOperationAt(changes.Records, id)
		if record == nil {
			return false
		}
		scope := record.AdmissionContext()
		if scope.TargetScope != p.targetRef() || scope.RunScope != p.scope {
			return false
		}
	}
	return true
}
