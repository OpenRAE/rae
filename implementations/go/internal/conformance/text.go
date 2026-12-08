package conformance

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
)

// EncodeText renders the human projection of a report. It renders the same
// validated projection as EncodeReport, so both forms report one result.
// Every value is escaped, so untrusted text stays inert in a terminal.
func (c *Checker) EncodeText(r Report) (string, error) {
	encoded, err := c.EncodeReport(r)
	if err != nil {
		return "", err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var payload map[string]any
	if err = decoder.Decode(&payload); err != nil {
		return "", err
	}
	summary, _ := payload["summary"].(map[string]any)
	lines := textHeader(payload, summary)
	for _, key := range []string{"unsupported_contract_gaps", "unsupported_capability_gaps", "contract_versions", "contract_digests", "provenance"} {
		if pyrepr.Truthy(payload[key]) {
			lines = append(lines, key+": "+safeText(payload[key]))
		}
	}
	for _, item := range textItems(summary["missing_checks"]) {
		lines = append(lines, "missing required check: "+safeText(item))
	}
	for _, item := range textItems(payload["cases"]) {
		if record, ok := item.(map[string]any); ok {
			lines = append(lines, textCase(record)...)
		}
	}
	lines = append(lines, prefixed("support: ", summary["support"])...)
	lines = append(lines, textDiagnostics(payload["diagnostics"], "")...)
	lines = append(lines, prefixed("limitation: ", summary["limitations"])...)
	lines = append(lines, prefixed("nonclaim: ", summary["explicit_non_claims"])...)
	return strings.Join(lines, "\n"), nil
}

func textHeader(payload, summary map[string]any) []string {
	outcome := "failed"
	if payload["passed"] == true {
		outcome = "passed"
	}
	achieved := summary["achieved_profile"]
	if !pyrepr.Truthy(achieved) {
		achieved = "none"
	}
	return []string{
		safeText(payload["subject_kind"]) + " conformance: " + outcome,
		"requested: " + safeText(payload["profile"]) + "; achieved: " + safeText(achieved),
		"native conformance: " + safeText(strings.ToLower(pyrepr.Str(payload["native_conformance"]))),
		"checks: " + safeText(summary["checks"]),
		"validation basis: " + safeText(summary["validation_basis"]),
		"subject: " + safeText(payload["subject_name"]) + "; version: " + safeText(payload["subject_version"]),
		"profile version: " + safeText(payload["profile_version"]) + "; digest: " + safeText(payload["profile_digest"]),
		"producer version: " + safeText(payload["tool_version"]) + "; reporter version: " + safeText(payload["reporter_version"]),
	}
}

func textCase(record map[string]any) []string {
	lines := []string{safeText(record["outcome"]) + ": " + safeText(record["contract_name"]) + "/" + safeText(record["name"]) + " (" + safeText(record["execution_basis"]) + ")"}
	lines = append(lines, textDiagnostics(record["diagnostics"], "  ")...)
	if pyrepr.Truthy(record["evidence_refs"]) {
		lines = append(lines, "  evidence: "+safeText(record["evidence_refs"]))
	}
	if cleanup, present := record["cleanup_verified"]; present && cleanup != nil {
		lines = append(lines, "  cleanup verified: "+safeText(strings.ToLower(pyrepr.Str(cleanup))))
	}
	lines = append(lines, prefixed("  residual state: ", record["residual_state"])...)
	if pyrepr.Truthy(record["validation_strength"]) {
		lines = append(lines, "  validation strength: "+safeText(record["validation_strength"]))
	}
	return lines
}

func textDiagnostics(value any, prefix string) []string {
	var lines []string
	for _, item := range textItems(value) {
		if record, ok := item.(map[string]any); ok {
			lines = append(lines, prefix+safeText(record["code"])+": "+safeText(record["message"]))
		}
	}
	return lines
}

func prefixed(prefix string, value any) []string {
	var lines []string
	for _, item := range textItems(value) {
		lines = append(lines, prefix+safeText(item))
	}
	return lines
}

func textItems(value any) []any {
	items, _ := value.([]any)
	return items
}

// safeText returns the text form of a value as an ASCII-escaped JSON string
// body, as the reference does.
func safeText(value any) string {
	encoded, err := json.Marshal(pyrepr.Str(value))
	if err != nil {
		return ""
	}
	escaped, err := canonjson.Sorted(encoded, true)
	if err != nil || len(escaped) < 2 {
		return ""
	}
	return string(escaped[1 : len(escaped)-1])
}
