package verification

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestStageOutcomes(t *testing.T) {
	dir := t.TempDir()
	got := collect(t.Context(), "example", []step{
		{"missing tool", func(ctx context.Context) stageResult {
			return runCommand(command(ctx, dir, filepath.Join(dir, "absent")))
		}},
		{"explicit failure", func(ctx context.Context) stageResult {
			return runCommand(command(ctx, dir, "sh", "-c", "echo private-fixture >&2; exit 4"))
		}},
		{"independent success", func(ctx context.Context) stageResult {
			return runCommand(command(ctx, dir, "sh", "-c", "exit 0"))
		}},
	})
	if got.ExitCode != 1 || len(got.Stages) != 3 {
		t.Fatalf("wrong aggregate verdict: %+v", got)
	}
	for i, want := range []struct {
		name, status string
		code         int
	}{
		{"missing tool", statusError, 126},
		{"explicit failure", statusFailed, 4},
		{"independent success", statusPassed, 0},
	} {
		stage := got.Stages[i]
		if stage.Name != want.name || stage.Status != want.status || stage.ExitCode != want.code ||
			stage.DurationS < 0 || strings.Contains(stage.Reason, "private-fixture") {
			t.Errorf("stage %d = %+v, want %+v", i, stage, want)
		}
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	got = collect(cancelled, "example", []step{{"not run", func(context.Context) stageResult {
		t.Error("cancelled stage executed")
		return pass()
	}}})
	expectStage(t, got, "not run", statusCancelled)
}
