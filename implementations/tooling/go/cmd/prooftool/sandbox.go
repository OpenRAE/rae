package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const readOnlyBindFlag = "--ro-bind"
const setEnvFlag = "--setenv"

const (
	bubblewrap = "/usr/bin/bwrap"
	locale     = "C.UTF-8"
	platform   = "linux-x86_64"
	sessionID  = "Participant_Opacity"
)

type commandBudget struct {
	wall                            time.Duration
	cpu, memory, files, descriptors int64
}

func isabelleBudget() commandBudget {
	return commandBudget{wall: 600 * time.Second, cpu: 600, memory: 32 << 30, files: 4 << 30, descriptors: 256}
}

func sandboxStart(directories ...string) []string {
	args := []string{bubblewrap, "--unshare-net", "--unshare-pid", "--unshare-ipc", "--unshare-uts",
		"--die-with-parent", "--new-session", "--clearenv"}
	for _, directory := range directories {
		args = append(args, "--dir", directory)
	}
	return args
}

func mountRuntime(args []string, paths ...string) []string {
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			args = append(args, readOnlyBindFlag, path, path)
		}
	}
	return args
}

func isabelleSandbox(home, session, state string) []string {
	args := sandboxStart("/opt", "/workspace", "/usr", "/usr/share", "/etc", "/var", "/var/cache")
	args = mountRuntime(args, "/usr/bin", "/usr/lib", "/usr/lib64", "/usr/share/locale", "/usr/share/fontconfig",
		"/usr/share/fonts", "/usr/share/zoneinfo", "/lib", "/lib64", "/etc/fonts", "/etc/ld.so.cache", "/var/cache/fontconfig")
	return append(args, readOnlyBindFlag, home, "/opt/isabelle", readOnlyBindFlag, session, "/workspace/session",
		"--bind", state, "/state", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp",
		"--chdir", "/workspace", setEnvFlag, "PATH", "/usr/bin", setEnvFlag, "HOME", "/state/user",
		setEnvFlag, "USER_HOME", "/state/user", setEnvFlag, "ISABELLE_HOME_USER", "/state/isabelle-user",
		setEnvFlag, "TMPDIR", "/tmp", setEnvFlag, "LANG", locale, setEnvFlag, "LC_ALL", locale,
		setEnvFlag, "TZ", "UTC", "/opt/isabelle/bin/isabelle", "build", "-o", "threads=2", "-o",
		"timeout=300", "-D", "/workspace/session")
}

func (budget commandBudget) args(argv []string) []string {
	return append([]string{"--core=0", "--cpu=" + strconv.FormatInt(budget.cpu, 10),
		"--as=" + strconv.FormatInt(budget.memory, 10), "--nofile=" + strconv.FormatInt(budget.descriptors, 10),
		"--fsize=" + strconv.FormatInt(budget.files, 10), "--"}, argv...)
}

func runSandbox(ctx context.Context, stage string, budget commandBudget, argv []string, combine bool) ([]byte, []byte, error) {
	stdout, err := os.CreateTemp(stage, "tool-stdout-")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = stdout.Close() }()
	stderr, err := os.CreateTemp(stage, "tool-stderr-")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = stderr.Close() }()
	if combine {
		stderr = stdout
	}
	runErr := executeSandbox(ctx, budget, argv, stdout, stderr)
	out, err := readRegular(stdout.Name(), modelLimit)
	if err != nil {
		return nil, nil, refusal("tool output exceeded the verification bound or could not be read")
	}
	if combine {
		return out, nil, runErr
	}
	errout, err := readRegular(stderr.Name(), budget.files)
	if err != nil {
		return nil, nil, err
	}
	return out, errout, runErr
}

func executeSandbox(ctx context.Context, budget commandBudget, argv []string, stdout, stderr *os.File) error {
	bounded, cancel := context.WithTimeout(ctx, budget.wall)
	defer cancel()
	cmd := exec.CommandContext(bounded, "/usr/bin/prlimit", budget.args(argv)...) // #nosec G204 -- Fixed executable, budgets and sandbox argument grammar.
	cmd.Env = []string{}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killSandbox(cmd.Process.Pid) }
	if err := cmd.Start(); err != nil {
		return errSandboxSpawn
	}
	defer func() { _ = killSandbox(cmd.Process.Pid) }()
	err := cmd.Wait()
	if bounded.Err() != nil {
		return bounded.Err()
	}
	return err
}

func killSandbox(pid int) error {
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}

func prepareIsabelleState(stage string, session proofSession) (string, string, error) {
	state := filepath.Join(stage, "state")
	input := filepath.Join(stage, "session")
	if err := os.MkdirAll(filepath.Join(state, "isabelle-user", "etc"), 0o700); err != nil {
		return "", "", err
	}
	for _, directory := range []string{filepath.Join(state, "user"), input} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			return "", "", err
		}
	}
	settings := "ISABELLE_TOOL_JAVA_OPTIONS=\"-Djava.awt.headless=true -Xms256m -Xmx2048m -Xss8m\"\n" +
		"ML_OPTIONS=\"--minheap 256 --maxheap 2048\"\n"
	for name, content := range map[string][]byte{
		filepath.Join(state, "isabelle-user", "etc", "settings"): []byte(settings),
		filepath.Join(input, "ROOT"):                             session.root,
		filepath.Join(input, sessionID+".thy"):                   session.theory,
	} {
		if err := os.WriteFile(name, content, 0o600); err != nil {
			return "", "", err
		}
	}
	return state, input, nil
}

func prepareIsabelleHome(ctx context.Context, root, sandbox string) (string, error) {
	if !supportedHost() {
		return "", refusal("unsupported Isabelle proof host")
	}
	if err := requireHostRuntime(ctx, sandbox); err != nil {
		return "", err
	}
	return requireInstallation(ctx, root, isabelleSelection())
}

func replayIsabelle(ctx context.Context, root string, session proofSession) (map[string]any, error) {
	home, err := prepareIsabelleHome(ctx, root, bubblewrap)
	if err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp("", "raes-isabelle-proof-")
	if err != nil {
		return nil, refusal("the private proof state could not be prepared")
	}
	defer func() { _ = os.RemoveAll(stage) }()
	state, input, err := prepareIsabelleState(stage, session)
	if err != nil {
		return nil, refusal("the private proof state could not be prepared")
	}
	output, _, err := runSandbox(ctx, stage, isabelleBudget(), isabelleSandbox(home, input, state), true)
	if verifyErr := verifyIsabelleOutput(output, err); verifyErr != nil {
		return nil, verifyErr
	}
	return isabelleResult(), nil
}

func verifyIsabelleOutput(output []byte, runErr error) error {
	switch {
	case errors.Is(runErr, context.DeadlineExceeded):
		return refusal("Isabelle proof replay exceeded its wall-time bound")
	case errors.Is(runErr, errSandboxSpawn):
		return refusal("the offline proof sandbox could not start")
	case runErr != nil && sandboxSetupError(output):
		return refusal("bubblewrap network isolation is unavailable for offline proof replay")
	case runErr != nil && len(output) != 0:
		detail := []rune(strings.TrimSpace(string(output)))
		detail = detail[max(0, len(detail)-4096):]
		return refusal("Isabelle kernel rejected the fixed proof session:\n" + string(detail))
	case runErr != nil:
		if _, known := errors.AsType[refusal](runErr); known {
			return runErr
		}
		return refusal("Isabelle kernel rejected the fixed proof session")
	case strings.Contains(string(output), "Unfinished session(s)") || !strings.Contains(string(output), "Finished "+sessionID):
		return refusal("Isabelle build did not report a finished proof session")
	default:
		return nil
	}
}
