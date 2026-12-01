package pipeline

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const validScenario = "name: flow\nnodes:\n  sw:\n    type: switch\n"

func TestRunStopsAtTheRequestedPhase(t *testing.T) {
	manifest, err := stub.ManifestWithVersion(stub.DefaultOptions(), "12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, through := range []Phase{Parse, SemanticValidation, Instantiation, Compilation, Planning} {
		t.Run(through.String(), func(t *testing.T) {
			result, err := Run(t.Context(), Request{Source: []byte(validScenario), MigrationPolicy: sdl.RejectMigration, Through: through, Manifest: manifest})
			if err != nil {
				t.Fatalf("Run(%v) error = %v", through, err)
			}
			if got := result.Completed[len(result.Completed)-1]; got != through {
				t.Errorf("Run(%v) last completed phase = %v, want %v", through, got, through)
			}
			if slices.ContainsFunc(result.Completed, func(p Phase) bool { return p > through }) {
				t.Errorf("Run(%v) completed %v, want no phase after %v", through, result.Completed, through)
			}
		})
	}
}

func TestRunRefusesAnInvalidRequest(t *testing.T) {
	for _, request := range []Request{
		{Source: []byte(validScenario), MigrationPolicy: sdl.RejectMigration},
		{Source: []byte(validScenario), MigrationPolicy: sdl.RejectMigration, Through: Planning + 1},
		{Source: []byte(validScenario), Through: Parse},
	} {
		_, err := Run(t.Context(), request)
		var failure *Error
		if !errors.As(err, &failure) || failure.Class != Internal {
			t.Errorf("Run(%+v) error = %v, want an internal failure", request, err)
		}
	}
}

func TestRunClassifiesInvalidSourceAtParse(t *testing.T) {
	_, err := Run(t.Context(), Request{Source: []byte("name: [unclosed\n"), MigrationPolicy: sdl.RejectMigration, Through: SemanticValidation})
	var failure *Error
	if !errors.As(err, &failure) || failure.Phase != Parse || failure.Class != Invalid || len(failure.Source) == 0 {
		t.Fatalf("Run() error = %#v, want an invalid parse failure with source findings", err)
	}
}

func TestRunHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := Run(ctx, Request{Source: []byte(validScenario), MigrationPolicy: sdl.RejectMigration, Through: Parse})
	var failure *Error
	if !errors.As(err, &failure) || failure.Class != Operational {
		t.Fatalf("Run(canceled) error = %v, want an operational failure", err)
	}
}

func TestClassifyKeepsUnexpectedErrorsInternal(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want Class
	}{
		{"foreign", errors.New("unexpected"), Internal},
		{"invalid input", fault.New(fault.InvalidInput, "sdl-model-invalid", nil), Invalid},
		{"operational", fault.New(fault.Operational, "sdl-source-read", nil), Operational},
	}
	for _, tt := range tests {
		if got := Classify(Compilation, tt.err); got.Class != tt.want || got.Phase != Compilation {
			t.Errorf("Classify(%s) = %v at %v, want %v at compilation", tt.name, got.Class, got.Phase, tt.want)
		}
	}
	first := Classify(Planning, errors.New("x"))
	if again := Classify(Parse, first); again != first {
		t.Errorf("Classify(*Error) = %p, want the same failure %p", again, first)
	}
}

func TestPhaseNames(t *testing.T) {
	want := map[Phase]string{0: "unknown", Parse: "parse", SemanticValidation: "semantic_validation", Instantiation: "instantiation", Compilation: "compilation", Planning: "planning", Planning + 1: "unknown"}
	for phase, name := range want {
		if got := phase.String(); got != name {
			t.Errorf("Phase(%d).String() = %q, want %q", phase, got, name)
		}
	}
}
