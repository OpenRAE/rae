package evidence

import (
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

// CompareNecessity evaluates one admitted finite binary but-for necessity
// comparison. A failed admission rule makes the outcome unsupported.
func CompareNecessity(checker *conformance.Checker, c NecessityCase, e NecessityEvidence, capabilities []string) NecessityResult {
	address := "necessity-comparison." + c.ID
	result := NecessityResult{
		CaseID: c.ID, Claim: c.Claim, Baseline: c.Baseline, Counterfactual: c.Counterfactual, Identities: slices.Clone(e.identities),
		EvidenceRefs: uniqueRefs(e.baselineTruth.EvidenceRefs, e.counterfactualTruth.EvidenceRefs, e.interventionRefs, e.cleanupRefs),
	}
	result.CaseDigest, _ = c.Digest()
	if code, message := necessityAdmission(checker, c, e, result.CaseDigest, capabilities); code != "" {
		result.Outcome, result.Diagnostics = NecessityUnsupported, []diagnostic.Diagnostic{newDiagnostic(code, address, message)}
		return result
	}
	result.Outcome, result.Diagnostics = necessityDisposition(address, e)
	return result
}

func necessityAdmission(checker *conformance.Checker, c NecessityCase, e NecessityEvidence, caseDigest string, capabilities []string) (string, string) {
	if !e.sealed {
		return "conformance.necessity-evidence-unauthenticated", "The comparison evidence was not produced by the trusted necessity assembler."
	}
	if e.caseDigest != caseDigest {
		return "conformance.necessity-case-evidence-mismatch", "The assembled evidence does not belong to the admitted comparison case."
	}
	terms := claimTerms{technique: "necessity", relations: []string{NecessityRelation}, left: c.CandidateRef, right: c.OutcomeProposition,
		criterion: [2]string{c.CriterionID, c.CriterionVersion}, supported: [2]string{"binary-but-for", "1.0.0"}}
	if code, message := claimProblem(checker, c.Claim, terms); code != "" {
		return code, message
	}
	if missingCapability(c.RequiredCapabilities, capabilities) {
		return "conformance.necessity-capability-unsupported", "The comparator does not have every capability required by the admitted case."
	}
	if e.baselineWorld != c.Baseline.ID || e.baselineRun != c.Baseline.RunRef || e.counterfactualWorld != c.Counterfactual.ID || e.counterfactualRun != c.Counterfactual.RunRef {
		return "conformance.necessity-world-evidence-mismatch", "The evidence does not identify the admitted worlds and run references."
	}
	if !bindingMatches(c.Authority, e.binding, e.identities) {
		return "conformance.necessity-verification-authority-mismatch", "The verification identities do not match the authority admitted by the case."
	}
	for _, truth := range []Truth{e.baselineTruth, e.counterfactualTruth} {
		if truth.PropositionAddress != c.OutcomeProposition || truth.AssertionAddress != c.OutcomeAssertion {
			return "conformance.necessity-world-evidence-mismatch", "A world truth result does not identify the admitted outcome."
		}
	}
	return "", ""
}

// necessityDisposition decides the outcome: unsupported or unknown truth,
// unsupported verification, a false baseline, failed gates, then the
// counterfactual truth.
func necessityDisposition(address string, e NecessityEvidence) (NecessityOutcome, []diagnostic.Diagnostic) {
	one := func(outcome NecessityOutcome, code, message string) (NecessityOutcome, []diagnostic.Diagnostic) {
		return outcome, []diagnostic.Diagnostic{newDiagnostic(code, address, message)}
	}
	truths := []string{e.baselineTruth.Outcome, e.counterfactualTruth.Outcome}
	dispositions := []Disposition{e.intervention, e.matching, e.cleanup}
	if slices.Contains(truths, "unsupported") {
		return one(NecessityUnsupported, "conformance.necessity-outcome-unsupported", "At least one world outcome is unsupported by the admitted apparatus.")
	}
	if slices.Contains(truths, "unknown") {
		return one(NecessityInconclusive, "conformance.necessity-outcome-inconclusive", "At least one world outcome is indeterminate.")
	}
	if slices.Contains(dispositions, Unsupported) {
		return one(NecessityUnsupported, "conformance.necessity-verification-unsupported", "At least one required verification fact is unsupported by the admitted validator.")
	}
	if e.baselineTruth.Outcome == "false" {
		return one(NecessityInconclusive, "conformance.necessity-baseline-nonvacuity-failed", "The baseline outcome is false, so the comparison is inconclusive.")
	}
	if gates := necessityGates(address, e); len(gates) > 0 {
		return NecessityInconclusive, gates
	}
	if e.counterfactualTruth.Outcome == "true" {
		return NecessityRefuted, nil
	}
	return NecessitySupported, nil
}

func necessityGates(address string, e NecessityEvidence) []diagnostic.Diagnostic {
	gates := []diagnostic.Diagnostic{}
	if e.intervention != Verified || len(e.interventionRefs) == 0 {
		gates = append(gates, newDiagnostic("conformance.necessity-intervention-unverified", address, "The declared intervention was not independently verified."))
	}
	if e.matching != Verified || len(e.unmatched) > 0 {
		gates = append(gates, newDiagnostic("conformance.necessity-worlds-incomparable", address, "The worlds do not satisfy the declared matching policy."))
	}
	if e.cleanup != Verified || len(e.cleanupRefs) == 0 {
		gates = append(gates, newDiagnostic("conformance.necessity-cleanup-unverified", address, "Reset and cleanup were not independently verified."))
	}
	if len(e.residual) > 0 {
		gates = append(gates, newDiagnostic("conformance.necessity-residual-state", address, "The comparison left residual owned state."))
	}
	return gates
}
