package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"

	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/httpapi"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

//nolint:ireturn // Boundary tests exercise the sealed runtime protocol.
func testPlane(t *testing.T) control.ControlPlane {
	t.Helper()
	fixture, err := openParticipantFixture(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := fixture.plane.Close(); err != nil {
			t.Error(err)
		}
	})
	return fixture.plane
}

type failedHTTPAudit struct{ provider.AtomicStore }

func (s failedHTTPAudit) AppendAudit(context.Context, provider.AuditEvent) error {
	return fault.New(fault.Operational, "audit-unavailable", errors.New("private storage detail"))
}

func TestHTTPAuditFailureKeepsThePrimaryRefusalAndRedactsUnexpectedReadFailure(t *testing.T) {
	fixture, err := openParticipantFixtureWithStore(t.Context(), failedHTTPAudit{store.NewMemory()})
	if err != nil {
		t.Fatal(err)
	}
	security := httpapi.DefaultSecurity()
	security.BearerTokens = map[string]httpapi.Principal{"reader": {Identity: "operator", TargetName: "stub", Roles: []httpapi.Role{httpapi.Operator}}}
	handler, err := httpapi.New(fixture.plane, httpapi.Options{Security: &security})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := handler.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	for _, row := range []struct {
		token  string
		status int
	}{{"invalid", 401}, {"reader", 500}} {
		request := httptest.NewRequestWithContext(t.Context(), "GET", "/snapshot", nil)
		request.Header.Set("Authorization", "Bearer "+row.token)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != row.status || strings.Contains(response.Body.String(), "private storage") || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("audit failure: status=%d body=%s", response.Code, response.Body.String())
		}
	}
}
func TestHandlerAdmissionOrderNoStoreAndSealedMethodInventory(t *testing.T) {
	security := httpapi.DefaultSecurity()
	security.MaxRequestBytes = 128
	security.BearerTokens = map[string]httpapi.Principal{"operator": {Identity: "operator", TargetName: "stub", Roles: []httpapi.Role{httpapi.Operator}}}
	handler, err := httpapi.New(testPlane(t), httpapi.Options{Security: &security})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := handler.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, row := range []struct {
		method, path, body, token string
		status                    int
	}{
		{"GET", "/health/live", "", "", 200}, {"HEAD", "/health/live", "", "", 405},
		{"POST", "/operations/provisioning", "{", "", 401},
		{"POST", "/operations/provisioning", "{", "operator", 422},
		{"POST", "/operations/provisioning", strings.Repeat("x", 129), "", 413},
		{"POST", "/operations/provisioning", `{"operations":[],"realization_authority":[]}`, "operator", 200},
		{"GET", "/snapshot", "", "operator", 200}, {"GET", "/not-found", "", "", 404},
	} {
		request := httptest.NewRequestWithContext(t.Context(), row.method, row.path, strings.NewReader(row.body))
		if row.token != "" {
			request.Header.Set("Authorization", "Bearer "+row.token)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != row.status || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: %d %s", row.method, row.path, response.Code, response.Body.String())
		}
	}
}

func TestHTTPValidationFailureRetainsRedactedAudit(t *testing.T) {
	ledger := store.NewMemory()
	fixture, err := openParticipantFixtureWithStore(t.Context(), ledger)
	if err != nil {
		t.Fatal(err)
	}
	security := httpapi.DefaultSecurity()
	security.BearerTokens = map[string]httpapi.Principal{"operator": {Identity: "operator", TargetName: "stub", Roles: []httpapi.Role{httpapi.Operator}}}
	handler, err := httpapi.New(fixture.plane, httpapi.Options{Security: &security})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if checkErr := handler.Close(); checkErr != nil {
			t.Error(checkErr)
		}
	})
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/operations/provisioning", strings.NewReader(`{"private-value":"do not record"}`))
	request.Header.Set("Authorization", "Bearer operator")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 422 {
		t.Fatalf("status=%d", response.Code)
	}
	events, err := ledger.ReadAudit(t.Context())
	if err != nil || len(events) != 1 || events[0].Action != "http-request-validation-failed" || events[0].Reason != "request-validation-failed" || events[0].Allowed {
		t.Fatalf("redacted validation audit=%+v, %v", events, err)
	}
}

func TestHTTPPlannerRefusalRetainsItsAdmissionAudit(t *testing.T) {
	body := capturedNonemptyProvisioningPlan(t)
	ledger := store.NewMemory()
	fixture, err := openParticipantFixtureWithStore(t.Context(), ledger)
	if err != nil {
		t.Fatal(err)
	}
	security := httpapi.DefaultSecurity()
	security.BearerTokens = map[string]httpapi.Principal{"reader": {Identity: "operator", TargetName: "stub", Roles: []httpapi.Role{httpapi.Operator}}}
	handler, err := httpapi.New(fixture.plane, httpapi.Options{Security: &security})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := handler.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	request := httptest.NewRequestWithContext(t.Context(), "POST", "/operations/provisioning", bytes.NewReader(body))
	request.Header.Set("Authorization", "Bearer reader")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	events, err := ledger.ReadAudit(t.Context())
	if response.Code != 403 || err != nil || len(events) != 1 || events[0].Action != "submit_provisioning" || events[0].Reason != "planner-authorization-mismatch" || events[0].Allowed {
		t.Fatalf("planner refusal: status=%d events=%+v error=%v", response.Code, events, err)
	}
}

func capturedNonemptyProvisioningPlan(t *testing.T) []byte {
	t.Helper()
	cases, err := sharedTestCases()
	if err != nil {
		t.Fatal(err)
	}
	var body []byte
	for _, c := range cases {
		if c.Key() != "http POST /operations/provisioning" {
			continue
		}
		var input participantHTTPRequest
		if json.Unmarshal(c.Files["request.json"], &input) != nil {
			continue
		}
		raw, bodyErr := input.requestBody(c.Files)
		if bodyErr != nil {
			t.Fatal(bodyErr)
		}
		var plan struct {
			Operations []json.RawMessage `json:"operations"`
		}
		if json.Unmarshal(raw, &plan) == nil && len(plan.Operations) > 0 {
			body = raw
			break
		}
	}
	if len(body) == 0 {
		t.Fatal("missing captured nonempty provisioning input")
	}
	return body
}

func TestHTTPRedirectsTrailingSlashWithoutCleaningOtherPaths(t *testing.T) {
	handler, err := httpapi.New(testPlane(t), httpapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := handler.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, row := range []struct {
		path     string
		status   int
		location string
	}{
		{"/health/live/?query=retained", 307, "/health/live?query=retained"},
		{"/operations/arbitrary/", 307, "/operations/arbitrary"},
		{"/health/live/?", 307, "/health/live?"},
		{"/health/live/?next=https%3A%2F%2Fattacker.example&next=second", 307, "/health/live?next=https%3A%2F%2Fattacker.example&next=second"},
		{"//attacker.example/health/live/", 404, ""},
		{"/health//live", 404, ""}, {"/health/../health/live", 404, ""},
	} {
		response := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, row.path, nil)
		request.Host = "attacker.example"
		request.SetPathValue("operation_id", "caller-value")
		request.Header.Set("Forwarded", "proto=https;host=forged.example")
		request.Header.Set("X-Forwarded-Proto", "https")
		request.Header.Set("X-Forwarded-Host", "forged.example")
		handler.ServeHTTP(response, request)
		if request.PathValue("operation_id") != "caller-value" {
			t.Fatal("redirect probe mutated the original request path values")
		}
		if response.Code != row.status || response.Header().Get("Location") != row.location || response.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%q: status=%d location=%q", row.path, response.Code, response.Header().Get("Location"))
		}
	}
}

type heldAdmissionAudit struct {
	provider.AtomicStore

	started, release chan struct{}
}

func (s *heldAdmissionAudit) AppendAudit(ctx context.Context, event provider.AuditEvent) error {
	close(s.started)
	select {
	case <-s.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return s.AtomicStore.AppendAudit(ctx, event)
}

func TestHTTPAdmissionDenialRetainsAuditBeforeItsResponse(t *testing.T) {
	ledger := &heldAdmissionAudit{AtomicStore: store.NewMemory(), started: make(chan struct{}), release: make(chan struct{})}
	fixture, err := openParticipantFixtureWithStore(t.Context(), ledger)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := httpapi.New(fixture.plane, httpapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	release := func() { once.Do(func() { close(ledger.release) }) }
	t.Cleanup(func() {
		release()
		if checkErr := handler.Close(); checkErr != nil {
			t.Error(checkErr)
		}
	})
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/snapshot", nil)
	request.Header.Set("Authorization", "Bearer unknown")
	response := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { handler.ServeHTTP(response, request); close(done) }()
	select {
	case <-ledger.started:
	case <-time.After(time.Second):
		t.Fatal("denial did not attempt its audit")
	}
	select {
	case <-done:
		t.Fatal("denial returned before its admitted audit settled")
	case <-time.After(25 * time.Millisecond):
	}
	release()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("settled audit did not release its response")
	}
	if response.Code != 401 {
		t.Fatalf("denial status=%d", response.Code)
	}
	events, err := ledger.ReadAudit(t.Context())
	if err != nil || len(events) != 1 || events[0].Allowed {
		t.Fatalf("denial audit not retained: %v", err)
	}
}
