package experiment

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

type interruptedSupersessionArchive struct {
	Archive

	interrupt bool
	attempts  int
}

func (a *interruptedSupersessionArchive) WriteRun(ctx context.Context, run binding.ExperimentRunV1) error {
	status, _ := run.RunStatus.Value()
	if status == "superseded" {
		a.attempts++
		if a.interrupt {
			return errors.New("private supersession outage")
		}
	}
	return a.Archive.WriteRun(ctx, run)
}

func TestTrialReplacementRecoversAfterDurableDecisionAndBeforeSupersessionWrite(t *testing.T) {
	f := prepareReplacementRuntime(t, false)
	archive := &interruptedSupersessionArchive{Archive: f.archive, interrupt: true}
	f.c.options.Archive = archive
	f.options.Archive = archive
	_, err := f.c.Advance(t.Context(), f.options.Identity)
	category, known := fault.CategoryOf(err)
	if !known || category != fault.Operational || strings.Contains(err.Error(), "private") ||
		archive.attempts != 1 || f.host.retireCalls != 0 {
		t.Fatalf("outage retired the parent or exposed the archive: %v", err)
	}
	first := onlyReplacementDecision(t, f.journal.records)
	archive.interrupt = false
	runtime, err := New(t.Context(), f.options)
	if err != nil {
		t.Fatal(err)
	}
	c := runtimeCoordinator(t, runtime)
	if _, err := c.Advance(t.Context(), f.options.Identity); err != nil {
		t.Fatal(err)
	}
	if next := onlyReplacementDecision(t, f.journal.records); next.ID() != first.ID() ||
		archive.attempts != 2 || f.archive.builds != 1 || f.host.retireCalls != 1 {
		t.Fatal("restart did not replay the exact committed successor before retirement")
	}
	assertScienceJSON(t, decisionMap(first)["superseded_run"], f.ref.SupersededRun)
}

func TestTrialReplacementCancellationArchivesRunWithoutAllocatingSuccessor(t *testing.T) {
	f := prepareReplacementRuntime(t, false)
	f.host.beforeRetire = func(Trial) error {
		if len(f.archive.runs) != 1 {
			return errors.New("retirement preceded the terminal archive")
		}
		return nil
	}
	if err := f.c.Cancel(t.Context(), f.options.Identity); err != nil {
		t.Fatal(err)
	}
	progress, err := f.c.Advance(t.Context(), f.options.Identity)
	if err != nil || progress.State != termCancelled || f.archive.builds != 1 || f.host.retireCalls != 1 {
		t.Fatalf("cancellation lost terminal archive or failed to settle: %+v, %v", progress, err)
	}
	for _, event := range f.journal.records {
		if event.SchemaVersion() == replacementSchema {
			t.Fatal("cancelled experiment allocated a successor")
		}
	}
	if len(f.archive.runs) != 1 {
		t.Fatal("cancelled experiment did not retain the completed parent archive")
	}
}
