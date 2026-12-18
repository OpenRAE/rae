package control_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

func TestOperationalGoGuideExamplesCompile(t *testing.T) {
	root, err := os.OpenRoot("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	for _, name := range []string{"assigned-trials", "supervised-execution", "control-plane"} {
		t.Run(name, func(t *testing.T) {
			page, readErr := root.ReadFile("docs/public/guides/" + name + ".md")
			if readErr != nil {
				t.Fatal(readErr)
			}
			blocks := regexp.MustCompile("(?s)```go\\n(.*?)\\n```").FindAllStringSubmatch(string(page), -1)
			if len(blocks) == 0 {
				t.Fatal("operational guide has no complete Go composition")
			}
			for _, block := range blocks {
				compileOperationalExample(t, block[1])
			}
		})
	}
}

func compileOperationalExample(t *testing.T, source string) {
	t.Helper()
	directory, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := directory.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	if err = directory.WriteFile("example.go", []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G204 -- Only checkout-owned examples and private fixture paths reach the admitted local Go toolchain.
	command := exec.CommandContext(t.Context(), "go", "build", "-mod=readonly", "-o", filepath.Join(directory.Name(), "example.a"), filepath.Join(directory.Name(), "example.go"))
	command.Dir = "../.."
	command.Env = append(os.Environ(), "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=auto")
	if output, buildErr := command.CombinedOutput(); buildErr != nil {
		t.Fatalf("operational guide composition: %v %s", buildErr, output)
	}
}
