package command

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
)

func TestRootComposesAuthoringRuntimeAndVersion(t *testing.T) {
	for _, row := range []struct {
		args   []string
		status int
		output string
	}{
		{[]string{"--version"}, 0, "raes 1.2.3\n"}, {[]string{"-V"}, 0, "raes 1.2.3\n"},
		{[]string{"runtime", "store", "backup", "--help"}, 0, "backup STORE_PATH"},
		{[]string{"sdl", "format", "--help"}, 0, "Usage: raes sdl format"},
		{[]string{"runtime", "store", "check"}, 2, ""},
		{[]string{"--log-level", "debug", "semantic", "parse", "--help"}, 0, "semantic parse"},
		{[]string{"--log-level", "wrong", "sdl", "format"}, 2, ""},
		{[]string{"missing"}, 2, ""},
	} {
		var out, diagnostics bytes.Buffer
		status := Run(t.Context(), row.args, authoring.Streams{In: strings.NewReader(""), Out: &out, Err: &diagnostics}, "1.2.3")
		if status != row.status || !strings.Contains(out.String(), row.output) {
			t.Fatalf("%v: status %d, output %q, diagnostics %q", row.args, status, out.String(), diagnostics.String())
		}
	}
}

type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) { return 0, errors.New("private failure detail") }

func TestRootReturnsSoftwareFailureForOutputErrors(t *testing.T) {
	var diagnostics bytes.Buffer
	if status := Run(context.Background(), []string{"--version"}, authoring.Streams{Out: brokenOutput{}, Err: &diagnostics}, "1.2.3"); status != 70 {
		t.Fatalf("status=%d, want 70", status)
	}
	if strings.Contains(diagnostics.String(), "private failure detail") {
		t.Fatal("output failure exposed foreign text")
	}
}

func TestRootGroupHelpMatchesItsOwnCommandScope(t *testing.T) {
	for _, row := range []struct {
		args   []string
		want   string
		status int
	}{
		{[]string{"runtime", "store", "--help"}, "check", 0},
		{[]string{"missing", "--help"}, "", 2},
	} {
		var out, diagnostics bytes.Buffer
		status := Run(t.Context(), row.args, authoring.Streams{Out: &out, Err: &diagnostics}, "1.2.3")
		if status != row.status || !strings.Contains(out.String(), row.want) {
			t.Fatalf("%v: status=%d, output=%q", row.args, status, out.String())
		}
		if row.status == 0 && strings.Contains(out.String(), "--version") {
			t.Fatal("group help advertised a root-only option")
		}
	}
}

func TestRootOptionsKeepUsageErrorsAndVersionFallback(t *testing.T) {
	t.Setenv("_RAES_COMPLETE", "")
	for _, row := range []struct {
		args   []string
		status int
		want   string
	}{
		{nil, 2, "Usage: raes"},
		{[]string{"--", "--version"}, 2, ""},
		{[]string{"--unknown"}, 2, ""},
		{[]string{"--log-level"}, 2, ""},
		{[]string{"--log-level=critical", "--version"}, 0, "raes 0.0.0+unknown\n"},
	} {
		var out, diagnostics bytes.Buffer
		status := Run(t.Context(), row.args, authoring.Streams{Out: &out, Err: &diagnostics}, "")
		if status != row.status || !strings.Contains(out.String(), row.want) {
			t.Fatalf("%q: status=%d output=%q diagnostics=%q", row.args, status, out.String(), diagnostics.String())
		}
	}
	for _, args := range [][]string{{"--help"}, {"--unknown"}} {
		if status := Run(t.Context(), args, authoring.Streams{Out: brokenOutput{}, Err: brokenOutput{}}, "1.2.3"); status != 70 {
			t.Fatalf("unwritable usage output: status=%d", status)
		}
	}
}

type panickingOutput struct{}

func (panickingOutput) Write([]byte) (int, error) { panic("private output panic") }

func TestRootRestoresLoggingAfterAnUnexpectedOutputPanic(t *testing.T) {
	t.Setenv("_RAES_COMPLETE", "")
	previous := slog.Default()
	var diagnostics bytes.Buffer
	if status := Run(t.Context(), []string{"--version"}, authoring.Streams{Out: panickingOutput{}, Err: &diagnostics}, "1.2.3"); status != 70 {
		t.Fatalf("unexpected output panic: status=%d", status)
	}
	if slog.Default() != previous || strings.Contains(diagnostics.String(), "private output panic") {
		t.Fatal("unexpected output panic changed host logging or disclosed foreign text")
	}
}
