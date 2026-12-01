// Package pipeline owns the one parse-to-plan flow that the authoring surfaces
// share, and its one failure classification.
package pipeline

import (
	"context"
	"errors"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// Phase names one stage of the flow, in order.
type Phase int

// The phases run in this order.
const (
	Parse Phase = iota + 1
	SemanticValidation
	Instantiation
	Compilation
	Planning
)

// String returns the stage name that the surfaces report.
func (p Phase) String() string {
	names := [...]string{"", "parse", "semantic_validation", "instantiation", "compilation", "planning"}
	if p < Parse || p > Planning {
		return "unknown"
	}
	return names[p]
}

// Class is the one classification of a failed phase.
type Class int

// The failure classes.
const (
	Invalid Class = iota + 1
	Operational
	Internal
)

// Request selects the source, its policy, the terminal phase and the target.
type Request struct {
	Source          []byte
	MigrationPolicy sdl.MigrationPolicy
	Through         Phase
	// Parameters are the explicit instantiation inputs. Authored selects the
	// authored compilation entry point, which instantiates without parameters.
	Parameters map[string]any
	Authored   bool
	Manifest   binding.BackendManifestV2
}

// Error reports the phase that refused the request and its class.
// Source holds structured parse findings; Diagnostics holds the owner's
// semantic or instantiation findings. Neither carries authored values.
type Error struct {
	Phase       Phase
	Class       Class
	Source      []source.Diagnostic
	Diagnostics []diagnostic.Diagnostic
	cause       error
}

// Error returns a value-free description.
func (f *Error) Error() string { return "authoring " + f.Phase.String() + " refused the request" }

// Unwrap returns the classified cause.
func (f *Error) Unwrap() error { return f.cause }

// Result holds the products of the completed phases.
type Result struct {
	// Document is the native document of a request that stops at Parse or
	// SemanticValidation. It is semantically admitted after SemanticValidation.
	Document   *authoring.Document
	Advisories []diagnostic.Diagnostic
	// Scenario is the admitted handle of a request that continues to compilation.
	Scenario          sdl.Scenario
	SourceDiagnostics []source.Diagnostic
	Instance          sdl.InstantiatedScenario
	Compilation       processor.Compilation
	Plan              planning.Result
	Completed         []Phase
}

// Run executes the phases through the requested phase. A refusal is a *Error.
func Run(ctx context.Context, request Request) (Result, error) {
	if ctx == nil || request.Through < Parse || request.Through > Planning || request.MigrationPolicy != sdl.RejectMigration && request.MigrationPolicy != sdl.AcceptMigration {
		return Result{}, &Error{Phase: Parse, Class: Internal, cause: errors.New("invalid pipeline request")}
	}
	var result Result
	if err := admit(ctx, request, &result); err != nil {
		return result, err
	}
	if request.Through <= SemanticValidation {
		return result, nil
	}
	if err := compile(request, &result); err != nil {
		return result, err
	}
	if request.Through < Planning {
		return result, nil
	}
	plan, err := planning.PlanWithManifest(result.Compilation, request.Manifest, planning.Options{})
	if err != nil {
		return result, Classify(Planning, err)
	}
	result.Plan = plan
	result.Completed = append(result.Completed, Planning)
	return result, nil
}

func admit(ctx context.Context, request Request, result *Result) error {
	if request.Through > SemanticValidation {
		return admitHandle(ctx, request, result)
	}
	parser, err := defaultParser()
	if err != nil {
		return Classify(Parse, err)
	}
	document, err := parser.DecodeWithPolicyContext(ctx, authoring.Request{Source: request.Source}, string(request.MigrationPolicy))
	if err != nil {
		return Classify(Parse, err)
	}
	result.Document, result.SourceDiagnostics = document, document.SourceDiagnostics()
	result.Completed = append(result.Completed, Parse)
	if request.Through == Parse && !document.Materialized() {
		return nil
	}
	admitted, advisories, err := parser.Validate(document)
	result.Advisories = advisories
	if err != nil {
		return Classify(SemanticValidation, err)
	}
	result.Document = admitted
	result.Completed = append(result.Completed, SemanticValidation)
	return nil
}

// admitHandle parses and validates together, because compilation needs an
// admitted handle from the public SDL owner.
func admitHandle(ctx context.Context, request Request, result *Result) error {
	warnings, err := sourceWarnings(ctx, request)
	if err != nil {
		return Classify(Parse, err)
	}
	result.SourceDiagnostics = warnings
	options := sdl.DefaultParseOptions()
	options.MigrationPolicy = request.MigrationPolicy
	result.Scenario, err = sdl.ParseWithContext(ctx, request.Source, options)
	if err != nil {
		return Classify(Parse, err)
	}
	result.Completed = append(result.Completed, Parse, SemanticValidation)
	return nil
}

// sourceWarnings returns the migration advisories of an accepted migration.
// Strict sources have none; a strict refusal comes from the parse phase.
func sourceWarnings(ctx context.Context, request Request) ([]source.Diagnostic, error) {
	if request.MigrationPolicy != sdl.AcceptMigration {
		return nil, nil
	}
	parser, err := defaultParser()
	if err != nil {
		return nil, err
	}
	document, err := parser.DecodeWithPolicyContext(ctx, authoring.Request{Source: request.Source}, string(request.MigrationPolicy))
	if err != nil {
		return nil, err
	}
	return document.SourceDiagnostics(), nil
}

func compile(request Request, result *Result) error {
	if request.Authored {
		compiled, err := processor.Compile(result.Scenario, nil)
		if err != nil {
			return Classify(Compilation, err)
		}
		result.Compilation = compiled
		result.Completed = append(result.Completed, Compilation)
		return nil
	}
	instance, err := sdl.Instantiate(result.Scenario, request.Parameters)
	if err != nil {
		return Classify(Instantiation, err)
	}
	result.Instance = instance
	result.Completed = append(result.Completed, Instantiation)
	if request.Through == Instantiation {
		return nil
	}
	compiled, err := processor.CompileInstantiated(instance)
	if err != nil {
		return Classify(Compilation, err)
	}
	result.Compilation = compiled
	result.Completed = append(result.Completed, Compilation)
	return nil
}

// Classify maps an owner error at one phase to its failure. Semantic and
// instantiation refusals keep their own phase wherever the owner reports them.
func Classify(phase Phase, err error) *Error {
	if failure, ok := errors.AsType[*Error](err); ok {
		return failure
	}
	failure := &Error{Phase: phase, Class: Internal, cause: err}
	if carrier, ok := errors.AsType[diagnostic.Error](err); ok {
		switch carrier.Code() {
		case "sdl-semantic-invalid":
			failure.Phase = SemanticValidation
			failure.Diagnostics = carrier.Diagnostics()
		case "sdl-instantiation-invalid":
			failure.Phase = Instantiation
			failure.Diagnostics = carrier.Diagnostics()
		}
	}
	if failure.Phase == Parse {
		failure.Source = source.Diagnostics(err)
	}
	category, known := fault.CategoryOf(err)
	switch {
	case known && category == fault.InvalidInput:
		failure.Class = Invalid
	case known && category == fault.Operational:
		failure.Class = Operational
	}
	return failure
}
