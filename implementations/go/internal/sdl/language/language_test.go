package language

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

var testService = sync.OnceValues(func() (*Service, error) { //nolint:gochecknoglobals // One immutable service for the package tests.
	parser, err := authoring.New(source.DefaultLimits())
	if err != nil {
		return nil, err
	}
	return New(parser)
})

func newService(t *testing.T) *Service {
	t.Helper()
	s, err := testService()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return s
}

const scenario = "name: edit\nnodes:\n  sw:\n    type: switch\n"

func refusalReasons(t *testing.T, err error) string {
	t.Helper()
	var refusal *RefusalError
	if !errors.As(err, &refusal) {
		t.Fatalf("error = %v, want a *RefusalError", err)
	}
	raw, marshalErr := json.Marshal(refusal.Findings)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	return string(raw)
}

func TestEditRefusalsDoNotEchoInput(t *testing.T) {
	const sentinel = "SENTINEL-7f3a"
	s := newService(t)
	for _, edit := range []Edit{
		{Operation: "set", Pointer: "nodes/" + sentinel, Value: "x"},
		{Operation: sentinel, Pointer: "/nodes/sw/description", Value: "x"},
		{Operation: "set", Pointer: "/nodes/sw/" + sentinel + "/0x", Value: json.RawMessage(`{"` + sentinel)},
		{Operation: "delete", Pointer: "/nodes/" + sentinel},
	} {
		_, err := s.ApplyEdit(t.Context(), Request{Source: []byte(scenario)}, edit)
		if err == nil {
			t.Fatalf("ApplyEdit(%+v) error = nil, want a refusal", edit)
		}
		if reasons := refusalReasons(t, err); strings.Contains(reasons, sentinel) {
			t.Errorf("ApplyEdit(%+v) refusal echoes the input: %s", edit, reasons)
		}
	}
}

func TestEditPointerRoot(t *testing.T) {
	for _, pointer := range []string{"", "/"} {
		tokens, err := editorPointer(pointer)
		if err != nil || tokens != nil {
			t.Errorf("editorPointer(%q) = %v, %v; want the root", pointer, tokens, err)
		}
	}
	if _, err := editorPointer("nodes"); err == nil {
		t.Error(`editorPointer("nodes") error = nil, want a refusal`)
	}
}

func TestEditRefusesNonCanonicalListPositions(t *testing.T) {
	source := []byte("name: edit\nnodes:\n  sw:\n    type: switch\n    services: [{port: 80, name: web}]\n")
	for _, pointer := range []string{"/nodes/sw/services/01/port", "/nodes/sw/services/+0/port", "/nodes/sw/services/1/port"} {
		if _, err := newService(t).ApplyEdit(t.Context(), Request{Source: source}, Edit{Operation: "set", Pointer: pointer, Value: 81}); err == nil {
			t.Errorf("ApplyEdit(set %s) error = nil, want a refusal", pointer)
		}
	}
	got, err := newService(t).ApplyEdit(t.Context(), Request{Source: source}, Edit{Operation: "set", Pointer: "/nodes/sw/services/0/port", Value: 81})
	if err != nil || !strings.Contains(string(got.Content), "port: 81") {
		t.Errorf("ApplyEdit(set canonical index) = %q, %v; want port 81", got.Content, err)
	}
}

func TestEditChangesOnlyTheTarget(t *testing.T) {
	source := []byte("name: edit\nnodes:\n  sw:\n    type: switch\n    services: [{port: 22, name: ssh}]\n")
	got, err := newService(t).ApplyEdit(t.Context(), Request{Source: source}, Edit{Operation: "append", Pointer: "/nodes/sw/services", Value: json.RawMessage(`{"name": "web", "port": 80}`)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got.Content), "name: web") || !strings.Contains(string(got.Content), "name: ssh") || !strings.Contains(string(got.Content), "type: switch") {
		t.Errorf("ApplyEdit(append) content = %q", got.Content)
	}
}

func TestSizeLimit(t *testing.T) {
	oversized := []byte(scenario + "#" + strings.Repeat("x", MaxInputBytes))
	if _, err := newService(t).Format(t.Context(), Request{Source: oversized}); err == nil {
		t.Error("Format(oversized) error = nil, want a refusal")
	}
}

func TestInvalidUTF8CountsAsReplacementCharacters(t *testing.T) {
	// Each invalid byte counts as the three bytes of U+FFFD, as in the reference.
	fits := bytes.Repeat([]byte{0xff}, MaxInputBytes/3)
	if err := sizeRefusal(fits); err != nil {
		t.Errorf("sizeRefusal(%d invalid bytes) = %v, want nil", len(fits), err)
	}
	over := bytes.Repeat([]byte{0xff}, MaxInputBytes/3+1)
	err := sizeRefusal(over)
	if err == nil || err.Error() != "sdl editor request refused at the input stage" {
		t.Errorf("sizeRefusal(%d invalid bytes) = %v, want an input refusal", len(over), err)
	}
}

func TestServiceRequiresAnOwner(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Error("New(nil) error = nil, want an error")
	}
}

func TestCursorAndParseOnlyChecks(t *testing.T) {
	s := newService(t)
	request := Request{Source: []byte(scenario)}
	relative, err := s.Completions(t.Context(), request, "nodes", "")
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.Completions(t.Context(), request, "", "")
	if err != nil || relative.Context != root.Context {
		t.Errorf("Completions(cursor without a slash) context = %q, %v; want the root context %q", relative.Context, err, root.Context)
	}
	report, err := s.Diagnostics(t.Context(), request, false)
	if err != nil || report.Stage != termParse {
		t.Errorf("Diagnostics(parse only) = %+v, %v; want the parse stage", report, err)
	}
}

func TestFindingWritesItsSource(t *testing.T) {
	location := source.Range{}
	raw, err := json.Marshal(Finding{Stage: termParse, Severity: termError, Code: "sdl.parse", Path: "/name", Range: &location, Source: "module.yaml"})
	if err != nil || !strings.Contains(string(raw), `"source":"module.yaml"`) {
		t.Errorf("Finding JSON = %s, %v; want the source member", raw, err)
	}
}

// TestApplyEditRefusesAnEmptyDocumentFirst keeps the parse refusal of an empty
// document before the checks of the operation and the pointer.
func TestApplyEditRefusesAnEmptyDocumentFirst(t *testing.T) {
	for _, edit := range []Edit{{Operation: "set", Pointer: "/name", Value: "x"}, {Operation: "replace", Pointer: "name"}} {
		_, err := newService(t).ApplyEdit(t.Context(), Request{Source: []byte(" \n")}, edit)
		var refusal *RefusalError
		if !errors.As(err, &refusal) || refusal.Stage != termParse || len(refusal.Findings) != 1 || refusal.Findings[0].Code != "sdl.parse" {
			t.Errorf("ApplyEdit(%+v) error = %v, want a parse refusal", edit, err)
		}
	}
}
