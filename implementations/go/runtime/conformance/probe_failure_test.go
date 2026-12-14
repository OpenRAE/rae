package conformance

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
)

func TestForeignCallbackFailureIsLoggedOnceWithoutValues(t *testing.T) {
	for _, panics := range []bool{false, true} {
		t.Run(map[bool]string{false: "error", true: "panic"}[panics], func(t *testing.T) {
			var output bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			_, err := isolated(t.Context(), func() (int, error) {
				if panics {
					panic("PRIVATE-SENTINEL")
				}
				return 0, errors.New("PRIVATE-SENTINEL")
			})
			if err == nil || strings.Contains(err.Error(), "PRIVATE-SENTINEL") {
				t.Fatal("foreign callback value escaped the boundary")
			}
			if text := output.String(); strings.Contains(text, "PRIVATE-SENTINEL") || strings.Count(text, "level=ERROR") != 1 {
				t.Fatalf("unexpected failure record: %q", text)
			}
		})
	}
}
func TestExpectedRefusalProducesNoForeignFailureRecord(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	_, err := isolated(t.Context(), func() (int, error) { return 0, fault.New(fault.Authorization, "refused", nil) })
	if !refusal(err) || output.Len() != 0 {
		t.Fatal("a typed refusal became a foreign failure")
	}
}
func TestMixedInstrumentationRequiresAnAdmittedInstallation(t *testing.T) {
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.instrumentMixed(MixedConfiguration{}, newCounts(), newCounts(), nil); err == nil {
		t.Fatal("an invalid original installation was instrumented before admission")
	}
}

func TestProbeCancellationCannotReturnAPassingLastCase(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cases, err := runOrdered(ctx, []caseTask{{name: "last", contract: "backend-manifest-v2", run: func(context.Context) (portable.Case, error) {
		cancel()
		return portable.Case{Name: "last", Passed: true}, nil
	}}})
	if err == nil || len(cases) != 0 {
		t.Fatal("a canceled final probe produced a passing result")
	}
	calls := 0
	_, err = isolated(ctx, func() (bool, error) { calls++; return true, nil })
	if err == nil || calls != 0 {
		t.Fatal("a canceled probe entered another callback")
	}
}
