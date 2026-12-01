package conformance

import "encoding/json"

// Claim is a bounded behavioral claim binding. It ties a subject to one
// revisioned relation of the behavioral-relation catalog. An empty optional
// text field is absent; the JSON form writes it as null.
type Claim struct {
	TaxonomyID, TaxonomyRevision, RelationID, Subject               string
	LeftCarrierRef, RightCarrierRef                                 string
	ObservationProjectionRef, ObservationProjectionRevision         string
	RelationParameterProfileRef, RelationParameterProfileRevision   string
	QuantifierScope, EvidenceScope, AssuranceAxis, EvidenceBoundary string
	AssuranceStatus                                                 string
	EvidenceRefs, Limitations, ExplicitNonClaims                    []string
}

type claimJSON struct {
	TaxonomyID                       string   `json:"taxonomy_id"`
	TaxonomyRevision                 string   `json:"taxonomy_revision"`
	RelationID                       string   `json:"relation_id"`
	Subject                          string   `json:"subject"`
	LeftCarrierRef                   *string  `json:"left_carrier_ref"`
	RightCarrierRef                  *string  `json:"right_carrier_ref"`
	ObservationProjectionRef         *string  `json:"observation_projection_ref"`
	ObservationProjectionRevision    *string  `json:"observation_projection_revision"`
	RelationParameterProfileRef      *string  `json:"relation_parameter_profile_ref"`
	RelationParameterProfileRevision *string  `json:"relation_parameter_profile_revision"`
	QuantifierScope                  string   `json:"quantifier_scope"`
	EvidenceScope                    string   `json:"evidence_scope"`
	AssuranceAxis                    *string  `json:"assurance_axis"`
	EvidenceBoundary                 string   `json:"evidence_boundary"`
	AssuranceStatus                  string   `json:"assurance_status"`
	EvidenceRefs                     []string `json:"evidence_refs"`
	Limitations                      []string `json:"limitations"`
	ExplicitNonClaims                []string `json:"explicit_non_claims"`
}

// MarshalJSON writes the published claim-binding form.
func (c Claim) MarshalJSON() ([]byte, error) {
	return json.Marshal(claimJSON{
		TaxonomyID: c.TaxonomyID, TaxonomyRevision: c.TaxonomyRevision, RelationID: c.RelationID, Subject: c.Subject,
		LeftCarrierRef: optional(c.LeftCarrierRef), RightCarrierRef: optional(c.RightCarrierRef),
		ObservationProjectionRef: optional(c.ObservationProjectionRef), ObservationProjectionRevision: optional(c.ObservationProjectionRevision),
		RelationParameterProfileRef: optional(c.RelationParameterProfileRef), RelationParameterProfileRevision: optional(c.RelationParameterProfileRevision),
		QuantifierScope: c.QuantifierScope, EvidenceScope: c.EvidenceScope, AssuranceAxis: optional(c.AssuranceAxis),
		EvidenceBoundary: c.EvidenceBoundary, AssuranceStatus: c.AssuranceStatus,
		EvidenceRefs: list(c.EvidenceRefs), Limitations: list(c.Limitations), ExplicitNonClaims: list(c.ExplicitNonClaims),
	})
}

// optional returns nil for an absent text value.
func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// list returns an empty list for a nil list, so that JSON writes [].
func list(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
