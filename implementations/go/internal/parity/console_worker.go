package parity

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type consoleRequest struct {
	Dir   string   `json:"dir"`
	Args  []string `json:"args"`
	Stdin []byte   `json:"stdin"`
}

type consoleResponse struct {
	Code    int    `json:"code"`
	Stdout  []byte `json:"stdout"`
	PID     int    `json:"pid"`
	Failure string `json:"failure"`
}

type corpusConsole struct {
	command                                            *exec.Cmd
	input                                              io.WriteCloser
	encoder                                            *json.Encoder
	decoder                                            *json.Decoder
	coverageDir, coverageDestination, coveragePackages string
}

type consoleBuild struct{ executable, coveragePackages string }

// Root dispatch owns process state. One isolated worker serializes invocations
// while sharing the same immutable owners that a long-lived Go host shares.
var consoleWorker = struct { //nolint:gochecknoglobals // This synchronized test-only worker has one process lifetime.
	sync.Mutex

	worker *corpusConsole
}{}

var consoleWorkerBinary = sync.OnceValues(buildConsoleWorker) //nolint:gochecknoglobals // The fixture binary is immutable for this test process.

// Resolve the configured Go executable once. Module toolchain selection remains
// with Go; every build, inventory, and counter merge uses the same executable.
var consoleGoExecutable = sync.OnceValues(func() (string, error) { //nolint:gochecknoglobals // Fixture builds share one resolved tool executable.
	return exec.LookPath("go")
})

func buildConsoleWorker() (consoleBuild, error) {
	here, err := os.Getwd()
	if err != nil {
		return consoleBuild{}, err
	}
	module, err := filepath.Abs(filepath.Join(here, "../.."))
	if err != nil {
		return consoleBuild{}, err
	}
	environment := append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOSUMDB=off")
	name := "console-worker"
	args := []string{"build", "-mod=readonly"}
	packages := ""
	if consoleCoverageDirectory() != "" {
		var coverageArgs []string
		coverageArgs, packages, err = consoleCoverageBuild(module, environment, "github.com/OpenRAE/rae/implementations/go/internal/testdata/consoleworker")
		if err != nil {
			return consoleBuild{}, err
		}
		args = append(args, coverageArgs...)
		name += "-covered-" + consoleCoverageMode()
	}
	output := filepath.Join(module, "../../.cache/issue-1797-cli", name)
	if err = os.MkdirAll(filepath.Dir(output), 0o700); err != nil {
		return consoleBuild{}, err
	}
	args = append(args, "-ldflags", "-X github.com/OpenRAE/rae/implementations/go/runtime/release.version="+recordedReleaseVersion, "-o", output, "./internal/testdata/consoleworker")
	executable, err := consoleGoExecutable()
	if err != nil {
		return consoleBuild{}, err
	}
	build := exec.Command(executable, args...) //nolint:noctx,gosec // Resolved Go executable and fixed fixture arguments; construction is shared by corpus requests.
	build.Dir, build.Env = module, environment
	if err = build.Run(); err != nil {
		return consoleBuild{}, errors.New("corpus console build failed")
	}
	return consoleBuild{output, packages}, nil
}

func consoleCoverageBuild(module string, environment []string, extraPackage string) ([]string, string, error) {
	// Inventory package names without loading dependencies outside this test group.
	executable, err := consoleGoExecutable()
	if err != nil {
		return nil, "", err
	}
	list := exec.Command(executable, "list", "-find", "./...") //nolint:noctx,gosec // The shared resolved Go executable inventories this fixture's module.
	list.Dir, list.Env = module, environment
	var diagnostic strings.Builder
	list.Stderr = &diagnostic
	packages, err := list.Output()
	if err != nil {
		return nil, "", fmt.Errorf("console coverage package inventory failed: %s: %w", strings.TrimSpace(diagnostic.String()), err)
	}
	product := strings.Join(strings.Fields(string(packages)), ",")
	// Published mains are in the product inventory. A test driver's main must
	// also be instrumented for Go's process-exit collector; its statements are
	// removed when its data joins the product data.
	selected := product
	if extraPackage != "" {
		selected += "," + extraPackage
	}
	return []string{"-cover", "-covermode=" + consoleCoverageMode(), "-coverpkg=" + selected}, product, nil
}

func consoleCoverageMode() string {
	if mode := testing.CoverMode(); mode != "" {
		return mode
	}
	return "atomic"
}

func consoleCoverageDirectory() string {
	if option := flag.Lookup("test.gocoverdir"); option != nil && option.Value.String() != "" {
		return option.Value.String()
	}
	return os.Getenv("GOCOVERDIR")
}

func startCorpusConsole() (*corpusConsole, error) {
	built, err := consoleWorkerBinary()
	if err != nil {
		return nil, err
	}
	command := exec.Command(built.executable) //nolint:noctx,gosec // One worker owns several requests; cancellation kills it explicitly below.
	command.Env = os.Environ()
	if solver := os.Getenv("RAES_TEST_Z3"); solver != "" {
		command.Env = append(command.Env, "RAES_Z3="+solver)
	}
	destination := consoleCoverageDirectory()
	directory := ""
	if destination != "" {
		directory, err = os.MkdirTemp(filepath.Dir(destination), "console-counters-")
		if err != nil {
			return nil, err
		}
		command.Env = append(command.Env, "GOCOVERDIR="+directory)
	}
	worker, err := openCorpusConsole(command)
	if err != nil {
		_ = os.RemoveAll(directory)
		return nil, err
	}
	worker.coverageDir, worker.coverageDestination, worker.coveragePackages = directory, destination, built.coveragePackages
	return worker, nil
}

func openCorpusConsole(command *exec.Cmd) (*corpusConsole, error) {
	input, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := command.StdoutPipe()
	if err != nil {
		_ = input.Close()
		return nil, err
	}
	if err = command.Start(); err != nil {
		_ = input.Close()
		_ = output.Close()
		return nil, err
	}
	return &corpusConsole{command: command, input: input, encoder: json.NewEncoder(input), decoder: json.NewDecoder(output)}, nil
}

func runCorpusConsole(ctx context.Context, dir string, args []string, stdin []byte) (consoleResponse, error) {
	consoleWorker.Lock()
	defer consoleWorker.Unlock()
	if err := ctx.Err(); err != nil {
		return consoleResponse{}, err
	}
	if consoleWorker.worker == nil {
		worker, err := startCorpusConsole()
		if err != nil {
			return consoleResponse{}, err
		}
		consoleWorker.worker = worker
	}
	worker := consoleWorker.worker
	type outcome struct {
		response consoleResponse
		err      error
	}
	finished := make(chan outcome, 1)
	go func() {
		var response consoleResponse
		err := worker.encoder.Encode(consoleRequest{Dir: dir, Args: args, Stdin: stdin})
		if err == nil {
			err = worker.decoder.Decode(&response)
		}
		finished <- outcome{response, err}
	}()
	select {
	case result := <-finished:
		if result.err != nil {
			_ = stopCorpusConsoleLocked(true)
			return consoleResponse{}, result.err
		}
		if result.response.Failure != "" {
			return consoleResponse{}, errors.New(result.response.Failure)
		}
		return result.response, nil
	case <-ctx.Done():
		_ = stopCorpusConsoleLocked(true)
		<-finished
		return consoleResponse{}, ctx.Err()
	}
}

func stopCorpusConsole() error {
	consoleWorker.Lock()
	defer consoleWorker.Unlock()
	return stopCorpusConsoleLocked(false)
}

func stopCorpusConsoleLocked(kill bool) (err error) {
	worker := consoleWorker.worker
	if worker == nil {
		return nil
	}
	consoleWorker.worker = nil
	_ = worker.input.Close()
	if kill {
		_ = worker.command.Process.Kill()
	}
	err = worker.command.Wait()
	if worker.coverageDir != "" {
		defer func() { err = errors.Join(err, os.RemoveAll(worker.coverageDir)) }()
	}
	if kill {
		return nil
	}
	if err != nil || worker.coverageDir == "" {
		return err
	}
	// Retain every product statement and exclude only this test driver's main.
	executable, err := consoleGoExecutable()
	if err != nil {
		return err
	}
	merge := exec.Command(executable, "tool", "covdata", "merge", "-i="+worker.coverageDir, "-o="+worker.coverageDestination, "-pkg="+worker.coveragePackages) //nolint:noctx,gosec // Suite cleanup uses a fixed Go subcommand and fixture-owned coverage paths.
	return merge.Run()
}
