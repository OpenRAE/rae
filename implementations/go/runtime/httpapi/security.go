package httpapi

import (
	"crypto/subtle"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

// DefaultSecurity denies authentication until the host configures credentials.
func DefaultSecurity() Security {
	return Security{RequireVerifiedIdentity: true, VerifiedHeader: "x-raes-client-verified", IdentityHeader: "x-raes-client-identity", MaxRequestBytes: 1_000_000, MaxPendingMutations: 32, MaxPendingRejectionAudits: 8, TrustedIdentities: map[string]Principal{}, BearerTokens: map[string]Principal{}}
}

func invalidConfig() error { return fault.New(fault.InvalidInput, "http-configuration-invalid", nil) }

func freezeSecurity(config Security) (Security, error) {
	if !headerName(config.VerifiedHeader) || !headerName(config.IdentityHeader) || strings.EqualFold(config.VerifiedHeader, config.IdentityHeader) || strings.EqualFold(config.VerifiedHeader, "Authorization") || strings.EqualFold(config.IdentityHeader, "Authorization") || config.MaxRequestBytes <= 0 || config.MaxPendingMutations <= 0 || config.MaxPendingRejectionAudits <= 0 {
		return Security{}, invalidConfig()
	}
	var err error
	config.TrustedIdentities, err = copyPrincipals(config.TrustedIdentities)
	if err == nil {
		config.BearerTokens, err = copyPrincipals(config.BearerTokens)
	}
	if err != nil {
		return Security{}, err
	}
	return config, nil
}

func headerName(name string) bool {
	if name == "" {
		return false
	}
	for _, char := range name {
		if (char < '0' || char > '9') && (char < 'A' || char > 'Z') && (char < 'a' || char > 'z') && !strings.ContainsRune("!#$%&'*+-.^_`|~", char) {
			return false
		}
	}
	return true
}

func copyPrincipals(principals map[string]Principal) (map[string]Principal, error) {
	copied := make(map[string]Principal, len(principals))
	for key, principal := range principals {
		if key == "" || key != strings.TrimSpace(key) || !utf8.ValidString(key) || strings.TrimSpace(principal.Identity) == "" || !contextString(principal.Identity) || principal.TargetName != "" && strings.TrimSpace(principal.TargetName) == "" {
			return nil, invalidConfig()
		}
		var err error
		principal, err = copyPrincipal(principal)
		if err != nil {
			return nil, err
		}

		copied[key] = principal
	}
	return copied, nil
}

func copyPrincipal(principal Principal) (Principal, error) {
	principal.Roles = slices.Clone(principal.Roles)
	principal.ControlSubjects = slices.Clone(principal.ControlSubjects)
	principal.AudienceSubjects = slices.Clone(principal.AudienceSubjects)
	for _, role := range principal.Roles {
		if role != Backend && role != Operator && role != Auditor {
			return Principal{}, invalidConfig()
		}
	}
	if !validSubjectBindings(principal.ControlSubjects) || !validSubjectBindings(principal.AudienceSubjects) {
		return Principal{}, invalidConfig()
	}

	scopes := principalScopes(principal)
	if len(scopes) > 64 {
		return Principal{}, invalidConfig()
	}
	for _, scope := range scopes {
		if !contextString(scope) {
			return Principal{}, invalidConfig()
		}
	}
	return principal, nil
}

func validSubjectBindings(bindings []SubjectBinding) bool {
	for _, binding := range bindings {
		if binding.ParticipantAddress == "" || strings.Contains(binding.ParticipantAddress, ":") || binding.SubjectRef == "" {
			return false
		}
	}
	return true
}

func contextString(value string) bool {
	return value != "" && utf8.ValidString(value) && utf8.RuneCountInString(value) <= 256
}

func principalScopes(principal Principal) []string {
	scopes := make([]string, 0, len(principal.Roles)+len(principal.ControlSubjects)+len(principal.AudienceSubjects))
	for _, role := range principal.Roles {
		scopes = append(scopes, "role:"+string(role))
	}
	for _, binding := range principal.ControlSubjects {
		scopes = append(scopes, "participant-control:"+binding.ParticipantAddress+":"+binding.SubjectRef)
	}
	for _, binding := range principal.AudienceSubjects {
		scopes = append(scopes, "participant-audience:"+binding.ParticipantAddress+":"+binding.SubjectRef)
	}
	if len(scopes) == 0 {
		scopes = append(scopes, "process:trusted-embedder")
	}
	slices.Sort(scopes)
	return slices.Compact(scopes)
}

func (s Security) authenticate(request *http.Request, target string, read, resolution bool) (Principal, int, string) {
	principal, status, reason := s.credentialPrincipal(request)
	if status != http.StatusOK {
		return principal, status, reason
	}

	if principal.TargetName != target {
		return principal, http.StatusForbidden, "identity is not authorized for this target"
	}
	allowed := slices.Contains(principal.Roles, Operator) || !resolution && (slices.Contains(principal.Roles, Backend) || read && slices.Contains(principal.Roles, Auditor))
	if !allowed {
		return principal, http.StatusForbidden, forbiddenDetail
	}
	return principal, http.StatusOK, ""
}

func (s Security) credentialPrincipal(request *http.Request) (Principal, int, string) {
	var principal Principal
	var found bool
	authorization := request.Header.Get("Authorization")
	if len(authorization) >= 7 && strings.EqualFold(authorization[:7], "bearer ") {
		token := []byte(strings.TrimSpace(authorization[7:]))
		principal, found = s.bearerPrincipal(token)
		if !found {
			return Principal{}, http.StatusUnauthorized, "invalid bearer token"
		}
	}
	if found {
		return principal, http.StatusOK, ""
	}
	return s.proxyPrincipal(request)
}

func (s Security) proxyPrincipal(request *http.Request) (Principal, int, string) {
	var principal Principal
	var found bool
	if !s.TrustProxyIdentityHeaders {
		return Principal{}, http.StatusUnauthorized, "trusted proxy identity headers are not enabled"
	}
	if s.RequireVerifiedIdentity && !strings.EqualFold(request.Header.Get(s.VerifiedHeader), "true") {
		return Principal{}, http.StatusUnauthorized, "verified client identity required"
	}
	principal, found = s.TrustedIdentities[request.Header.Get(s.IdentityHeader)]
	if !found {
		return Principal{}, http.StatusUnauthorized, "unknown client identity"
	}
	return principal, http.StatusOK, ""
}

type requestIdentity struct {
	principal Principal
	scopes    []string
}

func (id requestIdentity) ActorRef() string  { return id.principal.Identity }
func (id requestIdentity) TargetRef() string { return "target:" + id.principal.TargetName }
func (id requestIdentity) ScopeRef() string {
	if len(id.scopes) == 0 {
		return ""
	}
	return id.scopes[0]
}
func (id requestIdentity) AuthorizationScopes() []string { return slices.Clone(id.scopes) }

func (id requestIdentity) ParticipantAudienceSubjects() []control.ParticipantAudienceBinding {
	bindings := make([]control.ParticipantAudienceBinding, len(id.principal.AudienceSubjects))
	for i, binding := range id.principal.AudienceSubjects {
		bindings[i] = control.ParticipantAudienceBinding{ParticipantAddress: binding.ParticipantAddress, AudienceScopeRef: binding.SubjectRef}
	}
	return bindings
}

func (s Security) bearerPrincipal(token []byte) (Principal, bool) {
	var principal Principal
	found := false
	for candidate, value := range s.BearerTokens {
		if subtle.ConstantTimeCompare([]byte(candidate), token) == 1 {
			principal, found = value, true
		}
	}
	return principal, found
}
