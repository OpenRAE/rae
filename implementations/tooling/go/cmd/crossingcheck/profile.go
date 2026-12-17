package main

import (
	"bytes"
	"os"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/concept"
	"github.com/OpenRAE/rae/implementations/go/contract/profile"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

func profilePath(multi bool) string {
	if multi {
		return "contracts/profiles/behavioral-relation/participant-crossing-multi-operation-dpbb-finite-v1.json"
	}
	return "contracts/profiles/behavioral-relation/participant-crossing-dpbb-finite-v1.json"
}

type profileAuthority struct {
	doc                   map[string]any
	raw                   []byte
	selected              profile.RelationProfile
	catalog               concept.RelationCatalog
	profiles              *profile.Profiles
	validator             *admission.Validator
	digest, catalogDigest string
}

func readProfile(root *os.Root, multi bool) (*profileAuthority, error) {
	raw, err := readFile(root, profilePath(multi), 256<<10)
	if err != nil {
		return nil, err
	}
	doc, err := decodeObject(raw, 256<<10)
	if err != nil {
		return nil, err
	}
	schemas, err := validation.New(nil)
	if err != nil {
		return nil, err
	}
	validator, err := admission.NewWithSchemas(schemas)
	if err != nil {
		return nil, err
	}
	if err = validator.CheckPortable(termBehavioralRelationProfileV1, raw, ingress.Limits{MaxBytes: 256 << 10, MaxDepth: 32}); err != nil {
		return nil, err
	}
	profiles, err := profile.Load(schemas)
	if err != nil {
		return nil, err
	}
	kind, id, revision := profile.CrossingKind, "participant-crossing-dpbb-finite-v1", "rev2"
	if multi {
		kind, id, revision = profile.CrossingMultiKind, "participant-crossing-multi-operation-dpbb-finite-v1", "rev1"
	}
	selected, err := profiles.RelationProfile(id, revision)
	if err != nil {
		return nil, err
	}
	if err = checkProfileDocument(doc, profiles, raw, multi, kind, id, revision); err != nil {
		return nil, err
	}

	authority, err := concept.Load(schemas)
	if err != nil {
		return nil, err
	}
	catalog, err := authority.RelationCatalog(selected.TaxonomyRevision)
	if err != nil {
		return nil, err
	}
	normalized, err := schemas.Defaulted(termBehavioralRelationProfileV1, raw, ingress.Limits{MaxBytes: 256 << 10, MaxDepth: 32})
	if err != nil {
		return nil, err
	}
	profileDigest, err := jsonDigest(normalized)
	if err != nil {
		return nil, err
	}
	catalogDigest, err := admittedCatalogDigest(root, schemas, authority)
	if err != nil {
		return nil, err
	}
	return &profileAuthority{doc, raw, selected, catalog, profiles, validator, profileDigest, catalogDigest}, nil
}

func catalogModel(schemas *validation.Validator, raw []byte) (map[string]any, error) {
	value, err := schemas.Defaulted("behavioral-relations-v1", raw, ingress.Limits{MaxBytes: 2 << 20, MaxDepth: 32})
	if err != nil {
		return nil, err
	}
	doc, ok := value.(map[string]any)
	if !ok {
		return nil, invalid("invalid catalog")
	}
	return doc, nil
}

func checkProfileDocument(doc map[string]any, profiles *profile.Profiles, raw []byte, multi bool, kind, id, revision string) error {
	parameters, ok := doc["parameters"].(map[string]any)
	if !ok || parameters["kind"] != kind || doc["profile_id"] != id || doc["profile_revision"] != revision {
		return invalid("expected exact crossing profile")
	}
	// The unchanged published profile is the authority. A candidate cannot
	// weaken its domains or select another revision through its own metadata.
	matched := false
	for _, p := range profiles.Documents() {
		if "contracts/"+p.Path == profilePath(multi) {
			matched = bytes.Equal(p.JSON, raw)
		}
	}
	if !matched {
		return invalid("crossing profile differs from admitted authority")
	}
	return nil
}

func admittedCatalogDigest(root *os.Root, schemas *validation.Validator, authority *concept.Authority) (string, error) {
	catalogDigest := ""
	for _, d := range authority.Documents() {
		if d.Path == "concept-authority/history/behavioral-relations-v1-rev8.json" {
			checkout, readErr := readFile(root, "contracts/"+d.Path, 2<<20)
			if readErr != nil || !bytes.Equal(checkout, d.JSON) {
				return "", invalid("crossing-catalog-differs-from-admitted-authority")
			}

			v, err := catalogModel(schemas, d.JSON)
			if err != nil {
				return "", err
			}
			catalogDigest, err = jsonDigest(v)
			if err != nil {
				return "", err
			}
		}
	}
	if catalogDigest == "" {
		return "", invalid("crossing profile catalog revision does not resolve")
	}
	return catalogDigest, nil
}
