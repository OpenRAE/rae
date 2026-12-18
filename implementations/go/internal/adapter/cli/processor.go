package cli

import (
	"context"
	"errors"
	"io"

	"github.com/spf13/pflag"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/app/processing"
)

const formatJSON = "json"

// optionFormat names the output format option in refusal messages.
const optionFormat = "--format"

func manifestSpec() spec {
	return spec{path: []string{groupProcessor, "manifest"}, summary: "Print the reference processor manifest.",
		define: func(*pflag.FlagSet) func(context.Context, call) int {
			return func(ctx context.Context, c call) int { return c.manifest(ctx) }
		}}
}

func (c call) manifest(ctx context.Context) int {
	manifest, err := processing.Manifest(c.host.Release)
	if err == nil {
		err = c.writeJSON(manifest)
	}
	if err != nil {
		return unexpected(ctx, []string{groupProcessor, "manifest"}, err)
	}
	return 0
}

// target returns the planning target: the supplied manifest, or the
// reference dry-run manifest. A refused manifest is a usage error.
func (c call) target(ctx context.Context, manifestPath string) (binding.BackendManifestV2, int, bool) {
	if manifestPath == "" {
		manifest, err := processing.DefaultManifest(c.host.Release)
		if err != nil {
			return manifest, unexpected(ctx, []string{groupProcessor}, err), false
		}
		return manifest, 0, true
	}
	if message := c.existing("--manifest", manifestPath); message != "" {
		return binding.BackendManifestV2{}, c.usage(message), false
	}
	raw, err := readLimited(c.path(manifestPath), processing.MaxManifestBytes)
	if err != nil {
		return binding.BackendManifestV2{}, c.usage("Invalid value: manifest exceeds the 1048576-byte limit or is not readable"), false
	}
	manifest, err := processing.LoadManifest(raw)
	var refused *processing.ManifestError
	switch {
	case errors.As(err, &refused):
		return manifest, c.usage("Invalid value: " + refused.Error()), false
	case err != nil:
		return manifest, unexpected(ctx, []string{groupProcessor}, err), false
	}
	return manifest, 0, true
}

// writeReport writes a dry-run document. An invalid document is still
// written in full, with status 1.
func (c call) writeReport(ctx context.Context, report processing.Report, path []string) int {
	if err := c.writeJSON(report.Document); err != nil {
		return unexpected(ctx, path, err)
	}
	if !report.Valid {
		return 1
	}
	return 0
}

// compileRefusal reports an expected SDL, compiler, planner or import refusal.
func compileRefusal(err error) bool {
	return classified(err, fault.InvalidInput, fault.Operational, fault.EvidenceIntegrity, fault.NotFound)
}

func planSpec() spec {
	return spec{path: []string{groupProcessor, "plan"}, summary: "Compile an SDL scenario and emit its execution plan as published-contract JSON.", operands: []string{operandSDL},
		define: func(flags *pflag.FlagSet) func(context.Context, call) int {
			manifest := flags.String("manifest", "", "Backend-manifest-v2 JSON to plan against (defaults to the reference dry-run manifest).")
			pathOption(flags, "manifest", true)
			annotate(flags, "manifest", "name", "manifest_path")
			format := flags.String("format", "", "Output format for the compiled plan.")
			annotate(flags, "format", "name", "output_format")
			choiceOption(flags, "format", true, formatJSON)
			return func(ctx context.Context, c call) int { return c.plan(ctx, *manifest, *format, flags.Changed("format")) }
		}}
}

func (c call) plan(ctx context.Context, manifestPath, format string, formatGiven bool) int {
	path := []string{groupProcessor, "plan"}
	name := c.operands[0]
	if message := c.existing(operandSDL, name); message != "" {
		return c.usage(message)
	}
	if !formatGiven {
		return c.usage("Missing option '--format'.")
	}
	if message := c.choice(optionFormat, format); message != "" {
		return c.usage(message)
	}
	manifest, status, ok := c.target(ctx, manifestPath)
	if !ok {
		return status
	}
	space, err := c.files(name)
	if err != nil {
		return unexpected(ctx, path, err)
	}
	defer space.close()
	report, err := processing.Plan(ctx, processing.PlanRequest{Files: space.files, Root: space.name, Cache: c.host.Cache, Manifest: manifest})
	switch {
	case err != nil && compileRefusal(err):
		c.errorf("error: could not compile %s: %s", name, compileDetail(err))
		return 1
	case err != nil:
		return unexpected(ctx, path, err)
	}
	return c.writeReport(ctx, report, path)
}

func reconcileSpec() spec {
	return spec{path: []string{groupProcessor, "reconcile"}, summary: "Show how the planner reconciles one scenario version against another.", operands: []string{"BASELINE", "CANDIDATE"},
		define: func(flags *pflag.FlagSet) func(context.Context, call) int {
			manifest := flags.String("manifest", "", "Backend-manifest-v2 JSON to plan both versions against (defaults to the reference dry-run manifest).")
			pathOption(flags, "manifest", true)
			annotate(flags, "manifest", "name", "manifest_path")
			format := flags.String("format", "", "Output format for the reconciliation report.")
			annotate(flags, "format", "name", "output_format")
			choiceOption(flags, "format", true, formatJSON)
			return func(ctx context.Context, c call) int {
				return c.reconcile(ctx, *manifest, *format, flags.Changed("format"))
			}
		}}
}

func (c call) reconcile(ctx context.Context, manifestPath, format string, formatGiven bool) int {
	path := []string{groupProcessor, "reconcile"}
	baseline, candidate := c.operands[0], c.operands[1]
	for i, label := range []string{"BASELINE", "CANDIDATE"} {
		if message := c.existing(label, c.operands[i]); message != "" {
			return c.usage(message)
		}
	}
	if !formatGiven {
		return c.usage("Missing option '--format'.")
	}
	if message := c.choice(optionFormat, format); message != "" {
		return c.usage(message)
	}
	manifest, status, ok := c.target(ctx, manifestPath)
	if !ok {
		return status
	}
	first, err := c.files(baseline)
	if err != nil {
		return unexpected(ctx, path, err)
	}
	defer first.close()
	second, err := c.files(candidate)
	if err != nil {
		return unexpected(ctx, path, err)
	}
	defer second.close()
	report, err := processing.Reconcile(ctx, processing.ReconcileRequest{
		Baseline: processing.Source{Files: first.files, Root: first.name}, Candidate: processing.Source{Files: second.files, Root: second.name},
		Cache: c.host.Cache, Manifest: manifest,
	})
	var refusal *processing.RefusalError
	switch {
	case errors.As(err, &refusal) && compileRefusal(refusal.Err):
		version := baseline
		if refusal.Version == processing.Candidate {
			version = candidate
		}
		c.errorf("error: could not compile %s: %s", version, compileDetail(refusal.Err))
		return 1
	case err != nil && compileRefusal(err):
		c.errorf("error: could not reconcile %s with %s: %s", baseline, candidate, compileDetail(err))
		return 1
	case err != nil:
		return unexpected(ctx, path, err)
	}
	return c.writeReport(ctx, report, path)
}

func satisfiabilitySpec() spec {
	return spec{path: []string{groupProcessor, "satisfiability"}, summary: "Emit replayable whole-scenario satisfiability evidence as JSON.", operands: []string{operandSDL},
		define: func(flags *pflag.FlagSet) func(context.Context, call) int {
			profile := flags.String("profile", "raes-finite-domain-satisfiability-v1", "Closed governed satisfiability-analysis profile.")
			return func(ctx context.Context, c call) int { return c.analyze(ctx, processing.Satisfiability, *profile) }
		}}
}

func exploitPathSpec() spec {
	return spec{path: []string{groupProcessor, "exploit-path"}, summary: "Emit replayable typed exploit-path analysis evidence as JSON.", operands: []string{"INPUT_JSON"},
		define: func(flags *pflag.FlagSet) func(context.Context, call) int {
			profile := flags.String("profile", "raes-exploit-path-analysis-v1", "Closed governed exploit-path analysis profile.")
			return func(ctx context.Context, c call) int { return c.analyze(ctx, processing.ExploitPath, *profile) }
		}}
}

// analyze runs one analysis. Status 0 is a completed analysis, 2 a typed
// unsupported result and 1 a refused input or an operational failure.
func (c call) analyze(ctx context.Context, kind, profile string) int {
	path := []string{groupProcessor, kind}
	name := c.operands[0]
	label := operandSDL
	if kind == processing.ExploitPath {
		label = "INPUT_JSON"
	}
	if message := c.existing(label, name); message != "" {
		return c.usage(message)
	}
	request := processing.AnalysisRequest{Kind: kind, Profile: profile, Cache: c.host.Cache}
	if kind == processing.Satisfiability {
		solver := c.host.Solver
		if solver == nil {
			solver = FindSolver
		}
		var err error
		if request.SolverPath, err = solver(); err != nil {
			c.errorf("error: the Z3 4.16.0 solver was not found; set %s or put z3 on PATH", solverVariable)
			return 1
		}
	}
	space, err := c.files(name)
	if err != nil {
		return unexpected(ctx, path, err)
	}
	defer space.close()
	request.Files, request.Name = space.files, space.name
	evidence, err := processing.Analyze(ctx, request)
	switch {
	case err != nil && classified(err, fault.InvalidInput, fault.EvidenceIntegrity):
		c.errorf("error: %s input was rejected (%s)", kind, failureName(err))
		return 1
	case err != nil && classified(err, fault.Operational, fault.NotFound):
		c.errorf("error: %s analysis could not run (%s)", kind, failureName(err))
		return 1
	case err != nil:
		return unexpected(ctx, path, err)
	}
	if err = c.writeJSON(evidence.Document); err != nil {
		return unexpected(ctx, path, err)
	}
	if evidence.Unsupported {
		return 2
	}
	return 0
}

func conformanceSpec() spec {
	return spec{path: []string{groupConformance, "processor"}, summary: "Check the reference processor with finite positive and negative SDL inputs.",
		define: func(flags *pflag.FlagSet) func(context.Context, call) int {
			features := flags.StringArray("feature", nil, "Requested processor feature; repeat to select more. Defaults to compilation and planning.")
			annotate(flags, "feature", "name", "features")
			manifest := flags.String("manifest", "", "Local backend-manifest-v2 for planning; defaults to the reference dry-run manifest.")
			pathOption(flags, "manifest", true)
			annotate(flags, "manifest", "name", "manifest_path")
			format := flags.String("format", formatJSON, "Report format: json or text.")
			annotate(flags, "format", "name", "output_format")
			choiceOption(flags, "format", false, formatJSON, "text")
			return func(ctx context.Context, c call) int {
				var selected []string
				if flags.Changed("feature") {
					selected = *features
				}
				return c.conformance(ctx, selected, *manifest, *format)
			}
		}}
}

func (c call) conformance(ctx context.Context, features []string, manifestPath, format string) int {
	path := []string{groupConformance, "processor"}
	if message := c.choice(optionFormat, format); message != "" {
		return c.usage(message)
	}
	request := processing.ConformanceRequest{Release: c.host.Release, Features: features}
	if manifestPath != "" {
		manifest, status, ok := c.target(ctx, manifestPath)
		if !ok {
			return status
		}
		request.Manifest = &manifest
	}
	report, err := processing.CheckConformance(ctx, request)
	if err != nil {
		return unexpected(ctx, path, err)
	}
	if format == formatJSON {
		err = c.writeJSONBytes(report.JSON)
	} else {
		_, err = io.WriteString(c.streams.Out, report.Text+"\n")
	}
	if err != nil {
		return unexpected(ctx, path, err)
	}
	if !report.Passed {
		return 1
	}
	return 0
}
