package trial

import (
	"maps"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

func TestTrialMixedAssignmentsRequireExactCoordinateAndPinnedProfile(t *testing.T) {
	fixture := mixedCompilerReferences(t)[1]
	for _, test := range []struct {
		name, code string
		mutate     func(*testing.T, *Request)
	}{
		{name: "non-profile carrier", code: "mixed-profile-invalid", mutate: func(t *testing.T, request *Request) {
			t.Helper()
			keys := slices.Sorted(maps.Keys(request.MixedProfiles))
			request.MixedProfiles[keys[0]] = validation.Value{}
		}},
		{name: "different coordinate with unchanged assignment count", code: "realization-assignment-incomplete", mutate: func(t *testing.T, request *Request) {
			t.Helper()
			keys := slices.Sorted(maps.Keys(request.RealizationAssignments))
			request.RealizationAssignments[`{"replicate_id":"replicate-000999"}`] = request.RealizationAssignments[keys[0]]
			delete(request.RealizationAssignments, keys[0])
		}},
		{name: "different revision of the same selected profile", code: "realization-assignment-profile-mismatch", mutate: changeAssignedProfileRevision},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := mixedCompilerRequest(t, fixture)
			test.mutate(t, &request)
			result, err := CompileContext(t.Context(), request)
			if err != nil || result.Plan != nil || len(result.Diagnostics) != 1 ||
				result.Diagnostics[0].Code != "trial-compiler."+test.code {
				t.Fatalf("mixed trial authority was insufficiently checked: %v, %v", result.Diagnostics, err)
			}
		})
	}
}

func changeAssignedProfileRevision(t *testing.T, request *Request) {
	t.Helper()
	key := slices.Sorted(maps.Keys(request.RealizationAssignments))[0]
	raw, err := encoded(request.RealizationAssignments[key].Document())
	if err != nil {
		t.Fatal(err)
	}
	var assignment map[string]any
	if err = decode(raw, &assignment); err != nil {
		t.Fatal(err)
	}
	ref, ok := assignment["profile_ref"].(map[string]any)
	if !ok {
		t.Fatal("fixture is missing a profile reference")
	}
	ref["ref_version"] = "different-revision"
	owner, err := trialOwner()
	if err != nil {
		t.Fatal(err)
	}
	fragment, err := admission.AdmitFragment(owner, admission.AdmittedMixedCompositionBinding, assignment, trialIngress())
	if err != nil {
		t.Fatalf("substituted reference must be portable before authority validation: %v", err)
	}
	request.RealizationAssignments[key] = fragment
}
