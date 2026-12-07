package processing

import (
	"bytes"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// Terms that the reports repeat.
const (
	termScenarioName = "scenario_name"
	termDiagnostics  = "diagnostics"
)

// decodeNumbers decodes JSON and keeps each number as its exact text.
func decodeNumbers(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(target)
}

// diagnosticPayload is the report form of a planner diagnostic. It keeps
// the five members of the retained command contract.
type diagnosticPayload struct {
	Code     string `json:"code"`
	Domain   string `json:"domain"`
	Address  string `json:"address"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
}

// diagnosticPayloads returns the report form of each diagnostic, in order.
func diagnosticPayloads(findings []diagnostic.Diagnostic) []diagnosticPayload {
	payloads := make([]diagnosticPayload, len(findings))
	for i, finding := range findings {
		payloads[i] = diagnosticPayload{Code: finding.Code, Domain: finding.Domain, Address: finding.Address, Message: finding.Message, Severity: finding.Severity}
	}
	return payloads
}
