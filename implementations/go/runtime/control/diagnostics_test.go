package control

import (
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

func checkProjectedDiagnostic(tb testing.TB, finding any, severity string) {
	tb.Helper()
	var got map[string]any
	err := encodeTo(finding, &got)
	want := map[string]any{"code": "extension.diagnostic", "domain": "extension", "address": "/diagnostics", "message": "An extension reported a diagnostic.", "severity": severity}
	if err != nil || !sameWire(got, want) {
		tb.Fatalf("diagnostic did not retain the fixed public projection: %v", err)
	}
}

func TestRuntimeBackendDiagnosticsUseThePortableContract(t *testing.T) {
	const pointer = "/provisioning/node"
	for _, row := range []struct {
		name, location, message, want string
		valid                         bool
	}{
		{"existing pointer", pointer, "Backend advisory.", pointer, true},
		{"legacy location", "provisioning/node~ready", "Backend advisory.", "/provisioning~1node~0ready", true},
		{"root pointer", "", "Backend advisory.", "", true},
		{"empty message", pointer, "", "", false},
		{"large message", pointer, strings.Repeat("x", 513), "", false},
		{"invalid UTF-8", pointer, "\xff", "", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			findings := []diagnostic.Diagnostic{{Code: "runtime.fixture-advice", Domain: provisioningDomain,
				Address: row.location, Message: row.message, Severity: "warning"}}
			out, err := admitBackendFindings(nil, findings)
			if !row.valid {
				if err == nil || len(out) != 0 {
					t.Fatal("an invalid backend diagnostic was admitted")
				}
				return
			}
			if err != nil || len(out) != 1 || out[0].Address != "/diagnostics" || out[0].Message != "An extension reported a diagnostic." || out[0].Code != "extension.diagnostic" || out[0].Severity != "warning" {
				t.Fatalf("backend diagnostic changed unexpectedly: %v", err)
			}
		})
	}
}
