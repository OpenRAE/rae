package admission

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

func TestBehavioralProfileLocalJoins(t *testing.T) {
	e := boundTestOwner(t)
	for _, name := range []string{"participant-opacity-baseline", "participant-opacity-runtime-reference", "participant-opacity-theorem", "participant-crossing", "multi-operation-crossing"} {
		profile := fixtureObject(t, "fixtures/profiles/behavioral-relation-profile-v1/valid/"+name+".json")
		rule, ok := e.checker("behavioral-relation-profile-local-join")
		if !ok {
			t.Fatal("missing profile rule")
		}
		if err := rule.check(validation.Invocation{Instance: profile, Root: profile}); err != nil {
			t.Errorf("profile %s: %v", name, err)
		}
	}
	profile := fixtureObject(t, "fixtures/profiles/behavioral-relation-profile-v1/valid/participant-opacity-baseline.json")
	profile["observation_projection_ref"] = "other-projection"
	if err := behavioralProfile(validation.Invocation{Instance: profile}); err == nil {
		t.Error("mismatched projection was accepted")
	}
	profile = fixtureObject(t, "fixtures/profiles/behavioral-relation-profile-v1/valid/participant-crossing.json")
	object(at(profile, "parameters", "right"))["source_digest"] = at(profile, "parameters", "left", "source_digest")
	if err := behavioralProfile(validation.Invocation{Instance: profile}); err == nil {
		t.Error("shared transition authorities were accepted")
	}
}

type testBehavioralContext struct{ claim []byte }

func (c testBehavioralContext) BehavioralClaim() []byte { return c.claim }

func TestBehavioralRevisionedClaims(t *testing.T) {
	e := boundTestOwner(t)
	taxonomy := fixtureObject(t, "fixtures/profiles/scientific-completeness-taxonomy-v1/valid/minimal.json")
	profile := array(at(taxonomy, "profiles"))[0]
	claim := array(at(profile, "behavioral_claims"))[0]
	if err := e.behavioralClaim(claim, nil); err != nil {
		t.Fatal(err)
	}
	object(claim)["quantifier_scope"] = "all-traces"
	if err := e.behavioralClaim(claim, nil); err == nil {
		t.Error("structural evidence supported universal traces")
	}
	object(claim)["quantifier_scope"] = "single-artifact"
	object(claim)["taxonomy_revision"] = "unknown"
	if err := e.behavioralClaim(claim, nil); err == nil {
		t.Error("unknown catalog revision was accepted")
	}
	evidence := fixtureObject(t, "fixtures/formal-analysis/participant-opacity-analysis-evidence-v1/valid/bounded-counterexample.json")
	data, err := json.Marshal(at(evidence, "claim"))
	if err != nil {
		t.Fatal(err)
	}
	var instance any
	for _, document := range e.owners.Documents() {
		if document.Path == "profiles/behavioral-relation/history/participant-opacity-baseline-v1-sem-231-rev2.json" {
			instance, _ = parseCatalog(document.JSON)
		}
	}
	if err := validateTestDocument(t, e, "behavioral-relation-profile-v1", instance, testBehavioralContext{claim: data}); err != nil {
		t.Fatal(err)
	}
	if err := validateTestDocument(t, e, "behavioral-relation-profile-v1", instance, nil); err == nil {
		t.Error("full profile validation accepted no claim context")
	}
}

func TestBehavioralCatalogAndCompletenessFixture(t *testing.T) {
	e := boundTestOwner(t)
	catalog := fixtureObject(t, "fixtures/concept-authority/behavioral-relations-v1/valid/reference.json")
	if err := behavioralCatalog(validation.Invocation{Instance: catalog}); err != nil {
		t.Fatal(err)
	}
	for _, relation := range object(at(catalog, "relations")) {
		object(relation)["source_refs"] = []any{"missing-bibliography-source"}
	}
	if err := behavioralCatalog(validation.Invocation{Instance: catalog}); err == nil {
		t.Error("dangling bibliography references were accepted")
	}
	taxonomy := fixtureObject(t, "fixtures/profiles/scientific-completeness-taxonomy-v1/valid/minimal.json")
	data, err := json.Marshal(taxonomy)
	if err != nil {
		t.Fatal(err)
	}
	assessment := fixtureObject(t, "fixtures/profiles/scientific-completeness-assessment-v1/valid/minimal.json")
	invocation := validation.Invocation{Instance: assessment, Context: testCompletenessContext{taxonomy: data}}
	if err := validateTestDocument(t, e, "scientific-completeness-assessment-v1", invocation.Instance, invocation.Context); err != nil {
		t.Fatal(err)
	}
	object(assessment)["taxonomy_revision"] = "other"
	if err := validateTestDocument(t, e, "scientific-completeness-assessment-v1", invocation.Instance, invocation.Context); err == nil {
		t.Error("assessment joined another taxonomy revision")
	}
}

func TestBehavioralCatalogRetainsOpacityAssuranceAcrossRevisions(t *testing.T) {
	owner := boundTestOwner(t)
	if revision := owner.authority.CurrentRelationCatalog().TaxonomyRevision; revision != "rev14" {
		t.Fatalf("current behavioral catalog revision = %s", revision)
	}
	revisions := map[string]string{
		"concept-authority/behavioral-relations-v1.json":               "rev14",
		"concept-authority/history/behavioral-relations-v1-rev10.json": "rev10",
		"concept-authority/history/behavioral-relations-v1-rev12.json": "rev12",
	}
	for _, document := range owner.authority.Documents() {
		revision, selected := revisions[document.Path]
		if !selected {
			continue
		}
		delete(revisions, document.Path)
		t.Run(revision, func(t *testing.T) {
			catalog, err := parseCatalog(document.JSON)
			if err != nil || stringAt(catalog, fieldTaxonomyRevision) != revision {
				t.Fatalf("loaded the wrong behavioral catalog revision: %v", err)
			}
			if err := behavioralCatalog(validation.Invocation{Instance: catalog}); err != nil {
				t.Fatal(err)
			}
			checkPackagedOpacityAssurance(t, catalog, revision)
		})
	}
	if len(revisions) != 0 {
		t.Fatalf("packaged behavioral catalog lacks %v", revisions)
	}
}

func checkPackagedOpacityAssurance(t *testing.T, catalog map[string]any, revision string) {
	t.Helper()
	want := map[string]string{"backend_realization_status": "not-realized"}
	switch revision {
	case "rev12":
		want["backend_realization_status"] = "partial"
	case "rev14":
		want["runtime_enforcement_status"] = "partial"
		want["model_check_status"] = "model-checked"
		want["proof_status"] = "proved"
		want["backend_declaration_status"] = "not-declared"
		want["backend_conformance_status"] = "not-tested"
	}
	assurance := at(catalog, "relations", "participant-predicate-opacity", "assurance")
	for field, expected := range want {
		if got := stringAt(assurance, field); got != expected {
			t.Errorf("%s = %q, want %q", field, got, expected)
		}
	}
}

type testCompletenessContext struct{ taxonomy []byte }

func (c testCompletenessContext) CompletenessTaxonomy() []byte { return c.taxonomy }
