package semantic

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

// runPortable dispatches a registered portable artifact to its phase.
// Only validate, inspect and conformance are defined for portable contracts.
func (s *Service) runPortable(command Command, raw []byte) (Result, error) {
	root, strength, _ := admission.PortableContract(command.Contract)
	result := newResult(command.Operation, command.Contract, "")
	if !slices.Contains([]string{termValidate, termInspect, termConformance}, command.Operation) {
		return refuse(result, Unsupported, diagnostic("cli.operation-unsupported", "cli", "The selected operation is not defined for this contract.")), nil
	}
	shape := ingress.Object
	if root == "array" {
		shape = ingress.Array
	}
	payload, err := ingress.Parse(raw, ingress.Limits{MaxBytes: MaxInputBytes}, shape)
	if err != nil {
		var refused *ingress.Error
		if !errors.As(err, &refused) {
			return Result{}, err
		}
		return refuse(result, Invalid, diagnostic("json."+refused.Code, "json-ingress", "Portable JSON input was rejected.")), nil
	}
	findings, err := s.portableFindings(command.Contract, raw)
	if err != nil {
		return Result{}, err
	}
	result.Diagnostics = findings
	result.ValidationStrength = new(strength)
	if len(findings) > 0 {
		result.Status = Invalid
	}
	result.Payload = phaseSummary(command.Operation, root, payload, result.Status == Success)
	return result, nil
}

// portableFindings maps the portable check to value-free conformance findings.
func (s *Service) portableFindings(contract string, raw []byte) ([]Diagnostic, error) {
	err := s.owners.contracts.CheckPortable(contract, raw, ingress.Limits{MaxBytes: MaxInputBytes})
	if err == nil {
		return []Diagnostic{}, nil
	}
	if category, known := fault.CategoryOf(err); !known || category != fault.InvalidInput {
		return nil, err
	}
	var classified *fault.Error
	if errors.As(err, &classified) && classified.Code() == "contract-semantic-context-required" {
		return []Diagnostic{conformanceFinding("conformance.semantic-context-required", contract, "The payload needs trusted context for semantic validation.")}, nil
	}
	if root, _, _ := admission.PortableContract(contract); root == "array" {
		if findings := s.eventFindings(contract, raw); len(findings) > 0 {
			return findings, nil
		}
	}
	return []Diagnostic{conformanceFinding("conformance.schema-invalid", contract, "The payload failed contract validation.")}, nil
}

// eventFindings checks each event of a history stream on its own, so each
// refused event keeps its index, as the stream contract reports.
func (s *Service) eventFindings(contract string, raw []byte) []Diagnostic {
	var events []json.RawMessage
	if json.Unmarshal(raw, &events) != nil {
		return nil
	}
	findings := []Diagnostic{}
	for index, event := range events {
		single := append(append([]byte("["), event...), ']')
		if s.owners.contracts.CheckPortable(contract, single, ingress.Limits{MaxBytes: MaxInputBytes}) != nil {
			findings = append(findings, conformanceFinding("conformance.schema-invalid", contract+"["+strconv.Itoa(index)+"]", "The history event failed contract validation."))
		}
	}
	return findings
}

func conformanceFinding(code, address, message string) Diagnostic {
	return Diagnostic{Code: code, Domain: termConformance, Address: address, Message: message, Severity: "error"}
}

func phaseSummary(operation, root string, payload any, admitted bool) map[string]any {
	count := members(payload)
	switch operation {
	case termValidate:
		return map[string]any{termPhase: "contract-admission", termRootType: root, "member_count": count, "admitted": admitted}
	case termInspect:
		summary := map[string]any{termPhase: "inspection", termRootType: root, "member_count": count}
		if object, ok := payload.(map[string]any); ok {
			keys := make([]string, 0, len(object))
			for key := range object {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			summary["members"] = keys
		} else {
			summary["item_count"] = count
		}
		return summary
	default:
		return map[string]any{termPhase: "contract-conformance", termRootType: root, "check": "registered-contract", "passed": admitted}
	}
}

func members(payload any) int {
	switch value := payload.(type) {
	case map[string]any:
		return len(value)
	case []any:
		return len(value)
	default:
		return 0
	}
}
