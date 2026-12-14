package diagnostic_test

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

func TestFromExtensionRetainsOnlyAllowlistedSeverity(t *testing.T) {
	for _, severity := range []string{"error", "warning", "info", "", "private-severity"} {
		t.Run(severity, func(t *testing.T) {
			input := diagnostic.Diagnostic{Code: "private-code", Severity: severity, Stage: "private-stage", Source: "private-source", Pointer: "private-pointer", OriginalPointer: "private-original", Message: "private-message", Domain: "private-domain", Address: "private-address", Range: &diagnostic.Range{StartLine: 17}}
			original := input
			output := diagnostic.FromExtension(input)
			want := severity
			if want == "" || want == "private-severity" {
				want = "error"
			}
			if output != (diagnostic.Diagnostic{Code: "extension.diagnostic", Domain: "extension", Address: "/diagnostics", Message: "An extension reported a diagnostic.", Severity: want}) {
				t.Fatal("extension fields were retained or safe severity was lost")
			}
			if input != original {
				t.Fatal("projection changed the supplied diagnostic")
			}
		})
	}
}
