// Package conformance runs finite backend probes through the authorized runtime.
package conformance

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

// New shares one immutable portable checker across this runner's calls.
func New(version string) (*Runner, error) {
	checker, err := portable.NewChecker(version)
	if err != nil {
		return nil, err
	}
	return &Runner{checker: checker, version: version}, nil
}
func diagnosticFor(code, address, message string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{Code: code, Domain: "conformance", Address: address, Severity: "error", Message: message}
}
func failed(code, address string) diagnostic.Diagnostic {
	return diagnosticFor(code, address, "The finite probe did not establish the required behavior.")
}
func errorsPresent(ds []diagnostic.Diagnostic) bool {
	return slices.ContainsFunc(ds, func(d diagnostic.Diagnostic) bool { return d.Severity == "error" })
}
func invalid() error { return fault.New(fault.InvalidInput, "conformance-input-invalid", nil) }
func canceled(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fault.New(fault.Operational, "conformance-cancelled", err)
	}
	return nil
}
func refusal(err error) bool {
	kind, ok := fault.CategoryOf(err)
	return ok && (kind == fault.InvalidInput || kind == fault.Conflict || kind == fault.Authorization || kind == fault.EvidenceIntegrity)
}
func targetName(t Target) string {
	if t.Name != "" {
		return t.Name
	}
	if t.Providers.Name != "" {
		return t.Providers.Name
	}
	identity, _ := t.Manifest.Identity.Value()
	name, _ := identity.Name.Value()
	return name
}

//nolint:ireturn // Only the runtime owner admits the sealed target.
func admitProbeTarget(target Target, components control.Components) (control.Target, error) {
	options := target.Providers
	if target.Name != "" {
		if options.Name != "" && options.Name != target.Name {
			return nil, invalid()
		}
		options.Name = target.Name
	}
	return control.NewTargetWithOptions(target.Manifest, components, options)
}
func manifestDocument(t Target) map[string]any { return document(t.Manifest) }
func document(input any) map[string]any {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil
	}
	value, err := ingress.Parse(raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, ingress.Object)
	if err != nil {
		return nil
	}
	out, _ := value.(map[string]any)
	return out
}

func mapValue(m map[string]any, key string) map[string]any {
	out, _ := m[key].(map[string]any)
	return out
}
func listValue(m map[string]any, key string) []any    { out, _ := m[key].([]any); return out }
func stringValue(m map[string]any, key string) string { out, _ := m[key].(string); return out }
func stringsOf(input []any) []string {
	out := make([]string, 0, len(input))
	for _, item := range input {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
func snapshotDocument(snapshot binding.RuntimeSnapshotV1) map[string]any { return document(snapshot) }
func makeCase(name, contract string, ds []diagnostic.Diagnostic) portable.Case {
	return portable.Case{Name: name, Contract: contract, Valid: true, Passed: !errorsPresent(ds), Diagnostics: ds}
}
func appendFailure(c *portable.Case, code, address string) {
	c.Diagnostics = append(c.Diagnostics, failed(code, address))
	c.Passed = false
	c.Outcome = portable.OutcomeFailed
}
func admittedBytes(value any) ([]byte, error) {
	if err := admission.CheckTransportTree(value, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
