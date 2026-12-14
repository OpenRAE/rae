package control

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const portableDiagnosticLimit = 1024

type portableDiagnostic struct {
	Code     string `json:"code"`
	Domain   string `json:"domain"`
	Address  string `json:"address"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
}

func admitBackendFindings(plan any, findings []diagnostic.Diagnostic) ([]portableDiagnostic, error) {
	if len(findings) == 0 {
		return nil, nil
	}
	if len(findings) > portableDiagnosticLimit {
		return nil, invalidCommand()
	}
	var redact bool
	if provisioning, ok := plan.(binding.ProvisioningPlanV1); ok {
		accounts, err := credentialAccountPayloads(provisioning)
		if err != nil {
			return nil, err
		}
		redact = len(accounts) != 0
	}
	notices := make([]portableDiagnostic, 0, len(findings))
	schemas, err := supervisionSchemas()
	if err != nil {
		return nil, err
	}
	for _, finding := range findings {
		message := finding.Message
		if redact {
			message = "Backend reported an account credential diagnostic."
		}
		notice := portableDiagnostic{finding.Code, finding.Domain, finding.Address, message, finding.Severity}
		if !validBackendFinding(schemas, notice) {
			// Older backends can supply a dotted address. Preserve it as one pointer token.
			notice.Address = pointerAddress(notice.Address)
			if !validBackendFinding(schemas, notice) {
				return nil, invalidCommand()
			}
		}
		notices = append(notices, notice)
	}
	return notices, nil
}

// pointerAddress returns a dotted address as one JSON pointer token, the
// portable diagnostic address form.
func pointerAddress(address string) string {
	return "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(address)
}

func validBackendFinding(schemas *validation.Validator, notice portableDiagnostic) bool {
	if !utf8.ValidString(notice.Address) || !utf8.ValidString(notice.Code) || !utf8.ValidString(notice.Domain) || !utf8.ValidString(notice.Message) {
		return false
	}
	body, err := json.Marshal(notice)
	if err != nil {
		return false
	}
	_, err = schemas.DecodeObjectFragment("operation-status-v1", "#/$defs/DiagnosticModel", body, snapshotLimits())
	return err == nil
}

func terminalDiagnostics(outcome settlement) []portableDiagnostic {
	message := map[string]string{
		stateFailed:        "Operation completed with a known failure.",
		stateCancelled:     "Operation was cancelled without an unclassified backend effect.",
		stateIndeterminate: "Operation outcome could not be established; explicit resolution is required.",
	}[outcome.state]
	count := portableDiagnosticLimit
	if message != "" {
		count--
	}
	out := append([]portableDiagnostic{}, outcome.diagnostics[:min(count, len(outcome.diagnostics))]...)
	if message != "" {
		out = append(out, portableDiagnostic{
			"runtime.control-plane.operation-" + outcome.state, runtimeDomain, "/state", message, severityError,
		})
	}
	return out
}
