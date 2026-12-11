package verification

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const outputLimit = 16 * 1024 * 1024

type capture struct {
	data     bytes.Buffer
	exceeded bool
}

func (c *capture) Write(data []byte) (int, error) {
	if len(data) > outputLimit-c.data.Len() {
		c.exceeded = true
		return len(data), nil
	}
	if !c.exceeded {
		_, _ = c.data.Write(data)
	}
	return len(data), nil
}

func (c *capture) output() []byte {
	if c.exceeded {
		return nil
	}
	return c.data.Bytes()
}

func command(ctx context.Context, dir, tool string, args ...string) *exec.Cmd {
	// Callers select fixed tools or binaries built in the private CI directory.
	cmd := exec.CommandContext(ctx, tool, args...) // #nosec G204 G702 -- Callers use fixed executables and validate selectors before constructing arguments. No shell is used.
	cmd.Dir = dir
	cmd.Env = commandEnvironment()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return stopProcessGroup(cmd) }
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func commandEnvironment() []string {
	env := make([]string, 0)
	for _, name := range []string{
		"PATH", "HOME", "LANG", "LC_ALL", "TZ", "TMPDIR", "TMP", "TEMP",
		"GOROOT", "GOPATH", "GOCACHE", "GOMODCACHE", "GOTMPDIR", "CGO_ENABLED",
		"GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM",
		"CI", "GITHUB_ACTIONS", "RUNNER_ENVIRONMENT", "GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT",
		"RAES_TEST_Z3", "RAES_SEMANTIC_ORACLE", "RAES_FORMAT_BYTE_ORACLE", "RAES_TEST_PG_HOST",
		"RAES_GO_TEMPORAL_INTEGRATION", "RAES_TEST_TEMPORAL_ADDRESS",
		"RAES_GO_TEST_SANDBOX_IMAGE",
		"RAES_PARITY_REQUIRE_COMPLETE", "GOVERNANCE_REFERENCE_PYTHON", "GOVERNANCE_REFERENCE_TOOLING_PYTHON",
	} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return append(env, "GOENV=off", "GOWORK=off", "GOFLAGS=-mod=readonly", "GOTOOLCHAIN=local")
}

func stopProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil || cmd.Process.Pid < 2 {
		return os.ErrProcessDone
	}
	err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}

func runCommand(cmd *exec.Cmd) stageResult {
	err := cmd.Run()
	if err == nil {
		return pass()
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() > 0 {
		return refusal(statusFailed, "check exited with a failure", exit.ExitCode())
	}
	return refusal(statusError, "check could not run", 126)
}

func captureCommand(cmd *exec.Cmd) ([]byte, stageResult) {
	var output capture
	cmd.Stdout = &output
	result := runCommand(cmd)
	if output.exceeded {
		return nil, refusal(statusError, "command output exceeds the limit", 1)
	}
	return output.output(), result
}

// Repository-scoped Git overrides would also affect the governance owner's Git calls.
func gitScopeOverride() bool {
	for _, name := range []string{
		"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
		"GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE",
		"GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX", "GIT_SHALLOW_FILE", "GIT_COMMON_DIR",
	} {
		if os.Getenv(name) != "" {
			return true
		}
	}
	return false
}
