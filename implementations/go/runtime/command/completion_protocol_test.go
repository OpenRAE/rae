package command

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
)

func TestLegacyCompletionProtocolsKeepTheirWireFormats(t *testing.T) {
	for _, row := range []struct {
		name, mode, line, current, action, want string
		status                                  int
	}{
		{"zsh", zshCompletion, "raes sem", "", "", "compadd -- 'semantic'\n", 0},
		{"zsh file fallback", zshCompletion, "raes nonexistent", "", "", "_files\n", 0},
		{"fish candidates", fishCompletion, "raes sem", "", "", "semantic\n", 0},
		{"fish argument", fishCompletion, "raes sem", "", "is-args", "", 0},
		{"fish refusal", fishCompletion, "raes nonexistent", "", "is-args", "", 1},
		{"powershell", powershellCompletion, "raes semantic tr", "tr", "", "transform::: \n", 0},
		{"pwsh", pwshCompletion, "raes semantic tr", "tr", "", "transform\n", 0},
		{"unsupported", "complete_unsupported", "raes sem", "", "", "", 1},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Setenv("_RAES_COMPLETE", row.mode)
			t.Setenv("_TYPER_COMPLETE_ARGS", row.line)
			t.Setenv("_TYPER_COMPLETE_WORD_TO_COMPLETE", row.current)
			t.Setenv("_TYPER_COMPLETE_FISH_ACTION", row.action)
			var out, diagnostics bytes.Buffer
			status := Run(t.Context(), nil, authoring.Streams{Out: &out, Err: &diagnostics}, "1.2.3")
			if status != row.status || out.String() != row.want || diagnostics.Len() != 0 {
				t.Fatalf("completion: status=%d output=%q diagnostics=%q", status, out.String(), diagnostics.String())
			}
		})
	}
}

func TestCompletionShellWordsKeepLiteralAndUnfinishedArguments(t *testing.T) {
	for _, row := range []struct {
		line string
		want []string
	}{
		{"raes  sdl\tformat 'a b' ", []string{"raes", "sdl", "format", "a b"}},
		{"raes semantic parse \"a b", []string{"raes", "semantic", "parse", "a b"}},
		{"raes semantic parse a\\ b\\", []string{"raes", "semantic", "parse", "a b\\"}},
		{"raes semantic parse ''", []string{"raes", "semantic", "parse", ""}},
		{"raes semantic parse '$(never-run)'", []string{"raes", "semantic", "parse", "$(never-run)"}},
	} {
		if got := splitCompletionWords(row.line); !slices.Equal(got, row.want) {
			t.Errorf("%q: words=%q, want %q", row.line, got, row.want)
		}
	}
}

func TestCompletionTracksOptionsLiteralOperandsAndHiddenPaths(t *testing.T) {
	directory := t.TempDir()
	t.Chdir(directory)
	for _, name := range []string{"visible.yaml", ".hidden.yaml"} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir("folder", 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("_RAES_COMPLETE", bashCompletion)
	for _, row := range []struct {
		args []string
		want string
	}{
		{[]string{"--log-level=DE"}, "--log-level=DEBUG\n"},
		{[]string{"--version", "sem"}, "semantic\n"},
		{[]string{"--unknown", "sem"}, "semantic\n"},
		{[]string{"--log-level", "INFO", "sdl", "format", "fol"}, "folder" + string(filepath.Separator) + "\n"},
		{[]string{"sdl", "format", "--", "vis"}, "visible.yaml\n"},
		{[]string{"sdl", "format", ".hi"}, ".hidden.yaml\n"},
		{[]string{"sdl", "format", "missing/"}, ""},
		{[]string{"sdl", "format", "--unknown=value"}, ""},
	} {
		var out, diagnostics bytes.Buffer
		status := Run(t.Context(), row.args, authoring.Streams{Out: &out, Err: &diagnostics}, "1.2.3")
		if status != 0 || out.String() != row.want || diagnostics.Len() != 0 {
			t.Errorf("%q: status=%d output=%q diagnostics=%q", row.args, status, out.String(), diagnostics.String())
		}
	}
	if status := Run(t.Context(), []string{"sem"}, authoring.Streams{Out: brokenOutput{}}, "1.2.3"); status != 70 {
		t.Fatalf("completion output failure: status=%d", status)
	}
}

func TestBashCompletionHandlesMissingCurrentWords(t *testing.T) {
	t.Setenv("_RAES_COMPLETE", bashCompletion)
	for _, row := range []struct{ words, index string }{
		{"", "not-an-integer"}, {"raes", "0"}, {"raes semantic", "999999999"},
	} {
		t.Setenv("COMP_WORDS", row.words)
		t.Setenv("COMP_CWORD", row.index)
		var out bytes.Buffer
		if status := Run(t.Context(), nil, authoring.Streams{Out: &out}, "1.2.3"); status != 0 || !strings.Contains(out.String(), "parse") && !strings.Contains(out.String(), "semantic") {
			t.Fatalf("incomplete environment: status=%d output=%q", status, out.String())
		}
	}
}
