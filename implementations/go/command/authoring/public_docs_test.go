package authoring_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
)

func publicDoc(t *testing.T, name string) string {
	t.Helper()
	root, err := os.OpenRoot("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	content, err := root.ReadFile("docs/public/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func writeDocFixture(t *testing.T, directory, name, content string) string {
	t.Helper()
	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	if err = root.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(directory, name)
}

func TestPublicGoQuickstartRunsItsStatedCommand(t *testing.T) {
	page := publicDoc(t, "quickstart.md")
	pattern := regexp.MustCompile("(?s)```console\\n(raes [^`]+?)\\n```.*?```text\\n([^`]+?)\\n```")
	steps := pattern.FindAllStringSubmatch(page, -1)
	if len(steps) == 0 {
		t.Fatal("quickstart has no executable Go command and stated output")
	}
	scenario := publicDoc(t, "_static/examples/first-scenario.sdl.yaml")
	directory := t.TempDir()
	writeDocFixture(t, directory, "first-scenario.sdl.yaml", scenario)
	t.Chdir(directory)
	for _, step := range steps {
		checkDocCommand(t, strings.Fields(step[1])[1:], step[2]+"\n")
	}
}

func checkDocCommand(t *testing.T, arguments []string, want string) {
	t.Helper()
	for _, command := range authoring.Commands() {
		if len(arguments) < len(command.Path) || !slices.Equal(arguments[:len(command.Path)], command.Path) {
			continue
		}
		var stdout, stderr bytes.Buffer
		code := command.Run(t.Context(), arguments[len(command.Path):], authoring.Streams{In: strings.NewReader(""), Out: &stdout, Err: &stderr})
		if code != 0 || stdout.String() != want || stderr.Len() != 0 {
			t.Fatalf("quickstart command: exit=%d, stdout=%q, stderr=%q", code, stdout.String(), stderr.String())
		}
		return
	}
	t.Fatal("quickstart command has no authoring owner")
}

func docGoBlocks(t *testing.T, name string) [][]string {
	t.Helper()
	page := publicDoc(t, "guides/"+name+".md")
	blocks := regexp.MustCompile("(?s)```go\\n(.*?)\\n```").FindAllStringSubmatch(page, -1)
	if len(blocks) == 0 {
		t.Fatal("guide has no complete Go composition")
	}
	return blocks
}

// runDocGo executes only checkout-owned examples through the admitted local toolchain.
func runDocGo(t *testing.T, arguments ...string) {
	t.Helper()
	module, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G204 -- The test constructs every argument from fixed tool options and private fixture paths.
	command := exec.CommandContext(t.Context(), "go", arguments...)
	command.Dir = module
	command.Env = append(os.Environ(), "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=auto")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("guide composition: %v %s", err, output)
	}
}

func TestPublicGoLibraryExample(t *testing.T) {
	blocks := docGoBlocks(t, "go")
	if len(blocks) != 1 {
		t.Fatal("Go guide needs one complete executable client")
	}
	directory := t.TempDir()
	program := writeDocFixture(t, directory, "main.go", blocks[0][1])
	scenario := writeDocFixture(t, directory, "first-scenario.sdl.yaml", publicDoc(t, "_static/examples/first-scenario.sdl.yaml"))
	binary := filepath.Join(directory, "read-scenario")
	runDocGo(t, "build", "-mod=readonly", "-o", binary, program)
	for _, test := range []struct {
		name string
		args []string
		code int
		out  string
	}{
		{"accepted", []string{scenario}, 0, "first-scenario\n"},
		{"missing-argument", nil, 2, ""},
		{"missing-file", []string{filepath.Join(directory, "absent.sdl.yaml")}, 1, ""},
	} {
		t.Run(test.name, func(t *testing.T) { checkDocClient(t, binary, test.args, test.code, test.out) })
	}
}

func checkDocClient(t *testing.T, binary string, args []string, wantCode int, wantOut string) {
	t.Helper()
	// #nosec G204 -- The test just built this checkout-owned client in its private directory.
	command := exec.CommandContext(t.Context(), binary, args...)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	if code != wantCode || stdout.String() != wantOut {
		t.Fatalf("client exit=%d, stdout=%q, stderr=%q", code, stdout.String(), stderr.String())
	}
	if code != 0 && stderr.Len() == 0 {
		t.Fatal("client refusal has no diagnostic")
	}
}
