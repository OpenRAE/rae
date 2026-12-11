package store

import (
	"context"
	"math"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	operationChangeFamily = "operation-change"
	operationChangeWindow = 256
	operationCursorID     = "operation-cursor"
)

type operationChange struct {
	Cursor    uint64 `json:"cursor"`
	Operation string `json:"operation"`
}

type operationCut struct {
	Cursor uint64 `json:"cursor"`
}

func operationChangeKey(cursor uint64) cellKey {
	return cellKey{operationChangeFamily, strconv.FormatUint(cursor%operationChangeWindow, 10)}
}

func readOperationCursor(ctx context.Context, rows cells) (uint64, error) {
	var cut operationCut
	found, err := readValue(ctx, rows, cellKey{metaFamily, operationCursorID}, &cut)
	if err != nil {
		return 0, err
	}
	if found && cut.Cursor == 0 {
		return 0, errCorruptStore
	}
	return cut.Cursor, nil
}

func appendOperationChange(ctx context.Context, rows cells, id string) error {
	cursor, err := readOperationCursor(ctx, rows)
	if err != nil {
		return err
	}
	if cursor == math.MaxUint64 {
		return provider.ErrConflict
	}
	cursor++
	if err := putValue(ctx, rows, operationChangeKey(cursor), operationChange{Cursor: cursor, Operation: id}); err != nil {
		return err
	}
	return putValue(ctx, rows, cellKey{metaFamily, operationCursorID}, operationCut{Cursor: cursor})
}

func (s *ledger) LoadOperationChanges(ctx context.Context, after *uint64) (provider.OperationChanges, error) {
	var changes provider.OperationChanges
	err := s.withState(ctx, func(rows cells, meta catalog) error {
		cursor, err := readOperationCursor(ctx, rows)
		if err != nil {
			return err
		}
		changes.Cursor = cursor
		changes.SnapshotRevision = new(meta.Revision)
		changes.Reset = after == nil || *after > cursor || cursor-*after > operationChangeWindow
		if changes.Reset {
			changes.Records, err = listRecords(ctx, rows, meta)
		} else if *after != cursor {
			changes.Records, err = loadOperationDelta(ctx, rows, meta, *after, cursor)
		}
		return err
	})
	if err != nil {
		return provider.OperationChanges{}, err
	}
	return changes, nil
}

func loadOperationDelta(ctx context.Context, rows cells, meta catalog, after, end uint64) (map[string]provider.OperationRecord, error) {
	records := make(map[string]provider.OperationRecord)
	for after < end {
		after++
		var change operationChange
		found, err := readValue(ctx, rows, operationChangeKey(after), &change)
		if err != nil {
			return nil, err
		}
		if !found || change.Cursor != after || change.Operation == "" {
			return nil, errCorruptStore
		}
		if _, present := records[change.Operation]; present {
			continue
		}
		record, err := readChangedOperation(ctx, rows, meta, change.Operation)
		if err != nil {
			return nil, err
		}
		records[change.Operation] = record
	}
	return records, nil
}

//nolint:ireturn // Only the provider can decode and construct records.
func readChangedOperation(ctx context.Context, rows cells, meta catalog, id string) (provider.OperationRecord, error) {
	record, err := recordByID(ctx, rows, meta, id)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, errCorruptStore
	}
	identity := record.ClaimIdentity()
	if identity.IdempotencyKey != "" {
		var claim claimPointer
		found, readErr := readValue(ctx, rows, claimKey(identity), &claim)
		if readErr != nil {
			return nil, readErr
		}
		if !found || claim.Operation != id {
			return nil, errCorruptStore
		}
	}
	return record, nil
}
