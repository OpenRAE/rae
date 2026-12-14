package conformance

import (
	"context"
	"strings"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

const recoverySource = `
name: conformance-recovery
nodes: {host: {type: compute, os: linux}}
evidence_requirements:
  continuity:
    source_class: apparatus
    scope: whole-scenario
    window: execution
    channel: log
    sensitivity: plain
    redaction: none
    integrity: checksum
    retention: run_lifetime
    loss_disclosure: required
execution_policy:
  default:
    policy_id: authored-conformance-policy
    response: RESPONSE
    evidence_refs: [continuity]
`

func (r *Runner) authoredRecovery(ctx context.Context, target Target, selection ModularSelection, kinds []string) (portable.Case, error) {
	evidence := modularEvidence(modularAuthoredRecovery, selection, kinds)
	result := portable.Case{Name: modularAuthoredRecovery, Contract: "provisioning-plan-v1", Valid: true, Passed: true, Basis: portable.FixtureOnly, ProbeKind: probeModularControl, ModularControl: evidence, Limitations: []string{"Parse/compile/plan evidence only; no native retry, checkpoint or resume claim."}}
	policies := []any{}
	for _, response := range []string{"terminate", executionResume} {
		planned, err := planProbe(ctx, target, []byte(strings.ReplaceAll(recoverySource, "RESPONSE", response)), nil)
		if err != nil || planned.Plan == nil {
			appendFailure(&result, "conformance.modular-recovery-policy", modularAuthoredRecovery)
			break
		}
		operations := objectRows(listValue(document(planned.Plan.Provisioning()), "operations"))
		if len(operations) == 0 {
			appendFailure(&result, "conformance.modular-recovery-policy", modularAuthoredRecovery)
			break
		}
		bound, valid := recoveryOperationPolicies(operations, response)
		policies = append(policies, bound...)
		if !valid {
			appendFailure(&result, "conformance.modular-recovery-policy", modularAuthoredRecovery)
		}
		if response == executionResume && !slicesContainDiagnosticPrefix(planned.Diagnostics, "execution-policy.") {
			appendFailure(&result, "conformance.modular-recovery-policy", modularAuthoredRecovery)
		}
	}
	var err error
	result.ProbeDigest, err = commitment(recoverySource)
	if err != nil {
		return result, err
	}
	evidence.ArtifactDigests["policy"], err = commitment(policies)
	return result, err
}

func slicesContainDiagnosticPrefix(diagnostics []diagnostic.Diagnostic, prefix string) bool {
	for _, d := range diagnostics {
		if strings.HasPrefix(d.Code, prefix) {
			return true
		}
	}
	return false
}

func recoveryOperationPolicies(operations []map[string]any, response string) ([]any, bool) {
	var policies []any
	valid := true
	for _, operation := range operations {
		effective := mapValue(operation, "execution_policy")
		policy := mapValue(effective, "policy")
		if policy["response"] != response || policy["policy_id"] != "authored-conformance-policy" || effective["governing_scope"] != "#/" {
			valid = false
			break
		}
		policies = append(policies, effective)
	}
	return policies, valid
}
