package conformance

import (
	"context"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/conformance/realization"
)

type countingRealization struct{ calls int }

func (h *countingRealization) Execute(context.Context, realization.Request) (realization.Evidence, error) {
	h.calls++
	return realization.Evidence{}, nil
}
func TestRealizationNonConstructiveEnvelopeNeverInvokesHarness(t *testing.T) {
	target, options := targetFixture(t, stub.DefaultOptions())
	harness := &countingRealization{}
	options.Realization = harness
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	run, err := r.realizationCases(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	if harness.calls != 0 || len(run.cases) != 1 || run.cases[0].Passed || run.cases[0].Outcome != portable.OutcomeUnsupported {
		t.Fatalf("nonconstructive envelope: %+v, calls %d", run, harness.calls)
	}
}
func TestRealizationSelectedEnvelopeMustMatchTarget(t *testing.T) {
	target, options := targetFixture(t, stub.DefaultOptions())
	envelope := *options.Envelope
	if err := envelope.Id.UnmarshalJSON([]byte(`"different-envelope"`)); err != nil {
		t.Fatal(err)
	}
	options.Envelope = &envelope
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	run, err := r.realizationCases(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.cases) != 1 || run.cases[0].Passed || run.cases[0].Name != "realization-envelope-binding" {
		t.Fatal(run)
	}
}
func TestRealizationNegativeRequiresNoInvocationAndNoMutation(t *testing.T) {
	request := realization.Request{ProbeKind: "negative", Negative: true}
	good := realization.Evidence{PortableBefore: "portable", PortableAfter: "portable", NativeBefore: "native", NativeAfter: "native", CleanupVerified: true}
	context := realizationContext{}
	if result := realizationMeasuredCase("negative", context, request, good); !result.Passed {
		t.Fatal(result)
	}
	for _, edit := range []func(*realization.Evidence){func(e *realization.Evidence) { e.Accepted = true }, func(e *realization.Evidence) { e.DriverInvoked = true }, func(e *realization.Evidence) { e.NativeMutated = true }, func(e *realization.Evidence) { e.PortableAfter = "changed" }, func(e *realization.Evidence) { e.NativeAfter = "changed" }, func(e *realization.Evidence) { e.CleanupVerified = false }, func(e *realization.Evidence) { e.ResidualState = []string{"owned-state"} }} {
		bad := good
		edit(&bad)
		if result := realizationMeasuredCase("negative", context, request, bad); result.Passed {
			t.Fatal("dishonest negative evidence passed")
		}
	}
}
