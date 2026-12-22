package verification

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSDLStagingDependencies(t *testing.T) {
	for name, tc := range map[string]struct {
		requirement, imported string
		passed                bool
	}{
		"own packages":    {"", "strings", true},
		"runtime import":  {"github.com/OpenRAE/runtime/implementations/go", "github.com/OpenRAE/runtime/implementations/go/value", false},
		"database import": {"modernc.org/sqlite", "modernc.org/sqlite/value", false},
	} {
		t.Run(name, func(t *testing.T) {
			r := runner{scratch: t.TempDir()}
			module := "module example.org/sdl\n\ngo 1.27\n"
			if tc.requirement != "" {
				dependency := filepath.Join(r.scratch, "dependency")
				write(t, dependency, "go.mod", "module "+tc.requirement+"\n\ngo 1.27\n")
				write(t, dependency, "value/value.go", "package value\n")
				module += "require " + tc.requirement + " v0.0.0\nreplace " + tc.requirement + " => " + dependency + "\n"
			}
			write(t, r.sdlModule(), "go.mod", module)
			write(t, r.sdlModule(), "sdl.go", "package sdl\n")
			// A test import must be as visible as a product import.
			write(t, r.sdlModule(), "sdl_test.go", "package sdl\n\nimport _ \""+tc.imported+"\"\n")
			result := r.checkSDLDependencies(t.Context())
			if (result.Status == statusPassed) != tc.passed || !tc.passed && !strings.Contains(result.Reason, "runtime module") {
				t.Fatalf("dependencies = %+v", result)
			}
		})
	}
}

func TestSDLStagingRefusesAnUnadmittedSource(t *testing.T) {
	root := fixture(t)
	r := runner{dir: root, scratch: t.TempDir()}
	if result := r.stageSDL(t.Context()); result.ExitCode == 0 {
		t.Fatal("source without a reviewed selection was admitted")
	}
	if result := r.checkSDLDependencies(t.Context()); result.ExitCode == 0 {
		t.Fatal("a missing staged source was admitted")
	}
}
