package verification

import (
	"context"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/release"
)

const sdlGoFlags = "GOFLAGS=-mod=readonly -buildvcs=false"

// sdlForbidden lists the modules that only the runtime can use.
func sdlForbidden(name string) bool {
	for _, prefix := range []string{"github.com/OpenRAE/runtime", "github.com/jackc", "go.temporal.io", "modernc.org"} {
		if name == prefix || strings.HasPrefix(name, prefix+"/") {
			return true
		}
	}
	return false
}

func (r runner) sdlStage() string { return filepath.Join(r.scratch, "sdl") }

func (r runner) sdlModule() string { return filepath.Join(r.sdlStage(), "source", productDir) }

// stageSDL admits the committed SDL source and extracts it in the private directory.
func (r runner) stageSDL(ctx context.Context) stageResult {
	revision, result := captureCommand(command(ctx, r.dir, "git", "rev-parse", "--verify", gitHead+"^{commit}"))
	if result.ExitCode != 0 {
		return refusal(statusError, "SDL source revision is unavailable", 1)
	}
	args := []string{"stage-sdl", repoRootArgument, r.dir, "--candidate-root", r.dir, "--source-sha", strings.TrimSpace(string(revision)), "--distribution-dir", r.sdlStage()}
	if release.Run(ctx, args, io.Discard, io.Discard) != 0 {
		return refusal(statusFailed, "SDL source selection was refused", 1)
	}
	return pass()
}

// goSDL runs Go in the staged module without services, Python or a workspace.
func (r runner) goSDL(ctx context.Context, args ...string) ([]byte, stageResult) {
	cmd := command(ctx, r.sdlModule(), "go", args...)
	env := []string{}
	for _, value := range cmd.Env {
		name, _, _ := strings.Cut(value, "=")
		if !strings.HasPrefix(name, "RAES_") && !strings.HasPrefix(name, "GOVERNANCE_") && name != "GOFLAGS" {
			env = append(env, value)
		}
	}
	env = append(env, sdlGoFlags)
	cmd.Env = env
	return captureCommand(cmd)
}

func (r runner) sdlStagingSteps() []step {
	run := func(args ...string) func(context.Context) stageResult {
		return func(ctx context.Context) stageResult {
			_, result := r.goSDL(ctx, args...)
			return result
		}
	}
	return []step{
		{"stage-source", r.stageSDL},
		{"dependencies", r.checkSDLDependencies},
		{"build", run("build", "./...")},
		// Vet also compiles each test, so a test cannot import excluded source.
		{"vet", run("vet", "./...")},
	}
}

func (r runner) checkSDLDependencies(ctx context.Context) stageResult {
	data, result := r.goSDL(ctx, "list", "-deps", "-test", "-f", "{{with .Module}}{{.Path}}{{end}}", "./...")
	if result.ExitCode != 0 {
		return result
	}
	modules := strings.Fields(string(data))
	if len(modules) == 0 {
		return refusal(statusError, "staged SDL source has no package inventory", 1)
	}
	if slices.ContainsFunc(modules, sdlForbidden) {
		return refusal(statusFailed, "staged SDL source depends on a runtime module", 1)
	}
	return pass()
}
