package cli

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// recordedRelease is the release of the recorded reference commands.
const recordedRelease = "0.15.0"

// referenceCommand is one command that the retained reference recorded.
type referenceCommand struct {
	Case     string            `json:"case"`
	Args     []string          `json:"args"`
	Files    map[string]string `json:"files"`
	ExitCode int               `json:"exit_code"`
	Stdout   any               `json:"stdout"`
}

func referenceCommands(t *testing.T) []referenceCommand {
	t.Helper()
	file, err := os.Open("testdata/reference-commands.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := file.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	stream, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var commands []referenceCommand
	if err := json.NewDecoder(stream).Decode(&commands); err != nil {
		t.Fatal(err)
	}
	return commands
}

// TestCommandsReturnTheRecordedResults compares the semantic and processor
// commands with the recorded exit codes and machine-readable output.
func TestCommandsReturnTheRecordedResults(t *testing.T) {
	t.Parallel()
	commands := referenceCommands(t)
	if len(commands) == 0 {
		t.Fatal("no recorded command")
	}
	for _, command := range commands {
		t.Run(command.Case, func(t *testing.T) {
			t.Parallel()
			host := newWorkspace(t, command.Files)
			host.Release = recordedRelease
			got := run(t, host, command.Args, command.Files["stdin.bin"])
			if got.code != command.ExitCode {
				t.Fatalf("exit code = %d, want %d: %s", got.code, command.ExitCode, got.stderr)
			}
			if diff := cmp.Diff(command.Stdout, recordedOutput(t, command.Args, got.stdout)); diff != "" {
				t.Errorf("standard output (-recorded +got):\n%s", diff)
			}
		})
	}
}

// recordedOutput projects standard output as the recorder did. It keeps no
// value for text output and drops the free wording of each diagnostic.
func recordedOutput(t *testing.T, args []string, stdout string) any {
	t.Helper()
	if strings.TrimSpace(stdout) == "" || args[0] == "semantic" && !jsonOutput(args) {
		return nil
	}
	var document any
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatal(err)
	}
	return withoutWording(document, false)
}

func jsonOutput(args []string) bool {
	at := slices.Index(args, "--output")
	return slices.Contains(args, "--output=json") || at >= 0 && at+1 < len(args) && args[at+1] == "json"
}

func withoutWording(value any, diagnostic bool) any {
	switch value := value.(type) {
	case []any:
		for i, item := range value {
			value[i] = withoutWording(item, diagnostic)
		}
	case map[string]any:
		for key, item := range value {
			switch key {
			case "message", "detail", "msg":
				if diagnostic {
					delete(value, key)
					continue
				}
			case "payload":
				continue
			}
			value[key] = withoutWording(item, key == "diagnostics" || key == "source_diagnostics" || key == "advisories")
		}
	}
	return value
}
