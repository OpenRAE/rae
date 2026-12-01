// Package language is the public SDL language facade. Each operation reads
// only the root source and the import authority of its source context: the
// supplied bytes or filesystem, the lock and the trust policy.
//
// A refused source is a result with diagnostics, not an error. An error
// reports an invalid context or options, or an operational failure.
package language

import (
	"context"
	"errors"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/language"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// Edit is one structured edit addressed by an editor pointer. Operation is
// set, delete or append. Value is a JSON value; a json.RawMessage keeps its
// member order.
type Edit struct {
	Operation, Pointer string
	Value              any
}

// EditResult holds the status, content and findings of an edit or format.
// Status is edited, formatted, the same status with "_with_diagnostics", or
// invalid when the request was refused.
type EditResult struct {
	Status      string
	Content     []byte
	Diagnostics []diagnostic.Diagnostic
}

// ApplyEdit applies one edit to the root source and checks the result. The
// edit never changes an imported source.
func ApplyEdit(source sdl.SourceContext, options sdl.ParseOptions, edit Edit) (EditResult, error) {
	service, request, err := open(source, options)
	if err != nil {
		return EditResult{}, err
	}
	edited, err := service.ApplyEdit(context.Background(), request, language.Edit{Operation: edit.Operation, Pointer: edit.Pointer, Value: edit.Value})
	return rewrite(edited, "edited", err)
}

// Completions returns completion candidates for a cursor path, filtered by
// prefix. An invalid cursor path selects the root.
func Completions(source sdl.SourceContext, options sdl.ParseOptions, cursorPath, prefix string) (map[string]any, error) {
	service, request, err := open(source, options)
	if err != nil {
		return nil, err
	}
	completion, err := service.Completions(context.Background(), request, cursorPath, prefix)
	if refused, findings := refusal(err); refused {
		return map[string]any{"status": "invalid", "diagnostics": findings}, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"status": "ok", "context": completion.Context, "items": completion.Items}, nil
}

// Diagnostics returns the parse and semantic findings of the root source. A
// valid source has none.
func Diagnostics(source sdl.SourceContext, options sdl.ParseOptions) ([]diagnostic.Diagnostic, error) {
	service, request, err := open(source, options)
	if err != nil {
		return nil, err
	}
	_, err = service.Diagnostics(context.Background(), request, true)
	if refused, findings := refusal(err); refused {
		return findings, nil
	}
	if err != nil {
		return nil, err
	}
	return []diagnostic.Diagnostic{}, nil
}

// Format migrates recognized syntax and returns canonical source with the
// findings of the formatted source.
func Format(source sdl.SourceContext, options sdl.ParseOptions) (EditResult, error) {
	service, request, err := open(source, options)
	if err != nil {
		return EditResult{}, err
	}
	formatted, err := service.Format(context.Background(), request)
	return rewrite(formatted, "formatted", err)
}

// open validates the options and freezes the context authority. The options
// supply the limits; each editor operation keeps its reference migration
// policy, strict for checks and accepting for format.
func open(context sdl.SourceContext, options sdl.ParseOptions) (*language.Service, language.Request, error) {
	if err := options.Validate(); err != nil {
		return nil, language.Request{}, err
	}
	limits := source.Limits{
		MaxInputBytes: options.Limits.MaxInputBytes, MaxScalarBytes: options.Limits.MaxScalarBytes, MaxComposedBytes: options.Limits.MaxComposedBytes,
		MaxDepth: options.Limits.MaxDepth, MaxNodes: options.Limits.MaxNodes, MaxAliases: options.Limits.MaxAliases,
		MaxExpandedNodes: options.Limits.MaxExpandedNodes, MaxImports: options.Limits.MaxImports, MaxComposedNodes: options.Limits.MaxComposedNodes,
		MaxCompositionDepth: options.Limits.MaxCompositionDepth, MaxNamespaceDepth: options.Limits.MaxNamespaceDepth,
	}
	request, err := authoring.CaptureContext(authoring.SourceContext{
		Root: context.Root, RootBytes: context.RootBytes, FS: context.FS, Sources: context.Sources, Lock: context.Lock, Trust: context.Trust,
	}, limits)
	if err != nil {
		return nil, language.Request{}, err
	}
	parser, err := authoring.New(limits)
	if err != nil {
		return nil, language.Request{}, err
	}
	service, err := language.New(parser)
	return service, request, err
}

func rewrite(result language.Rewrite, status string, err error) (EditResult, error) {
	if refused, findings := refusal(err); refused {
		return EditResult{Status: "invalid", Diagnostics: findings}, nil
	}
	if err != nil {
		return EditResult{}, err
	}
	findings := converted(result.Findings)
	if len(findings) > 0 {
		status += "_with_diagnostics"
	}
	return EditResult{Status: status, Content: result.Content, Diagnostics: findings}, nil
}

// refusal returns the findings of a refused request.
func refusal(err error) (bool, []diagnostic.Diagnostic) {
	var refused *language.RefusalError
	if !errors.As(err, &refused) {
		return false, nil
	}
	return true, converted(refused.Findings)
}

func converted(findings []language.Finding) []diagnostic.Diagnostic {
	result := make([]diagnostic.Diagnostic, 0, len(findings))
	for _, finding := range findings {
		row := diagnostic.Diagnostic{Code: finding.Code, Severity: finding.Severity, Stage: finding.Stage, Source: finding.Source, Pointer: finding.Path, Message: finding.Message}
		if finding.Range != nil {
			row.Range = &diagnostic.Range{StartLine: finding.Range.Start.Line, StartColumn: finding.Range.Start.Column, EndLine: finding.Range.End.Line, EndColumn: finding.Range.End.Column}
		}
		result = append(result, row)
	}
	return result
}
