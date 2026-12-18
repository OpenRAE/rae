package control

import (
	"strings"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
)

func TestWorkflowTimeoutReconciliationUsesExactElapsedTimeAndReplay(t *testing.T) {
	for _, row := range []struct {
		name     string
		elapsed  time.Duration
		timedOut bool
	}{
		{"before", time.Second - time.Nanosecond, false}, {"boundary", time.Second, true}, {"after", 2 * time.Second, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			checkWorkflowTimeout(t, row.elapsed, row.timedOut)
		})
	}
}

func checkWorkflowTimeout(t *testing.T, elapsed time.Duration, timedOut bool) {
	t.Helper()
	source := strings.Replace(workflowTestSource, "    start: execute", "    timeout: {seconds: 1}\n    start: execute", 1)
	owner, ledger, plan := plannerRuntimeSource(t, source)
	entry, _ := installRunningTestWorkflow(t, owner, ledger, plan, "timeout-test")
	owner.clock = clock.Clock(func() time.Time { return testStartupClock().Add(elapsed) })
	before := ledger.snapshot.Revision
	receipt, err := ReconcileWorkflowTimeouts(t.Context(), owner, startupIdentity("operator"), "timeout-reconcile")
	if err != nil {
		t.Fatal(err)
	}
	results, _ := ledger.snapshot.Snapshot.OrchestrationResults.Value()
	status, _ := results[entry.Address].WorkflowStatus.Value()
	if (status == workflowTimedOut) != timedOut {
		t.Fatalf("workflow status = %q", status)
	}
	wantRevision := before
	if timedOut {
		wantRevision++
	}
	if ledger.snapshot.Revision != wantRevision {
		t.Fatalf("revision = %d, want %d", ledger.snapshot.Revision, wantRevision)
	}
	replayed, err := ReconcileWorkflowTimeouts(t.Context(), owner, startupIdentity("operator"), "timeout-reconcile")
	if err != nil || !sameWire(receipt, replayed) || len(ledger.records) != 1 {
		t.Fatalf("replay changed receipt: %v", err)
	}
}
