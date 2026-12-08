package processing

import (
	"context"
	"io"
	"io/fs"
	"path"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/app/modules"
	"github.com/OpenRAE/rae/implementations/go/processor/analysis"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// The analysis kinds of the processor commands.
const (
	Satisfiability = "satisfiability"
	ExploitPath    = "exploit-path"
)

// maxAnalysisInputBytes bounds an exploit-path input read; the analysis
// owner applies the same bound when it admits the input.
const maxAnalysisInputBytes = 16 << 20

// AnalysisRequest selects one analysis of a scenario or an input document.
// Profile is empty for the governed default profile. SolverPath names the
// Z3 executable of a satisfiability analysis. Cache is the module cache
// directory; empty selects the user cache.
type AnalysisRequest struct {
	Kind       string
	Files      fs.FS
	Name       string
	Profile    string
	SolverPath string
	Cache      string
}

// Evidence is the replayable evidence document of one analysis. Unsupported
// reports a typed, fail-closed result outside the selected theory.
type Evidence struct {
	Document    map[string]any
	Unsupported bool
}

// Analyze runs one analysis. A refused input, a refused solver and an
// operational failure are classified errors.
func Analyze(ctx context.Context, request AnalysisRequest) (Evidence, error) {
	native := analysis.Request{Kind: request.Kind}
	if request.Profile != "" {
		native.Options = map[string]any{"profile": request.Profile}
	}
	switch request.Kind {
	case Satisfiability:
		solver, err := analysis.OpenSolver(request.SolverPath)
		if err != nil {
			return Evidence{}, err
		}
		registry, err := modules.OpenRegistry(request.Files, request.Name, request.Cache)
		if err != nil {
			return Evidence{}, err
		}
		defer func() { _ = registry.Close() }()
		options := sdl.DefaultParseOptions()
		options.MigrationPolicy = sdl.AcceptMigration
		native.Source = &analysis.SourceInput{Source: sdl.SourceContext{Root: request.Name, FS: request.Files, Trust: registry}, Options: options}
		native.Solver = solver
	case ExploitPath:
		data, err := readBounded(request.Files, request.Name, maxAnalysisInputBytes)
		if err != nil {
			return Evidence{}, err
		}
		native.Input = &analysis.JSONInput{SourceID: path.Base(request.Name), Data: data}
	default:
		return Evidence{}, fault.New(fault.InvalidInput, "analysis-kind-unknown", nil)
	}
	result, err := analysis.AnalyzeContext(ctx, native)
	if err != nil {
		return Evidence{}, err
	}
	return Evidence{Document: result.Document, Unsupported: result.Document["outcome"] == "unsupported"}, nil
}

// readBounded reads at most limit bytes and refuses a larger input.
func readBounded(files fs.FS, name string, limit int64) ([]byte, error) {
	file, err := files.Open(name)
	if err != nil {
		return nil, fault.New(fault.Operational, "input-unreadable", err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, fault.New(fault.Operational, "input-unreadable", err)
	}
	if int64(len(data)) > limit {
		return nil, fault.New(fault.InvalidInput, "input-too-large", nil)
	}
	return data, nil
}
