package evidence

import (
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

// claimTerms are the comparison-specific terms of claim admission.
type claimTerms struct {
	technique            string
	relations            []string
	left, right          string
	projection           *[2]string
	criterion, supported [2]string
}

// claimProblem returns the diagnostic code and message of the first failed
// claim rule: relation, catalog, finite boundary, carriers, then criterion.
func claimProblem(checker *conformance.Checker, claim conformance.Claim, terms claimTerms) (string, string) {
	prefix := "conformance." + terms.technique
	if !slices.Contains(terms.relations, claim.RelationID) {
		return prefix + "-claim-relation-invalid", "The claim does not use a supported relation."
	}
	if checker.CheckClaim(claim) != nil {
		return prefix + "-claim-invalid", "The claim does not resolve against the canonical behavioral-relation catalog."
	}
	if claim.QuantifierScope != "finite-cases" || claim.EvidenceScope != "finite" {
		return prefix + "-claim-boundary-invalid", "The comparator accepts only finite-case claims with finite evidence."
	}
	if !carriersMatch(claim, terms) {
		return prefix + "-claim-case-mismatch", "The claim carriers do not identify the admitted case."
	}
	if terms.criterion != terms.supported {
		return prefix + "-criterion-unsupported", "The requested criterion is not supported by this comparator."
	}
	return "", ""
}

func carriersMatch(claim conformance.Claim, terms claimTerms) bool {
	if claim.LeftCarrierRef != terms.left || claim.RightCarrierRef != terms.right {
		return false
	}
	return terms.projection == nil || claim.ObservationProjectionRef == terms.projection[0] && claim.ObservationProjectionRevision == terms.projection[1]
}

// missingCapability reports whether a required capability is unavailable.
func missingCapability(required, available []string) bool {
	for _, capability := range required {
		if !slices.Contains(available, capability) {
			return true
		}
	}
	return false
}

// bindingMatches reports whether the evidence binding and every record
// identity equal the admitted authority.
func bindingMatches(authority, binding Binding, identities []RecordIdentity) bool {
	if binding != authority {
		return false
	}
	for _, identity := range identities {
		if identity.Binding != authority {
			return false
		}
	}
	return true
}
