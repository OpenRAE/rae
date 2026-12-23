// Package cli provides the authoring leaf commands of raes. Each leaf binds
// its arguments, calls one application service, writes the result and
// returns the exit status. A leaf never exits the process and never changes
// process state; the host owns dispatch, root options and logging.
package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/OpenRAE/rae/implementations/go/internal/base/logrecord"
)

// UnexpectedStatus is the exit status of an unexpected failure (ADR-116).
const UnexpectedStatus = 70

// usageStatus is the exit status of a usage error.
const usageStatus = 2

// The command groups and operand names of the leaves.
const (
	groupSDL       = "sdl"
	groupSemantic  = "semantic"
	groupProcessor = "processor"
	operandPath    = "PATH"
	operandSDL     = "SDL"
	leafFormat     = "format"
	leafResolve    = "resolve"
	leafVerify     = "verify-imports"
	leafPublish    = "publish"
)

// solverVariable names the environment variable that selects the Z3 executable.
const solverVariable = "RAES_Z3"

// noClose is the release function of an input that needs no release.
func noClose() {
	// Standard input and a refused workspace hold no resource to release.
}

// Streams are the standard streams of one command run.
type Streams struct {
	In       io.Reader
	Out, Err io.Writer
}

// Host supplies the process inputs of the leaves. Dir is the base of
// relative paths; empty selects the process directory. Cache is the module
// cache directory; empty selects the user cache. Solver returns the Z3
// executable path; nil selects FindSolver.
type Host struct {
	Dir     string
	Release string
	Cache   string
	Solver  func() (string, error)
}

// Leaf is one retained leaf command. Run gets the arguments after the leaf
// path and returns the exit status.
type Leaf struct {
	Parameters []Parameter
	Path       []string
	Summary    string
	Run        func(ctx context.Context, args []string, streams Streams) int
}

// Leaves returns new records for every authoring leaf command.
func Leaves(host Host) []Leaf {
	return []Leaf{
		host.leaf(formatSpec()), host.leaf(resolveSpec()), host.leaf(verifySpec()), host.leaf(publishSpec()),
		host.semantic("parse", "Perform bounded decoding and typed construction without a validity claim."),
		host.semantic("validate", "Run the owning structural and semantic admission checks."),
		host.semantic("normalize", "Emit a deterministic normalized representation and provenance."),
		host.semantic("resolve", "Resolve and inspect local SDL declarations without acquisition or writes."),
		host.semantic("compile", "Compile SDL and emit a bounded typed runtime-model summary."),
		host.semantic("transform", "Apply one explicitly selected OpenRAE-owned transformation."),
		host.semantic("inspect", "Inspect admitted typed artifacts without exposing raw values."),
		host.semantic(groupConformance, "Run OpenRAE-owned local conformance checks without invoking a target."),
		host.leaf(manifestSpec()), host.leaf(planSpec()), host.leaf(reconcileSpec()),
		host.leaf(satisfiabilitySpec()), host.leaf(exploitPathSpec()), host.leaf(conformanceSpec()), host.leaf(backendFixturesSpec()),
	}
}

// FindSolver returns the Z3 executable: RAES_Z3 when it is set, else the z3
// executable on PATH. The analysis owner admits the executable by digest
// before it runs, so a different executable is refused.
func FindSolver() (string, error) {
	if configured := os.Getenv(solverVariable); configured != "" {
		return configured, nil
	}
	found, err := exec.LookPath("z3")
	if err != nil {
		return "", err
	}
	return filepath.Abs(found)
}

// spec declares one leaf: its path, operands, options and action.
type spec struct {
	path         []string
	summary      string
	operands     []string
	define       func(flags *pflag.FlagSet) func(context.Context, call) int
	textOperands bool
}

// call is one bound invocation of a leaf.
type call struct {
	flags    *pflag.FlagSet
	host     Host
	streams  Streams
	operands []string
	usage    func(message string) int
}

func (h Host) leaf(s spec) Leaf {
	return Leaf{Path: s.path, Summary: s.summary, Parameters: s.parameters(), Run: func(ctx context.Context, args []string, streams Streams) (status int) {
		defer func() {
			if recovered := recover(); recovered != nil {
				status = unexpected(ctx, s.path, fmt.Errorf("panic: %T", recovered))
			}
		}()
		flags := pflag.NewFlagSet(strings.Join(s.path, " "), pflag.ContinueOnError)
		flags.SetOutput(io.Discard)
		flags.Usage = func() {
			// The leaf writes its own usage text; pflag must write nothing.
		}
		help := flags.Bool("help", false, "Show this message and exit.")
		action := s.define(flags)
		if err := flags.Parse(args); err != nil {
			return s.usage(streams, err.Error())
		}
		if *help {
			s.help(streams, flags)
			return 0
		}
		operands := flags.Args()
		if len(operands) < len(s.operands) {
			return s.usage(streams, "Missing argument '"+s.operands[len(operands)]+"'.")
		}
		if len(operands) > len(s.operands) {
			return s.usage(streams, "Got unexpected extra argument ("+strings.Join(operands[len(s.operands):], " ")+")")
		}
		return action(ctx, call{flags: flags, host: h, streams: streams, operands: operands, usage: func(message string) int { return s.usage(streams, message) }})
	}}
}

func (s spec) usageLine() string {
	return "Usage: raes " + strings.Join(s.path, " ") + " [OPTIONS] " + strings.Join(s.operands, " ")
}

// usage writes a usage error in the reference form and returns status 2.
func (s spec) usage(streams Streams, message string) int {
	_, _ = fmt.Fprintf(streams.Err, "%s\nTry 'raes %s --help' for help.\n\nError: %s\n", strings.TrimSpace(s.usageLine()), strings.Join(s.path, " "), message)
	return usageStatus
}

func (s spec) help(streams Streams, flags *pflag.FlagSet) {
	_, _ = fmt.Fprintf(streams.Out, "%s\n\n  %s\n\nOptions:\n%s", strings.TrimSpace(s.usageLine()), s.summary, flags.FlagUsages())
}

// unexpected logs one value-free record and returns status 70.
func unexpected(ctx context.Context, path []string, err error) int {
	slog.ErrorContext(ctx, "command stopped after an unexpected error", slog.String("command", strings.Join(path, " ")), slog.String("failure", logrecord.Describe(err)))
	return UnexpectedStatus
}

// choice returns a usage message when value is not one of the choices.
func choice(name, value string, choices ...string) string {
	if slices.Contains(choices, value) {
		return ""
	}
	return fmt.Sprintf("Invalid value for '%s': '%s' is not one of '%s'.", name, value, strings.Join(choices, "', '"))
}

// path returns the host path of an operator-supplied path.
func (c call) path(name string) string {
	if filepath.IsAbs(name) || c.host.Dir == "" {
		return name
	}
	return filepath.Join(c.host.Dir, name)
}

// existing checks a path operand or option the way the reference does: the
// path must exist. It returns a usage message on failure.
func (c call) existing(label, name string) string {
	if _, err := os.Stat(c.path(name)); err != nil {
		return "Invalid value for '" + label + "': Path '" + name + "' does not exist."
	}
	return ""
}

// errorf writes one standard-error line.
func (c call) errorf(format string, args ...any) {
	_, _ = fmt.Fprintf(c.streams.Err, format+"\n", args...)
}
