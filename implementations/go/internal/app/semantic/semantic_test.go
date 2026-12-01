package semantic

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func newService(t *testing.T) *Service {
	t.Helper()
	s, err := New()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return s
}

// failingReader fails the test if the service reads it.
type failingReader struct{ t *testing.T }

func (r failingReader) Read([]byte) (int, error) {
	r.t.Error("the service read the input of an unknown selector")
	return 0, io.EOF
}

func TestUnknownSelectorFailsBeforeReading(t *testing.T) {
	got := newService(t).Run(t.Context(), Command{Operation: "validate", Contract: "unknown-contract", Input: failingReader{t}})
	if got.Status != Usage || got.Status.ExitCode() != 2 || len(got.Diagnostics) != 1 || got.Diagnostics[0].Code != "cli.selector" {
		t.Errorf("Run(unknown selector) = %+v, want one cli.selector usage failure", got)
	}
}

func TestInputLimit(t *testing.T) {
	s := newService(t)
	header := []byte("name: limit\n#")
	atLimit := append(bytes.Clone(header), bytes.Repeat([]byte("x"), MaxInputBytes-len(header))...)
	got := s.Run(t.Context(), Command{Operation: "parse", Contract: sdl.SourceFormat, MigrationPolicy: "reject", Input: bytes.NewReader(atLimit)})
	if got.Status == Operational {
		t.Errorf("Run(input at the limit) = %+v, want no input failure", got.Diagnostics)
	}
	got = s.Run(t.Context(), Command{Operation: "parse", Contract: sdl.SourceFormat, MigrationPolicy: "reject", Input: bytes.NewReader(append(atLimit, 'x'))})
	if got.Status != Operational || got.Diagnostics[0].Code != "cli.input" {
		t.Errorf("Run(input above the limit) = %+v, want a cli.input operational failure", got)
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("private read failure") }

func TestUnreadableInputIsOperational(t *testing.T) {
	for _, input := range []io.Reader{nil, errorReader{}} {
		got := newService(t).Run(t.Context(), Command{Operation: "parse", Contract: sdl.SourceFormat, MigrationPolicy: "reject", Input: input})
		if got.Status != Operational || got.Status.ExitCode() != 4 {
			t.Errorf("Run(unreadable input) status = %v, want operational", got.Status)
		}
		if strings.Contains(got.Diagnostics[0].Message, "private") {
			t.Errorf("Run(unreadable input) echoed the read error: %q", got.Diagnostics[0].Message)
		}
	}
}

func TestExitCodes(t *testing.T) {
	want := map[Status]int{Success: 0, Invalid: 1, Usage: 2, Unsupported: 3, Operational: 4, Internal: 70, Status("other"): 70}
	for status, code := range want {
		if got := status.ExitCode(); got != code {
			t.Errorf("%q.ExitCode() = %d, want %d", status, got, code)
		}
	}
}

func TestSDLConformanceIsUnsupported(t *testing.T) {
	got := newService(t).Run(t.Context(), Command{Operation: "conformance", Contract: sdl.SourceFormat, MigrationPolicy: "reject", Input: strings.NewReader("name: x\n")})
	if got.Status != Unsupported {
		t.Errorf("Run(SDL conformance) status = %v, want unsupported", got.Status)
	}
}

func TestSDLInputRefusals(t *testing.T) {
	s := newService(t)
	got := s.Run(t.Context(), Command{Operation: "parse", Contract: sdl.SourceFormat, MigrationPolicy: "reject", Input: bytes.NewReader([]byte("name: \xff\n"))})
	if got.Status != Invalid || len(got.Diagnostics) != 1 || got.Diagnostics[0].Code != "sdl.parse" {
		t.Errorf("Run(invalid UTF-8) = %+v, want one sdl.parse refusal", got)
	}
	// The selector check admits only known operations; the dispatcher still refuses an unknown one.
	direct, err := s.runSDL(t.Context(), Command{Operation: "unknown", Contract: sdl.SourceFormat, MigrationPolicy: "reject"}, []byte("name: x\n"))
	if err != nil || direct.Status != Internal || len(direct.Diagnostics) != 1 || direct.Diagnostics[0].Code != "cli.internal" {
		t.Errorf("runSDL(unknown operation) = %+v, %v; want one cli.internal failure", direct, err)
	}
}
