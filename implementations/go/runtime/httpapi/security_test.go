package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSecurityCopiesAuthorityAndNeverFallsBackFromBadBearer(t *testing.T) {
	config := DefaultSecurity()
	config.TrustProxyIdentityHeaders = true
	config.TrustedIdentities = map[string]Principal{"proxy": {Identity: "actor", TargetName: "stub", Roles: []Role{Operator}}}
	config.BearerTokens = map[string]Principal{"tökén": {Identity: "worker", TargetName: "stub", Roles: []Role{Backend}}}
	secured, err := freezeSecurity(config)
	if err != nil {
		t.Fatal(err)
	}
	config.TrustedIdentities["proxy"].Roles[0] = Auditor
	for _, row := range []struct {
		token, actor string
		status       int
	}{{"Bearer tökén", "worker", 200}, {"Bearer bad", "", 401}, {"", "actor", 200}} {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/snapshot", nil)
		request.Header.Set("Authorization", row.token)
		request.Header.Set(config.IdentityHeader, "proxy")
		request.Header.Set(config.VerifiedHeader, "true")
		principal, status, _ := secured.authenticate(request, "stub", false, false)
		if status != row.status || principal.Identity != row.actor {
			t.Fatalf("authentication returned %q, %d", principal.Identity, status)
		}
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/snapshot", nil)
	request.Header.Set("Authorization", "Bearer tökén")
	if _, status, _ := secured.authenticate(request, "other", true, false); status != 403 {
		t.Fatalf("cross-target status=%d", status)
	}
	if _, status, _ := secured.authenticate(request, "stub", false, true); status != 403 {
		t.Fatalf("backend resolution status=%d", status)
	}
}

func TestSecurityRefusesAmbiguousHeadersAndOverscopedPrincipals(t *testing.T) {
	for _, change := range []func(*Security){
		func(s *Security) { s.IdentityHeader = s.VerifiedHeader }, func(s *Security) { s.VerifiedHeader = "Authorization" },
		func(s *Security) { s.IdentityHeader = "bad\nheader" }, func(s *Security) { s.MaxRequestBytes = 0 },
		func(s *Security) { s.BearerTokens = map[string]Principal{" token ": {Identity: "actor"}} },
		func(s *Security) {
			s.BearerTokens = map[string]Principal{"token": {Identity: "actor", Roles: []Role{"wrong"}}}
		},
	} {
		config := DefaultSecurity()
		change(&config)
		if _, err := freezeSecurity(config); err == nil {
			t.Fatal("unsafe configured authority was admitted")
		}
	}
}
