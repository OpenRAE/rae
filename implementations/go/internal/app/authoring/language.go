package authoring

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/language"
)

// Completions returns completion candidates for a location.
func (s *Service) Completions(ctx context.Context, content, cursor, prefix string) (string, error) {
	completion, err := s.language.Completions(ctx, language.Request{Source: []byte(content)}, cursor, prefix)
	if err != nil {
		return refusalText(err)
	}
	return jsonText(map[string]any{termStatus: "ok", "context": completion.Context, "items": completion.Items})
}

// References returns the definitions and occurrences of a symbol.
func (s *Service) References(ctx context.Context, content, symbol string) (string, error) {
	found, err := s.language.References(ctx, language.Request{Source: []byte(content)}, symbol)
	if err != nil {
		return refusalText(err)
	}
	return jsonText(map[string]any{termStatus: "ok", "symbol": found.Symbol, "definitions": found.Definitions, "occurrences": found.Occurrences})
}

// Format migrates and formats source.
func (s *Service) Format(ctx context.Context, content string) (string, error) {
	formatted, err := s.language.Format(ctx, language.Request{Source: []byte(content)})
	if err != nil {
		return refusalText(err)
	}
	return rewriteText(formatted, "formatted")
}

// Diagnostics returns structured findings.
func (s *Service) Diagnostics(ctx context.Context, content string, semantic bool) (string, error) {
	report, err := s.language.Diagnostics(ctx, language.Request{Source: []byte(content)}, semantic)
	if err != nil {
		return refusalText(err)
	}
	return jsonText(map[string]any{termStatus: "valid", termStage: report.Stage, termDiagnostics: []any{}})
}

// ApplyEdit applies one structured edit and validates the result. The value
// is decoded before the source limit is checked, as in the reference.
func (s *Service) ApplyEdit(ctx context.Context, content, operation, pointer, valueJSON string) (string, error) {
	_, err := editValue(valueJSON)
	if err != nil {
		if _, ok := errors.AsType[*ingress.Error](err); !ok {
			return "", err
		}
		return jsonText(invalidStage("edit", []any{map[string]string{termStage: "edit", termSeverity: termError, termCode: "sdl.edit", termMessage: "Invalid JSON in value_json: the value could not be decoded."}}))
	}
	edited, err := s.language.ApplyEdit(ctx, language.Request{Source: []byte(content)}, language.Edit{Operation: operation, Pointer: pointer, Value: json.RawMessage(valueJSON)})
	if err != nil {
		return refusalText(err)
	}
	return rewriteText(edited, "edited")
}

// editValue decodes one JSON value of any type through the strict ingress
// owner, which accepts only an object or array root.
func editValue(text string) (any, error) {
	wrapped := append(append([]byte("["), text...), ']')
	value, err := ingress.Parse(wrapped, ingress.Limits{MaxBytes: maxInputBytes*4 + 2, MaxDepth: parameterDepth + 1}, ingress.Array)
	if err != nil {
		return nil, err
	}
	items, _ := value.([]any)
	if len(items) != 1 {
		return nil, &ingress.Error{Code: ingress.Invalid}
	}
	return items[0], nil
}

func rewriteText(rewrite language.Rewrite, status string) (string, error) {
	if len(rewrite.Findings) > 0 {
		status += "_with_diagnostics"
	}
	findings := rewrite.Findings
	if findings == nil {
		findings = []language.Finding{}
	}
	return jsonText(map[string]any{termStatus: status, termContent: string(rewrite.Content), termDiagnostics: findings})
}

// refusalText renders an invalid editor request; other failures are errors.
func refusalText(err error) (string, error) {
	var refusal *language.RefusalError
	if !errors.As(err, &refusal) {
		return "", err
	}
	findings := refusal.Findings
	if findings == nil {
		findings = []language.Finding{}
	}
	return jsonText(map[string]any{termStatus: termInvalid, termStage: refusal.Stage, termDiagnostics: findings})
}
