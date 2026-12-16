package diagnostic

// FromExtension replaces extension-controlled values with a fixed public record.
// Only the allowlisted severity is retained; unknown severity becomes an error.
func FromExtension(input Diagnostic) Diagnostic {
	severity := input.Severity
	switch severity {
	case "error", "warning", "info":
	default:
		severity = "error"
	}
	return Diagnostic{Code: "extension.diagnostic", Domain: "extension", Address: "/diagnostics", Message: "An extension reported a diagnostic.", Severity: severity}
}
