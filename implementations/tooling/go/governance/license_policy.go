package governance

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"slices"
	"strings"
)

const (
	errLicensePolicy = selectionError("license policy authority is invalid")
	errLicenseGrant  = selectionError("license grant is not approved")

	blueOakVersion = "16"
	blueOakSource  = "https://blueoakcouncil.org/list"
)

// licensePolicy holds the reviewed grants.
type licensePolicy struct {
	allowed    map[string]bool
	combined   map[string]bool
	aliases    map[string]string
	prohibited []string
	sha256     string
}

type licensePolicyDocument struct {
	SnapshotSHA256 string   `json:"snapshot_sha256"`
	Allowed        []string `json:"allowed_spdx"`
	Aliases        []struct {
		From           string `json:"from"`
		To             string `json:"to"`
		Evidence       string `json:"evidence"`
		EvidenceSHA256 string `json:"evidence_sha256"`
	} `json:"aliases"`
	Combined   []string `json:"allowed_with"`
	Prohibited []string `json:"prohibited_families"`
}

type blueOakSnapshot struct {
	Version     string `json:"version"`
	Source      string `json:"source_uri"`
	Attribution string `json:"attribution"`
	Ratings     []struct {
		Name        string   `json:"name"`
		Identifiers []string `json:"identifiers"`
	} `json:"ratings"`
}

// readLicensePolicy reads the reviewed policy. The allowed grants must equal
// the identifiers of the pinned Blue Oak list.
func readLicensePolicy(r *repository) (licensePolicy, error) {
	document, err := readToolingDocument(r, licensePolicyPath)
	if err != nil {
		return licensePolicy{}, err
	}
	if err = validateToolingRecord(r, document, licensePolicyPath, ""); err != nil {
		return licensePolicy{}, err
	}
	var record licensePolicyDocument
	digest, err := decodeLicenseAuthority(r, licensePolicyPath, &record, false)
	if err != nil {
		return licensePolicy{}, err
	}
	allowed, err := blueOakGrants(r, record.SnapshotSHA256)
	if err != nil {
		return licensePolicy{}, err
	}
	policy := licensePolicy{allowed: licenseSet(allowed), combined: licenseSet(record.Combined), aliases: map[string]string{}, prohibited: record.Prohibited, sha256: digest}
	if len(record.Allowed) != len(allowed) || len(policy.allowed) != len(allowed) || slices.ContainsFunc(record.Allowed, func(grant string) bool { return !policy.allowed[grant] }) {
		return licensePolicy{}, errLicensePolicy
	}
	for _, alias := range record.Aliases {
		terms, err := parseLicense(alias.To)
		if _, duplicate := policy.aliases[alias.From]; err != nil || duplicate || !terms.within(policy.allowed) || !licenseEvidenceMatches(r, alias.Evidence, alias.EvidenceSHA256) {
			return licensePolicy{}, errLicensePolicy
		}
		policy.aliases[alias.From] = alias.To
	}
	return policy, nil
}

// decodeLicenseAuthority decodes one duplicate-free JSON authority and returns
// the digest of its bytes.
func decodeLicenseAuthority(r *repository, name string, target any, closed bool) (string, error) {
	if _, err := readToolingDocument(r, name); err != nil {
		return "", err
	}
	data, err := r.readLimit(name, toolingAuthorityLimit)
	if err != nil {
		return "", errLicensePolicy
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if closed {
		decoder.DisallowUnknownFields()
	}
	if decoder.Decode(target) != nil {
		return "", errLicensePolicy
	}
	return licenseDigest(data), nil
}

// blueOakGrants returns the identifiers of the pinned list.
func blueOakGrants(r *repository, expected string) ([]string, error) {
	var snapshot blueOakSnapshot
	digest, err := decodeLicenseAuthority(r, licenseSnapshotPath, &snapshot, true)
	if err != nil {
		return nil, err
	}
	names, grants := []string{}, []string{}
	for _, rating := range snapshot.Ratings {
		if len(rating.Identifiers) == 0 || slices.Contains(rating.Identifiers, "") {
			return nil, errLicensePolicy
		}
		names = append(names, rating.Name)
		grants = append(grants, rating.Identifiers...)
	}
	if digest != expected || snapshot.Version != blueOakVersion || snapshot.Source != blueOakSource || snapshot.Attribution == "" ||
		!slices.Equal(names, []string{"Model", "Gold", "Silver", "Bronze", "Lead"}) {
		return nil, errLicensePolicy
	}
	return grants, nil
}

// within reports whether each grant of the expression is in the set.
func (t licenseTerms) within(allowed map[string]bool) bool {
	if t.operator == "" {
		return allowed[t.grant]
	}
	return !slices.ContainsFunc(t.children, func(child licenseTerms) bool { return !child.within(allowed) })
}

// grants returns the approved grants of one component. Each grant must be in
// the recorded obligations.
func (p licensePolicy) grants(expression, selected string, obligations []string) ([]string, error) {
	original, err := parseLicense(p.normalize(expression))
	if err != nil {
		return nil, err
	}
	choice, err := parseLicense(p.normalize(selected))
	if err != nil {
		return nil, err
	}
	grants, err := selectedGrants(original, choice)
	if err != nil {
		return nil, err
	}
	for _, grant := range grants {
		if p.prohibits(grant) || !p.allowed[grant] && !p.combined[grant] || !slices.Contains(obligations, grant) {
			return nil, errLicenseGrant
		}
	}
	return grants, nil
}

func (p licensePolicy) normalize(expression string) string {
	if target, ok := p.aliases[expression]; ok {
		return target
	}
	return expression
}

func (p licensePolicy) prohibits(grant string) bool {
	license, _, _ := strings.Cut(grant, " "+licenseWith+" ")
	return slices.ContainsFunc(p.prohibited, func(family string) bool {
		matched, err := path.Match(family, license)
		return matched || err != nil
	})
}

// licenseEvidenceMatches reports whether a regular file has the recorded digest.
func licenseEvidenceMatches(r *repository, name, expected string) bool {
	if !regularRepoFile(r, name) {
		return false
	}
	data, err := r.readLimit(name, toolingAuthorityLimit)
	return err == nil && licenseDigest(data) == expected
}

func licenseDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func licenseSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, value := range values {
		set[value] = true
	}
	return set
}
