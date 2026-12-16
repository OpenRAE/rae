package conformance

import (
	"encoding/json"
	"os"
	"testing"
)

func TestLiveProfileCoordinatesAreGoverned(t *testing.T) {
	checker, err := NewChecker("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	claim, digest, err := checker.RelationProfile("participant-opacity-runtime-reference-v1", "sem-231/runtime-rev2")
	if err != nil {
		t.Fatal(err)
	}
	if claim.RelationID != "participant-predicate-opacity" || claim.ObservationProjectionRef == "" || !exactDigest.MatchString(digest) {
		t.Fatalf("coordinates = %+v, %q", claim, digest)
	}
	if _, _, err = checker.RelationProfile("participant-opacity-runtime-reference-v1", "unknown"); err == nil {
		t.Fatal("unknown profile revision was accepted")
	}
}

func TestValidateFixtureResolvesEventSchemaNameAndVersion(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/fixtures/participant-runtime/participant-crossing-occurrence-v1/valid/request.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture map[string]any
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	diagnostics, err := ValidateFixture(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	fixture["schema_version"] = "9.0.0"
	if _, err = ValidateFixture(fixture); err == nil {
		t.Fatal("an unknown fixture identity was accepted")
	}
}
