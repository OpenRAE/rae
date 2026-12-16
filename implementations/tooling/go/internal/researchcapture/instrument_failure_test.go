package researchcapture

import "testing"

func TestInstrumentFailureKeepsUnstructuredDiagnosticsPrivate(t *testing.T) {
	const generic = "research replay instrument failed, timed out, or exceeded its output bound"
	for _, spec := range []struct{ diagnostic, want string }{
		{"researchcheck: capture replay failed: crossing-proof-adapter-failed\n", "research replay instrument failed: crossing-proof-adapter-failed"},
		{"private payload", generic},
		{"researchcheck: capture replay failed: /private/path\n", generic},
		{"researchcheck: capture replay failed: good-code\nprivate payload\n", generic},
		{"researchcheck: capture replay failed: \n", generic},
	} {
		if got := instrumentFailure(spec.diagnostic).Error(); got != spec.want {
			t.Fatalf("failure = %q, want %q", got, spec.want)
		}
	}
}
