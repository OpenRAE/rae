package experiment

import (
	"context"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

type foreignAttemptRecordHost struct {
	Host
}

func (foreignAttemptRecordHost) Records(context.Context, Trial) (RecordSource, error) {
	return RecordSource{OperationRefs: map[string][]string{"different-attempt": {"operation"}}}, nil
}

func TestTrialRecordsRefuseHostOperationsForAnUnreservedAttempt(t *testing.T) {
	h := &testHost{}
	journal := &testJournal{}
	c := runtimeCoordinator(t, newRuntime(t, h, journal))
	if _, err := c.Advance(t.Context(), c.options.Identity); err != nil {
		t.Fatal(err)
	}
	c.options.Host = foreignAttemptRecordHost{Host: h}
	before := len(journal.records)
	bundle, err := c.Records(t.Context(), c.options.Identity, RecordOptions{})
	if err == nil || len(bundle.Runs) != 0 || len(bundle.Sources) != 0 || len(journal.records) != before {
		t.Fatal("foreign operation references escaped record assembly")
	}
	c.options.Host = h
	bundle, err = c.Records(t.Context(), c.options.Identity, RecordOptions{})
	if err != nil || len(bundle.Runs) != 1 || len(bundle.Sources) != 1 {
		t.Fatalf("rejected source changed the retained attempt: %v", err)
	}
}

func TestTrialRuntimeRequiresReplacementAuthorityAndArchiveTogether(t *testing.T) {
	f := prepareReplacementRuntime(t, false)
	for _, absent := range []string{"replacement inputs", "archive"} {
		t.Run(absent, func(t *testing.T) {
			options := f.options
			if absent == "archive" {
				options.Archive = (*replacementArchiveOwner)(nil)
			} else {
				options.Replacement = nil
			}
			before := len(f.journal.records)
			runtime, err := New(t.Context(), options)
			category, known := fault.CategoryOf(err)
			if runtime != nil || !known || category != fault.InvalidInput || len(f.journal.records) != before {
				t.Fatal("partial replacement authority changed the experiment", err)
			}
		})
	}
}
