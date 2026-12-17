package parity

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

// consoleBinary is built once from the current product source. Every replay
// runs the executable in its own case directory, without changing process cwd.
var consoleBinary = sync.OnceValues(func() (string, error) { //nolint:gochecknoglobals // Immutable compiled data or a synchronized process-level cache.
	here, err := os.Getwd()
	if err != nil {
		return "", err
	}
	module, err := filepath.Abs(filepath.Join(here, "../.."))
	if err != nil {
		return "", err
	}
	environment := append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOSUMDB=off")
	name := "raes"
	args := []string{"build", "-mod=readonly"}
	if consoleCoverageDirectory() != "" {
		coverageArgs, _, coverageErr := consoleCoverageBuild(module, environment, "")
		if coverageErr != nil {
			return "", coverageErr
		}
		args = append(args, coverageArgs...)
		name += "-covered-" + consoleCoverageMode()
	}
	output := filepath.Join(module, "../../.cache/issue-1797-cli", name)
	if err = os.MkdirAll(filepath.Dir(output), 0o700); err != nil {
		return "", err
	}
	args = append(args, "-ldflags", "-X github.com/OpenRAE/rae/implementations/go/runtime/release.version="+recordedReleaseVersion, "-o", output, "./cmd/raes")
	executable, err := consoleGoExecutable()
	if err != nil {
		return "", err
	}
	command := exec.Command(executable, args...) //nolint:gosec // Resolved Go executable and fixed source arguments; the shared build outlives individual replay cancellation.
	command.Dir = module
	command.Env = environment
	if err = command.Run(); err != nil {
		return "", errors.New("composed console build failed")
	}
	return output, nil
})

func runComposedConsole(ctx context.Context, dir string, args []string, stdin []byte) (int, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	executable, err := consoleBinary()
	if err != nil {
		return 0, nil, err
	}
	command := exec.CommandContext(ctx, executable, args...) //nolint:gosec // This executable was built above; arguments are the trusted recorded test invocation.
	command.Dir = dir
	command.Stdin = bytes.NewReader(stdin)
	command.Env = os.Environ()
	if coverage := consoleCoverageDirectory(); coverage != "" {
		command.Env = append(command.Env, "GOCOVERDIR="+coverage)
	}
	if solver := os.Getenv("RAES_TEST_Z3"); solver != "" {
		command.Env = append(command.Env, "RAES_Z3="+solver)
	}
	var output bytes.Buffer
	command.Stdout = &output
	err = command.Run()
	if err == nil {
		return 0, output.Bytes(), nil
	}
	if exited, ok := errors.AsType[*exec.ExitError](err); ok {
		return exited.ExitCode(), output.Bytes(), nil
	}
	return 0, nil, err
}
