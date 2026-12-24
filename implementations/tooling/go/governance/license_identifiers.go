package governance

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

const licenseReferencePrefix = "licenseref-"

// spdxIdentifierData is the SPDX list of the locked Python packaging release.
//
//go:embed spdx_identifiers.json
var spdxIdentifierData []byte

var licenseReferenceName = regexp.MustCompile(`^[a-z0-9.-]+$`)

// spdxIdentifiers holds the known identifiers in lower case. SPDX compares
// identifiers without case.
type spdxIdentifiers struct{ licenses, exceptions map[string]bool }

func knownSPDXIdentifiers() (spdxIdentifiers, error) {
	var list struct {
		Licenses   []string `json:"licenses"`
		Exceptions []string `json:"exceptions"`
	}
	if err := json.Unmarshal(spdxIdentifierData, &list); err != nil {
		return spdxIdentifiers{}, err
	}
	return spdxIdentifiers{licenses: lowerLicenseSet(list.Licenses), exceptions: lowerLicenseSet(list.Exceptions)}, nil
}

func lowerLicenseSet(values []string) map[string]bool {
	lowered := make([]string, len(values))
	for index, value := range values {
		lowered[index] = strings.ToLower(value)
	}
	return licenseSet(lowered)
}

// recognized reports whether each grant names a known license, a known
// exception or a LicenseRef.
func (t licenseTerms) recognized(known spdxIdentifiers) bool {
	if t.operator != "" {
		return !slices.ContainsFunc(t.children, func(child licenseTerms) bool { return !child.recognized(known) })
	}
	license, exception, combined := strings.Cut(strings.ToLower(t.grant), " "+strings.ToLower(licenseWith)+" ")
	if combined && !known.exceptions[exception] {
		return false
	}
	if name, reference := strings.CutPrefix(license, licenseReferencePrefix); reference {
		return licenseReferenceName.MatchString(name)
	}
	return known.licenses[strings.TrimSuffix(license, "+")]
}
