package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type profilePreparationFixture struct {
	preparationBackend

	context  binding.DomainProfileResolutionContextV1
	findings []diagnostic.Diagnostic
	err      error
	calls    int
}

func (fixture *profilePreparationFixture) DomainProfileContext() binding.DomainProfileResolutionContextV1 {
	return fixture.context
}

func (fixture *profilePreparationFixture) ValidateProfiles(context.Context, binding.ProvisioningPlanV1) ([]diagnostic.Diagnostic, error) {
	fixture.calls++
	return fixture.findings, fixture.err
}

func TestRuntimePreparedProfilesRequirePinnedBackendAuthority(t *testing.T) {
	plan, expected := profilePreparationPlan(t)
	mismatch := expected
	if err := setField(&mismatch.NamespaceAdmissions, []any{}); err != nil {
		t.Fatal(err)
	}
	notice := diagnostic.Diagnostic{Severity: "warning", Code: "test.profile-advice"}
	for _, row := range []struct {
		name        string
		context     binding.DomainProfileResolutionContextV1
		findings    []diagnostic.Diagnostic
		backendErr  error
		wantCalls   int
		wantSuccess bool
	}{
		{name: "matching context", context: expected, findings: []diagnostic.Diagnostic{notice}, wantCalls: 1, wantSuccess: true},
		{name: "changed context", context: mismatch},
		{name: "validation unavailable", context: expected, backendErr: errors.New("profile validation unavailable"), wantCalls: 1},
		{name: "validation refused", context: expected, findings: []diagnostic.Diagnostic{{Severity: "error"}}, wantCalls: 1},
	} {
		t.Run(row.name, func(t *testing.T) {
			backend := &profilePreparationFixture{context: row.context, findings: row.findings, err: row.backendErr}
			got, err := validatePreparedProfiles(t.Context(), backend, plan, plan.Provisioning())
			if (err == nil) != row.wantSuccess || backend.calls != row.wantCalls {
				t.Fatalf("profile validation called %d times, want %d, error %v", backend.calls, row.wantCalls, err)
			}
			if row.wantSuccess && (len(got) != 1 || got[0].Code != notice.Code) {
				t.Fatalf("profile warning was lost: %v", got)
			}
		})
	}
	if _, err := validatePreparedProfiles(t.Context(), &preparationBackend{}, plan, plan.Provisioning()); err == nil {
		t.Fatal("a backend without profile validation was accepted")
	}
}

//nolint:ireturn // The planner returns a sealed execution plan.
func profilePreparationPlan(t *testing.T) (planning.ExecutionPlan, binding.DomainProfileResolutionContextV1) {
	t.Helper()
	validator, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../../contracts/fixtures/plans/plan-realization-profiles-v1/valid/resource-label-authority.json")
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := admission.SealFixture(validator, "plan-realization-profiles-v1", "valid", raw, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	var authority binding.PlanRealizationProfilesV1
	if decodeErr := json.Unmarshal(sealed, &authority); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	definitions, _ := authority.Definitions.Value()
	definition, _ := definitions[0].Definition.Value()
	coordinate, _ := definition.Coordinate.Value()
	semantic, _ := definition.SemanticContract.Value()
	var expected binding.DomainProfileResolutionContextV1
	if encodeErr := setField(&expected.Definitions, definitions); encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if encodeErr := setField(&expected.NamespaceAdmissions, []any{map[string]string{
		"namespace": "com.example.private", "authority": "urn:example:profiles", "trust_decision_id": "trust",
	}}); encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if encodeErr := setField(&expected.SupportDeclarations, []any{map[string]any{
		"coordinate": coordinate, "semantic_contract": semantic,
		"operations":                []string{"comparison", "execution", "semantic-validation", "structural-validation"},
		"supported_schema_dialects": []string{"https://json-schema.org/draft/2020-12/schema"},
		"supported_schema_keywords": []string{"$id", "$schema", "additionalProperties", "properties", "required", "type"},
	}}); encodeErr != nil {
		t.Fatal(encodeErr)
	}
	digest, err := admission.DomainProfileContextDigest(validator, expected)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := stub.Manifest(stub.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	versions, _ := manifest.SupportedContractVersions.Value()
	if encodeErr := setField(&manifest.SupportedContractVersions, slices.Concat(versions, []string{
		"plan-realization-profiles-v1", "backend-realization-preparation-v1",
	})); encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if encodeErr := setField(&manifest.DomainProfileContextDigest, digest); encodeErr != nil {
		t.Fatal(encodeErr)
	}
	scenario, err := sdl.Parse([]byte("name: example\nnodes: {host: {type: compute}}\n"), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.CompileWithOptions(scenario, processor.CompileOptions{ProfileAuthority: &authority})
	if err != nil {
		t.Fatal(err)
	}
	result, err := planning.PlanWithManifest(compiled, manifest, planning.Options{ProfileContext: &expected})
	if err != nil || !result.Plan.Valid() {
		t.Fatalf("profile plan: %v, %v", result.Diagnostics, err)
	}
	return result.Plan, expected
}
