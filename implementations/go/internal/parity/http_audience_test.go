package parity

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/httpapi"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type unavailableViewEvidence struct{ requests atomic.Int32 }

func (*unavailableViewEvidence) Resolve(context.Context, control.CrossingIntent, binding.RuntimeSnapshotV1) (control.CrossingResolution, error) {
	return control.CrossingResolution{}, fault.New(fault.InvalidInput, "unused-policy-resolution", nil)
}
func (*unavailableViewEvidence) ValidationContext(context.Context, binding.RuntimeSnapshotV1, string) (control.CrossingValidation, error) {
	return control.CrossingValidation{}, nil
}
func (r *unavailableViewEvidence) ResolveParticipantViewEvidence(_ context.Context, request control.ViewEvidenceRequest) (control.CrossingEvidence, error) {
	if request.ParticipantAddress != "participants.blue.rl" || request.AudienceBinding.AudienceScopeRef != "audience:blue" {
		return control.CrossingEvidence{}, fault.New(fault.Authorization, "wrong-test-audience", nil)
	}
	r.requests.Add(1)
	return control.CrossingEvidence{}, fault.New(fault.EvidenceIntegrity, "evidence-unavailable", nil)
}

func TestHTTPGovernedReadsCarryTheHostAudienceToNativeAdmission(t *testing.T) {
	resolver := &unavailableViewEvidence{}
	fixture, err := openParticipantFixtureWithCrossing(t.Context(), store.NewMemory(), resolver)
	if err != nil {
		t.Fatal(err)
	}
	if description, describeErr := control.OwnerInfo(fixture.plane); describeErr != nil || !description.ParticipantViewsGoverned {
		t.Fatalf("governed owner facts: %+v, %v", description, describeErr)
	}
	security := httpapi.DefaultSecurity()
	security.BearerTokens = map[string]httpapi.Principal{"reader": {Identity: "operator", TargetName: "stub", Roles: []httpapi.Role{httpapi.Operator},
		ControlSubjects:  []httpapi.SubjectBinding{{ParticipantAddress: "participants.blue.rl", SubjectRef: "controller"}},
		AudienceSubjects: []httpapi.SubjectBinding{{ParticipantAddress: "participants.blue.rl", SubjectRef: "audience:blue"}}}}
	security.BearerTokens["ambiguous"] = httpapi.Principal{Identity: "operator", TargetName: "stub", Roles: []httpapi.Role{httpapi.Operator}, AudienceSubjects: []httpapi.SubjectBinding{{ParticipantAddress: "participants.blue.rl", SubjectRef: "audience:blue"}, {ParticipantAddress: "participants.blue.rl", SubjectRef: "audience:reviewer"}}}
	handler, err := httpapi.New(fixture.plane, httpapi.Options{Security: &security})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := handler.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	call := func(method, path, body string) int {
		request := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer reader")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response.Code
	}
	if status := call("POST", "/participants/participants.blue.rl/episodes/initialize", `{"episode_id":"audience-http"}`); status != 200 {
		t.Fatalf("initialize=%d", status)
	}
	if status := call("GET", "/participants/participants.blue.rl/status", ""); status != 409 || resolver.requests.Load() != 1 {
		t.Fatalf("host audience did not reach native evidence admission: status=%d calls=%d", status, resolver.requests.Load())
	}
	if status := call("GET", "/participants/participants.other.rl/status", ""); status != 403 || resolver.requests.Load() != 1 {
		t.Fatalf("foreign participant escaped audience binding: %d calls=%d", status, resolver.requests.Load())
	}
	request := httptest.NewRequestWithContext(t.Context(), "GET", "/participants/participants.blue.rl/status", nil)
	request.Header.Set("Authorization", "Bearer ambiguous")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 409 || resolver.requests.Load() != 1 {
		t.Fatalf("ambiguous audience: status=%d calls=%d", response.Code, resolver.requests.Load())
	}
}
