package release

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

type boundedOutput struct {
	data     bytes.Buffer
	limit    int
	overflow bool
	cancel   context.CancelFunc
}

func (b *boundedOutput) Len() int      { return b.data.Len() }
func (b *boundedOutput) Bytes() []byte { return b.data.Bytes() }

func (b *boundedOutput) Write(data []byte) (int, error) {
	if b.overflow || len(data) > b.limit-b.Len() {
		b.overflow = true
		if b.cancel != nil {
			b.cancel()
		}
		return len(data), nil
	}
	return b.data.Write(data)
}

func releaseEnvironment(verifier bool) []string {
	env := []string{"LC_ALL=C", "LANG=C", "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=-mod=readonly", "CGO_ENABLED=0", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_NO_REPLACE_OBJECTS=1"}
	for _, name := range []string{"PATH", "HOME", "TMPDIR", "GOROOT", "GOPATH", "GOMODCACHE", "GOCACHE"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	if verifier {
		if token := os.Getenv("GH_TOKEN"); token != "" {
			env = append(env, "GH_TOKEN="+token)
		}
	}
	return env
}

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return stopProcessGroup(cmd) }
	cmd.WaitDelay = time.Second
}

func stopProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil || cmd.Process.Pid <= 1 {
		return os.ErrProcessDone
	}
	err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}

func execute(ctx context.Context, executable, dir string, args, env []string, input []byte, limit int) ([]byte, error) {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	// The caller fixes the executable and validates selectors; no shell is used.
	cmd := exec.CommandContext(child, executable, args...) // #nosec G204 G702 -- Fixed trusted executable and argument vector, never a shell or candidate-selected command.
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(input)
	configureProcessGroup(cmd)
	defer func() { _ = stopProcessGroup(cmd) }()
	output := &boundedOutput{limit: limit, cancel: cancel}
	diagnostics := &boundedOutput{limit: limit, cancel: cancel}
	cmd.Stdout = output
	cmd.Stderr = diagnostics
	err := cmd.Run()
	if output.overflow || diagnostics.overflow {
		return nil, refuse("verifier-output-oversized")
	}
	if child.Err() != nil {
		return nil, refuse("verifier-unavailable")
	}
	if err != nil {
		if _, ok := errors.AsType[*exec.ExitError](err); ok {
			return nil, refuse("verifier-rejected")
		}
		return nil, refuse("verifier-unavailable")
	}
	return output.Bytes(), nil
}

func runVerifierProcess(ctx context.Context, executable string, args []string) ([]byte, error) {
	child, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	return execute(child, executable, "", args, releaseEnvironment(true), nil, verifierLimit)
}
