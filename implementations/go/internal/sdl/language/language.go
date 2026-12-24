// Package language provides editor operations over SDL source: completion,
// navigation, format, diagnostics and structured edit. Results are plain
// records that MCP, command and editor adapters render.
package language

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// MaxInputBytes bounds the source of each editor operation.
const MaxInputBytes = 64 << 10

// Request supplies the root source and its explicit composition authority.
// A content-only request composes nothing.
type Request = authoring.Request

// withSource returns the request for changed root source with the same authority.
func withSource(request Request, source []byte) Request {
	request.Source = source
	return request
}

// Finding is one structured editor diagnostic. Path and Range locate a
// source finding; Message carries fixed text only.
type Finding struct {
	Stage, Severity, Code, Message, Path, Source string
	Range, Related                               *source.Range
	AuthoredKeys                                 []string
}

// MarshalJSON writes the members that the finding carries.
func (f Finding) MarshalJSON() ([]byte, error) {
	record := map[string]any{"stage": f.Stage, "severity": f.Severity, "code": f.Code}
	if f.Message != "" {
		record["message"] = f.Message
	}
	if f.Range != nil {
		record["path"], record["range"] = f.Path, *f.Range
	}
	if f.Source != "" {
		record["source"] = f.Source
	}
	if f.AuthoredKeys != nil {
		record["authored_keys"] = f.AuthoredKeys
	}
	if f.Related != nil {
		related := map[string]any{"range": *f.Related}
		if len(f.AuthoredKeys) > 0 {
			related["message"] = "First authored key '" + f.AuthoredKeys[0] + "'."
		}
		record["related"] = []any{related}
	}
	return json.Marshal(record)
}

// RefusalError is an invalid editor request and its findings.
type RefusalError struct {
	Stage    string
	Findings []Finding
}

// Error returns a value-free description.
func (r *RefusalError) Error() string {
	return "sdl editor request refused at the " + r.Stage + " stage"
}

// Item is one completion candidate.
type Item struct {
	Label      string `json:"label"`
	Kind       string `json:"kind"`
	Detail     string `json:"detail"`
	InsertText string `json:"insert_text"`
}

// Completion holds the completion context and its candidates.
type Completion struct {
	Context string
	Items   []Item
}

// Report is a successful diagnostic check.
type Report struct{ Stage string }

// Edit is one structured edit addressed by an editor pointer.
type Edit struct {
	Operation, Pointer string
	Value              any
}

// Rewrite holds changed content and its findings.
type Rewrite struct {
	Content  []byte
	Findings []Finding
}

// Service holds the immutable SDL owner. It is safe for concurrent requests.
type Service struct{ parser *authoring.Parser }

// New returns a service over the native SDL owner.
func New(parser *authoring.Parser) (*Service, error) {
	if parser == nil {
		return nil, errors.New("language: a native SDL owner is required")
	}
	return &Service{parser: parser}, nil
}

// sizeRefusal refuses source above the editor limit. Invalid UTF-8 counts as
// its replacement characters, as in the reference.
func sizeRefusal(content []byte) error {
	size := 0
	for len(content) > 0 {
		r, width := utf8.DecodeRune(content)
		if r == utf8.RuneError && width == 1 {
			size += 3
		} else {
			size += width
		}
		content = content[width:]
	}
	if size <= MaxInputBytes {
		return nil
	}
	return &RefusalError{Stage: "input", Findings: []Finding{{Stage: "input", Severity: termError, Code: "sdl.input_too_large", Message: "INPUT TOO LARGE - limit is 65536 bytes."}}}
}

// parseRefusal keeps structured source findings of an invalid input. Other
// failures stay errors for the caller's boundary.
func parseRefusal(err error) error {
	if category, known := fault.CategoryOf(err); !known || category != fault.InvalidInput {
		return err
	}
	rows := source.Diagnostics(err)
	if len(rows) == 0 {
		return emptyRefusal()
	}
	return &RefusalError{Stage: termParse, Findings: sourceFindings(rows)}
}

// emptyRefusal is the parse refusal that has no source position.
func emptyRefusal() *RefusalError {
	return &RefusalError{Stage: termParse, Findings: []Finding{{Stage: termParse, Severity: termError, Code: "sdl.parse", Message: "SDL input was rejected at the parse stage."}}}
}

func sourceFindings(rows []source.Diagnostic) []Finding {
	findings := make([]Finding, 0, len(rows))
	for _, row := range rows {
		location := row.Range
		finding := Finding{Stage: termParse, Severity: row.Severity, Code: row.Code, Path: row.Pointer, Range: &location, Source: row.Source, AuthoredKeys: row.AuthoredKeys, Related: row.Related}
		findings = append(findings, finding)
	}
	return findings
}

// editorPointer splits an editor pointer. Empty text and "/" are the root.
func editorPointer(pointer string) ([]string, error) {
	if pointer == "" || pointer == "/" {
		return nil, nil
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, errEdit("pointer must be empty or start with '/'")
	}
	return jsonpointer.Tokens(pointer), nil
}

// Completions returns the candidates for a cursor path, filtered by prefix.
// An invalid cursor path selects the root.
func (s *Service) Completions(ctx context.Context, request Request, cursor, prefix string) (Completion, error) {
	if err := sizeRefusal(request.Source); err != nil {
		return Completion{}, err
	}
	editor, err := s.parser.Editor(ctx, request)
	if err != nil {
		return Completion{}, parseRefusal(err)
	}
	pointer, err := editorPointer(cursor)
	if err != nil {
		pointer = nil
	}
	context, candidates := editor.Complete(pointer)
	items := []Item{}
	for _, candidate := range candidates {
		if strings.HasPrefix(candidate.Label, prefix) {
			items = append(items, Item{Label: candidate.Label, Kind: candidate.Kind, Detail: candidate.Detail, InsertText: candidate.InsertText})
		}
	}
	return Completion{Context: context, Items: items}, nil
}

// Format migrates recognized syntax and checks the formatted source.
func (s *Service) Format(ctx context.Context, request Request) (Rewrite, error) {
	if err := sizeRefusal(request.Source); err != nil {
		return Rewrite{}, err
	}
	formatted, err := s.parser.FormatContext(ctx, request)
	if err != nil {
		return Rewrite{}, parseRefusal(err)
	}
	findings := sourceFindings(formatted.Diagnostics)
	checked, err := s.findings(ctx, withSource(request, formatted.Content), true)
	if err != nil {
		return Rewrite{}, err
	}
	return Rewrite{Content: formatted.Content, Findings: append(findings, checked...)}, nil
}

// Diagnostics checks source. A refusal is a *RefusalError.
func (s *Service) Diagnostics(ctx context.Context, request Request, semantic bool) (Report, error) {
	if err := sizeRefusal(request.Source); err != nil {
		return Report{}, err
	}
	document, err := s.parser.DecodeWithPolicyContext(ctx, request, "reject")
	if err != nil {
		return Report{}, parseRefusal(err)
	}
	if !semantic {
		return Report{Stage: termParse}, nil
	}
	if _, _, err = s.parser.Validate(document); err != nil {
		return Report{}, semanticRefusal(err)
	}
	return Report{Stage: termSemanticValidation}, nil
}

// findings returns the findings of a check as a list; a valid source has none.
func (s *Service) findings(ctx context.Context, request Request, semantic bool) ([]Finding, error) {
	_, err := s.Diagnostics(ctx, request, semantic)
	if refusal, ok := errors.AsType[*RefusalError](err); ok {
		return refusal.Findings, nil
	}
	return []Finding{}, err
}

// semanticRefusal keeps one finding for each semantic error. Other
// failures pass to the parse classification.
func semanticRefusal(err error) error {
	carrier, ok := errors.AsType[diagnostic.Error](err)
	if !ok || carrier.Code() != "sdl-semantic-invalid" {
		return parseRefusal(err)
	}
	findings := []Finding{}
	for _, finding := range carrier.Diagnostics() {
		findings = append(findings, Finding{Stage: termSemanticValidation, Severity: termError, Code: "sdl.semantic", Message: finding.Message})
	}
	return &RefusalError{Stage: termSemanticValidation, Findings: findings}
}

func errEdit(reason string) error {
	return &RefusalError{Stage: "edit", Findings: []Finding{{Stage: "edit", Severity: termError, Code: "sdl.edit", Message: reason}}}
}
