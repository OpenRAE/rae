package conformance

import (
	"strconv"
)

// claimScope names the carriers, subject and evidence boundary of a bounded
// claim. Empty fields take the backend-profile defaults.
type claimScope struct {
	left, right, subject, boundary string
}

// boundedClaim describes exactly what the finite cases of a report show.
func boundedClaim(profile string, cases []Case, scope claimScope) Claim {
	refs := make([]string, 0, len(cases))
	for _, item := range cases {
		refs = append(refs, item.ref())
	}
	if scope.subject == "" {
		scope.subject = "Backend conformance for profile " + profile
	}
	if scope.right == "" {
		scope.right = "backend-profile:" + profile
	}
	if scope.boundary == "" {
		scope.boundary = "The " + strconv.Itoa(len(cases)) + " named fixture and target-probe cases recorded in this report; " +
			"no unexecuted input, trace, scheduler, strategy, or environment is quantified."
	}
	return Claim{
		TaxonomyID: "raes-behavioral-relations", TaxonomyRevision: "rev8", RelationID: "bounded-probe-success", Subject: scope.subject,
		LeftCarrierRef: scope.left, RightCarrierRef: scope.right,
		ObservationProjectionRef: "backend-conformance-case-report", ObservationProjectionRevision: "rev1",
		QuantifierScope: "finite-cases", EvidenceScope: "finite", EvidenceBoundary: scope.boundary, AssuranceStatus: "tested",
		EvidenceRefs: refs,
		Limitations:  []string{"Case results are bounded by the selected profile, corpus revision, target, and execution environment."},
		ExplicitNonClaims: []string{
			"Does not establish trace equivalence or bisimulation.",
			"Does not establish strategic, epistemic, probabilistic, timed, or partial-order equivalence.",
			"Finite generated probes do not establish universal realizability outside the recorded envelope dimensions.",
			"Fixture-only and hermetic-live execution do not establish native-daemon conformance.",
		},
	}
}

// contractDigests pins the published schema of each required contract. A
// required contract without a published schema fails the run.
func (c *Checker) contractDigests(ids []string) (map[string]string, error) {
	digests := map[string]string{}
	for _, id := range ids {
		schema, err := c.schemas.Schema(id)
		if err != nil {
			return nil, err
		}
		value, err := sortedDigest(schema)
		if err != nil {
			return nil, err
		}
		digests[id] = value
	}
	return digests, nil
}

// processorProvenance records the selection and the profiles that interpret
// a processor report.
func (c *Checker) processorProvenance(semantic semanticProcessing, features []string, probes []Probe, backendDigest string) (map[string]any, error) {
	selected := make([]map[string]any, 0, len(probes))
	for _, probe := range probes {
		probeDigest, err := jcsDigest(probe)
		if err != nil {
			return nil, err
		}
		selected = append(selected, map[string]any{"name": probe.Name, "valid": probe.Valid, "digest": probeDigest})
	}
	validation, err := c.profiles.SelectValidationProfile(validationProfileID, validationProfileVer, validationSubjectKind)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"requested_features":      features,
		"selected_probes":         selected,
		"semantic_profile":        map[string]any{"id": semantic.ID, "version": semantic.Version, "digest": semantic.Digest},
		"planning_backend_digest": backendDigest,
		"validation_profile_reference": map[string]any{
			"profile_id": validation.ID, "profile_version": validation.Version, "subject_kind": validationSubjectKind,
		},
		"validation_profile_limitation": "Reference for interpreting report checks; no validation disclosure or report-wide achieved strength is asserted.",
	}, nil
}
