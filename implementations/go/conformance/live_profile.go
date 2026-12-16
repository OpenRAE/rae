package conformance

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

// ManifestDigest returns the normalized published backend payload commitment.
func (c *Checker) ManifestDigest(manifest binding.BackendManifestV2) (string, error) {
	return c.backendDigest(manifest)
}

// RelationProfile returns exact governed coordinates and their content commitment.
// The caller supplies the observation's scope, assurance axis and evidence, then checks the claim.
func (c *Checker) RelationProfile(id, revision string) (Claim, string, error) {
	p, err := c.profiles.RelationProfile(id, revision)
	if err != nil {
		return Claim{}, "", err
	}
	for _, doc := range c.profiles.Documents() {
		if doc.ContractID != "behavioral-relation-profile-v1" {
			continue
		}
		var fields struct {
			ID       string `json:"profile_id"`
			Revision string `json:"profile_revision"`
		}
		if json.Unmarshal(doc.JSON, &fields) != nil || fields.ID != id || fields.Revision != revision {
			continue
		}
		var value any
		if err := json.Unmarshal(doc.JSON, &value); err != nil {
			return Claim{}, "", err
		}
		digest, err := jcsDigest(value)
		if err != nil {
			return Claim{}, "", err
		}
		return Claim{TaxonomyID: p.TaxonomyID, TaxonomyRevision: p.TaxonomyRevision, RelationID: p.RelationID, LeftCarrierRef: p.LeftCarrierRef, RightCarrierRef: p.RightCarrierRef, ObservationProjectionRef: p.ObservationProjectionRef, ObservationProjectionRevision: p.ObservationProjectionRevision, RelationParameterProfileRef: p.ID, RelationParameterProfileRevision: p.Revision}, digest, nil
	}
	return Claim{}, "", reportInvalid()
}
