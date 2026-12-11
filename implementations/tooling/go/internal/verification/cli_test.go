package verification

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("fixture write failure") }

func TestCommandErrorsAndReports(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"missing lane", nil},
		{"unknown lane", []string{"unknown"}},
		{"unknown option", []string{"verify-changed", "-unknown-option"}},
		{"unexpected argument", []string{"verify-changed", "bad"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			if code := Run(t.Context(), tc.args, strings.NewReader(""), &output, io.Discard); code != 2 || output.Len() != 0 {
				t.Errorf("exit %d, report %q", code, &output)
			}
		})
	}
	if code := Run(t.Context(), []string{"verify-changed", "-help"}, strings.NewReader(""), io.Discard, io.Discard); code != 0 {
		t.Errorf("help failed: %d", code)
	}
	for _, root := range []string{t.TempDir(), filepath.Join(t.TempDir(), "missing")} {
		got := invokeArgs(t, []string{"verify-changed", "-repo-root", root})
		expectStage(t, got, "initialization", statusError)
	}
}

func TestLatencyCommandOutputsReferenceShape(t *testing.T) {
	const input = "[{\"run\":{\"run_started_at\":\"2026-01-01T10:00:00Z\"},\"jobs\":[{\"name\":\"custom\",\"conclusion\":\"failure\",\"completed_at\":\"2026-01-01T10:00:04Z\"}]}]"
	var stdout bytes.Buffer
	args := []string{"latency", "--required-check", "custom"}
	if code := Run(t.Context(), args, strings.NewReader(input), &stdout, io.Discard); code != 0 {
		t.Fatalf("latency exited %d", code)
	}
	for _, needle := range []string{"\"final_required_completion_seconds\"", "\"count\": 1", "\"median\": 4", "\"rerun_attempts\": 0"} {
		if !strings.Contains(stdout.String(), needle) {
			t.Errorf("latency report lacks %q: %s", needle, &stdout)
		}
	}
	if code := Run(t.Context(), args, strings.NewReader(input), failingWriter{}, io.Discard); code != 1 {
		t.Errorf("write failure exited %d", code)
	}
}

func TestLatencyMatchesReferenceJobNames(t *testing.T) {
	const entry = `[{"run":{"run_started_at":"2026-01-01T10:00:00Z"},
		"jobs":[{"name":%s,"conclusion":"failure","completed_at":"2026-01-01T10:00:03Z"}]}]`
	for _, tt := range []struct{ raw, selector string }{
		{"123", "123"},
		{"1e6", "1000000.0"},
		{"-0", "0"},
		{"true", "True"},
		{"null", "None"},
		{`["é",{"b":false,"a":null}]`, "['é', {'b': False, 'a': None}]"},
	} {
		t.Run(tt.selector, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			input := strings.NewReader(fmt.Sprintf(entry, tt.raw))
			args := []string{"latency", "--required-check", tt.selector}
			if code := Run(t.Context(), args, input, &stdout, &stderr); code != 0 {
				t.Fatalf("latency exited %d: %s", code, &stderr)
			}
			var report latencySummary
			if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			checkMetric(t, report.FirstFailure, 1, 3)
			checkMetric(t, report.FinalRequired, 1, 3)
		})
	}
}

func TestChangedPathsDoNotEscapeTestScope(t *testing.T) {
	root := fixture(t)
	write(t, root, "sample/only.go", "package sample\n")
	write(t, root, "sample/selected_test.go", sampleTest)
	write(t, root, "sample/other...dir/also_test.go", sampleTest)
	got := invoke(t, root)
	expectStage(t, got, "go-format", statusSkipped)
	expectStage(t, got, "go-vet", statusSkipped)
	expectStage(t, got, "selected-tests", statusSkipped)
}

func TestCommandRejectsInheritedGitRepository(t *testing.T) {
	root := fixture(t)
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), ".git"))
	got := invoke(t, root)
	expectStage(t, got, "initialization", statusError)
	if got.ExitCode != 1 {
		t.Errorf("inherited Git directory gave exit %d", got.ExitCode)
	}
}

func TestGitFixtureIgnoresMutationDiffConfiguration(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "diff.relative")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")
	root := fixture(t)
	expectStage(t, invoke(t, root), "change-selection", statusPassed)
}

func TestCommandRejectsInheritedGitConfiguration(t *testing.T) {
	root := fixture(t)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "diff.relative")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")
	got := invoke(t, root)
	expectStage(t, got, "initialization", statusError)
	if got.ExitCode != 1 {
		t.Errorf("inherited Git configuration gave exit %d", got.ExitCode)
	}
}
