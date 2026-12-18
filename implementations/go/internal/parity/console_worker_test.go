package parity

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCorpusConsoleReusesProcessAndIsolatesDirectories(t *testing.T) {
	first := consoleGuideRecord(t)
	second := t.TempDir()
	if err := os.WriteFile(filepath.Join(second, "record.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var pid int
	for _, row := range []struct {
		dir  string
		code int
	}{{first, 0}, {second, 1}, {first, 0}} {
		response, err := runCorpusConsole(t.Context(), row.dir, consoleGuideArguments(), nil)
		if err != nil || response.Code != row.code || response.PID <= 0 {
			t.Fatalf("replay: exit=%d pid=%d error=%v", response.Code, response.PID, err)
		}
		if pid != 0 && response.PID != pid {
			t.Fatalf("schema-owning process was replaced between invocations: %d != %d", response.PID, pid)
		}
		pid = response.PID
	}
}

func TestCorpusConsoleMatchesPublishedExecutable(t *testing.T) {
	directory := consoleGuideRecord(t)
	args := consoleGuideArguments()
	response, err := runCorpusConsole(t.Context(), directory, args, nil)
	if err != nil {
		t.Fatal(err)
	}
	code, output, err := runComposedConsole(t.Context(), directory, args, nil)
	if err != nil || code != response.Code || !bytes.Equal(output, response.Stdout) {
		t.Fatalf("root dispatch differs from executable: exit=%d/%d output=%q/%q error=%v", code, response.Code, output, response.Stdout, err)
	}
}

func consoleGuideArguments() []string {
	return []string{"semantic", "validate", "record.json", "--contract", "operation-status-v1", "--output", "json"}
}

func consoleGuideRecord(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	source, err := os.ReadFile("../../../../contracts/fixtures/control-plane/operation-status-v1/valid/succeeded.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(directory, "record.json"), source, 0o600); err != nil { //nolint:gosec // The directory is test-owned and the leaf is fixed.
		t.Fatal(err)
	}
	return directory
}

func TestCorpusConsoleRejectsCancelledCaller(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	response, err := runCorpusConsole(ctx, t.TempDir(), []string{"--version"}, nil)
	if !errors.Is(err, context.Canceled) || response.PID != 0 {
		t.Fatalf("cancelled call: response=%+v error=%v", response, err)
	}
}

func TestCorpusConsoleKeepsWorkingAfterADirectoryRefusal(t *testing.T) {
	directory := t.TempDir()
	first, err := runCorpusConsole(t.Context(), directory, []string{"--version"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = runCorpusConsole(t.Context(), filepath.Join(directory, "missing"), []string{"--version"}, nil); err == nil {
		t.Fatal("missing directory was accepted")
	}
	next, err := runCorpusConsole(t.Context(), directory, []string{"--version"}, nil)
	if err != nil || next.Code != 0 || next.PID != first.PID {
		t.Fatalf("directory refusal broke the shared process: response=%+v error=%v", next, err)
	}
}
