// Command devartifact runs the development-artifact acquisition,
// installation and bootstrap operations with the reference arguments and
// output.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/tooling/go/bootstrap"
	"github.com/OpenRAE/rae/implementations/tooling/go/devtool"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

func main() { os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr)) }

// usageError is a command-line usage error with exit status 2.
type usageError string

func (e usageError) Error() string { return string(e) }

type command struct {
	prefix string
	run    func(ctx context.Context, root string, args []string, stdout io.Writer) (int, error)
}

// Kit installation operations.
const (
	cmdImage        = "devcontainer-image"
	cmdOSV          = "osv-scan"
	opInstallPython = "install-python"
	opInstallGo     = "install-go"
	opInstallUV     = "install-uv"
)

var commands = map[string]command{ //nolint:gochecknoglobals // Fixed command table.
	"bootstrap":            {"bootstrap-profile", runBootstrap},
	cmdImage:               {cmdImage, runImage},
	"devcontainer-setup":   {"devcontainer-setup", runSetup},
	"runtime-execution-ci": {"runtime-execution-ci", runTemporal},
	"tool":                 {"devartifact", runTool},
	cmdOSV:                 {cmdOSV, runOSV},
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("devartifact", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("repo-root", ".", "repository root that holds the reviewed authorities")
	if err := flags.Parse(args); err != nil || flags.NArg() == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: devartifact [-repo-root DIR] bootstrap|devcontainer-image|devcontainer-setup|runtime-execution-ci|tool|osv-scan ...")
		return 2
	}
	selected, known := commands[flags.Arg(0)]
	if !known {
		_, _ = fmt.Fprintln(stderr, "devartifact: unknown command", flags.Arg(0))
		return 2
	}
	status, err := selected.run(ctx, *root, flags.Args()[1:], stdout)
	if err == nil {
		return status
	}
	if _, usage := errors.AsType[usageError](err); usage {
		_, _ = fmt.Fprintln(stderr, selected.prefix+":", err)
		return 2
	}
	if _, known := fault.CategoryOf(err); known {
		_, _ = fmt.Fprintln(stderr, selected.prefix+":", err)
		return 1
	}
	_, _ = fmt.Fprintln(stderr, selected.prefix+": the operation could not complete")
	return 70
}

// writeJSON writes Python's default json.dumps form with sorted keys.
func writeJSON(stdout io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	sorted, err := canonjson.Sorted(data, true)
	if err != nil {
		return err
	}
	_, err = stdout.Write(append(governance.PythonSpacedJSON(sorted), '\n'))
	return err
}

// parse accepts options and positional values in any order, as argparse
// does, and returns the positional values.
func parse(name string, args []string, positional int, define func(*flag.FlagSet)) ([]string, error) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	if define != nil {
		define(flags)
	}
	values, options := []string{}, []string{}
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") || args[i] == "-" {
			values = append(values, args[i])
			continue
		}
		options = append(options, args[i])
		if !strings.Contains(args[i], "=") && i+1 < len(args) {
			options = append(options, args[i+1])
			i++
		}
	}
	if err := flags.Parse(options); err != nil || flags.NArg() != 0 || len(values) != positional {
		return nil, usageError("invalid arguments for " + name)
	}
	return values, nil
}

type repeated []string

func (r *repeated) String() string     { return fmt.Sprint(*r) }
func (r *repeated) Set(v string) error { *r = append(*r, v); return nil }

func runBootstrap(ctx context.Context, root string, args []string, stdout io.Writer) (int, error) {
	if len(args) == 0 {
		return 0, usageError("an operation is required")
	}
	operation, rest := args[0], args[1:]
	switch operation {
	case "setup-plan", "inspect-profile", "proof-support":
		values, err := parse(operation, rest, 1, nil)
		if err != nil {
			return 0, err
		}
		return simpleBootstrap(ctx, root, operation, values[0], stdout)
	case "generic-tools":
		var local string
		if _, err := parse(operation, rest, 0, func(f *flag.FlagSet) { f.StringVar(&local, "local-input-root", "", "") }); err != nil {
			return 0, err
		}
		result, err := bootstrap.GenericTools(ctx, root, local)
		if err != nil {
			return 0, err
		}
		return statusOf(result.Outcome == "passed"), writeJSON(stdout, result)
	case "fetch-inputs":
		var ids repeated
		var locator string
		values, err := parse(operation, rest, 2, func(f *flag.FlagSet) {
			f.Var(&ids, "artifact-id", "")
			f.StringVar(&locator, "locator-ref", "", "")
		})
		if err != nil || len(ids) == 0 {
			return 0, usageError("invalid arguments for fetch-inputs")
		}
		payloads, err := bootstrap.Fetch(ctx, root, bootstrap.FetchRequest{HostProfileID: values[0], Kit: values[1], ArtifactIDs: ids, LocatorRef: locator})
		if err != nil {
			return 0, err
		}
		return 0, writeJSON(stdout, payloads)
	case opInstallPython, opInstallGo, opInstallUV:
		return installKit(ctx, root, operation, rest, stdout)
	default:
		return 0, usageError("unknown operation " + operation)
	}
}

func statusOf(passed bool) int {
	if passed {
		return 0
	}
	return 1
}

func simpleBootstrap(ctx context.Context, root, operation, argument string, stdout io.Writer) (int, error) {
	switch operation {
	case "setup-plan":
		plan, err := bootstrap.SetupPlan(root, argument)
		if err != nil {
			return 0, err
		}
		return 0, writeJSON(stdout, plan)
	case "inspect-profile":
		results, err := bootstrap.Inspect(ctx, root, argument)
		if err != nil {
			return 0, err
		}
		passed := true
		for _, result := range results {
			passed = passed && result.Outcome == "passed"
		}
		return statusOf(passed), writeJSON(stdout, results)
	default:
		return 0, writeJSON(stdout, bootstrap.ProofSupport(argument))
	}
}

func installKit(ctx context.Context, root, operation string, args []string, stdout io.Writer) (int, error) {
	var id string
	flagName := map[string]string{opInstallPython: "python-artifact-id", opInstallGo: "go-artifact-id", opInstallUV: "uv-artifact-id"}[operation]
	values, err := parse(operation, args, 2, func(f *flag.FlagSet) { f.StringVar(&id, flagName, "", "") })
	if err != nil || id == "" {
		return 0, usageError("invalid arguments for " + operation)
	}
	install := map[string]func(context.Context, string, string, string, string) (bootstrap.KitPath, error){
		opInstallPython: bootstrap.InstallPython, opInstallGo: bootstrap.InstallGo, opInstallUV: bootstrap.InstallUV,
	}[operation]
	path, err := install(ctx, root, values[0], values[1], id)
	if err != nil {
		return 0, err
	}
	return 0, writeJSON(stdout, path)
}

func runImage(_ context.Context, root string, args []string, stdout io.Writer) (int, error) {
	var host string
	if _, err := parse(cmdImage, args, 0, func(f *flag.FlagSet) { f.StringVar(&host, "host-profile-id", "", "") }); err != nil || host == "" {
		return 0, usageError("--host-profile-id is required")
	}
	plan, err := bootstrap.DevcontainerImage(root, host)
	if err != nil {
		return 0, err
	}
	return 0, writeJSON(stdout, plan)
}

func runSetup(ctx context.Context, root string, args []string, stdout io.Writer) (int, error) {
	if len(args) != 0 {
		return 0, usageError("devcontainer-setup takes no arguments")
	}
	kit, err := bootstrap.DefaultKit()
	if err != nil {
		return 0, err
	}
	return 0, bootstrap.PrepareContainer(ctx, root, kit, stdout)
}

func runTemporal(_ context.Context, root string, args []string, _ io.Writer) (int, error) {
	if len(args) != 2 {
		return 0, usageError("an archive and a destination are required")
	}
	return 0, bootstrap.InstallTemporal(root, args[0], args[1])
}

func runTool(ctx context.Context, root string, args []string, stdout io.Writer) (int, error) {
	var local string
	values, err := parse("tool", args, 1, func(f *flag.FlagSet) { f.StringVar(&local, "local-input", "", "") })
	if err != nil {
		return 0, err
	}
	executable, err := devtool.Ensure(ctx, root, values[0], local)
	if err != nil {
		return 0, err
	}
	_, err = fmt.Fprintln(stdout, executable)
	return 0, err
}

// osvRefusalError reports a scan outcome that the repository policy refuses.
type osvRefusalError string

func (e osvRefusalError) Error() string          { return string(e) }
func (osvRefusalError) Category() fault.Category { return fault.InvalidInput }

// osvFailureError reports a scanner or setup failure.
type osvFailureError string

func (e osvFailureError) Error() string          { return string(e) }
func (osvFailureError) Category() fault.Category { return fault.Operational }

func runOSV(ctx context.Context, root string, args []string, _ io.Writer) (int, error) {
	var lockfile, report string
	if _, err := parse(cmdOSV, args, 0, func(f *flag.FlagSet) {
		f.StringVar(&lockfile, "lockfile", "", "")
		f.StringVar(&report, "report", "", "")
	}); err != nil || lockfile == "" || report == "" {
		return 0, usageError("--lockfile and --report are required")
	}
	if info, err := os.Stat(lockfile); err != nil || !info.Mode().IsRegular() {
		return 0, osvRefusalError("tracked lockfile not found: " + lockfile)
	}
	binary, err := devtool.Ensure(ctx, root, "osv-scanner", "")
	if err != nil {
		return 0, err
	}
	code, err := devtool.ScanOSV(ctx, binary, lockfile, report)
	if err != nil {
		return 0, err
	}
	switch devtool.ClassifyOSV(code) {
	case devtool.OSVClean:
		return 0, nil
	case devtool.OSVFindings:
		return 0, osvRefusalError("osv-scanner reported vulnerabilities (exit code " + strconv.Itoa(code) + "); see " + report)
	case devtool.OSVError:
	}
	return 0, osvFailureError("osv-scanner failed with scanner/setup error exit code " + strconv.Itoa(code) + "; report at " + report)
}
