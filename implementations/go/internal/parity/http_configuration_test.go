package parity

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/httpapi"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
)

func TestHTTPConfigurationRefusalKeepsRuntimeOwnershipWithTheCaller(t *testing.T) {
	plane := testPlane(t)
	security := httpapi.DefaultSecurity()
	security.MaxPendingMutations = 0
	for _, options := range []httpapi.Options{
		{Profile: profile.ID("unsupported")},
		{Security: &security},
	} {
		if handler, err := httpapi.New(plane, options); err == nil || handler != nil {
			t.Fatal("invalid HTTP configuration was accepted")
		}
		if _, err := control.OwnerInfo(plane); err != nil {
			t.Fatalf("HTTP construction refusal closed the caller's runtime: %v", err)
		}
	}
	t.Setenv("WEB_CONCURRENCY", "2")
	if handler, err := httpapi.New(plane, httpapi.Options{}); err == nil || handler != nil {
		t.Fatal("multiple HTTP worker processes were admitted")
	}
	if handler, err := httpapi.New(nil, httpapi.Options{}); err == nil || handler != nil {
		t.Fatal("HTTP handler accepted an absent runtime")
	}
}

func TestHTTPReturnsUnavailableWhenItsRuntimeHasClosed(t *testing.T) {
	plane := testPlane(t)
	security := httpapi.DefaultSecurity()
	security.BearerTokens = map[string]httpapi.Principal{"reader": {Identity: "operator", TargetName: "stub", Roles: []httpapi.Role{httpapi.Operator}}}
	handler, err := httpapi.New(plane, httpapi.Options{Security: &security})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := handler.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := plane.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/snapshot", nil)
	request.Header.Set("Authorization", "Bearer reader")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 503 || response.Body.String() != "{\"detail\":\"control-plane unavailable\"}" {
		t.Fatalf("closed runtime: status=%d body=%q", response.Code, response.Body.String())
	}
}
