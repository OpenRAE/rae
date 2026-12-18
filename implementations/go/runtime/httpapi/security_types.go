package httpapi

// Role identifies a host-assigned administrative HTTP role.
type Role string

// Administrative roles retain the existing HTTP authorization policy.
const (
	Backend  Role = "backend"
	Operator Role = "operator"
	Auditor  Role = "auditor"
)

// SubjectBinding binds a subject to one participant address.
type SubjectBinding struct {
	ParticipantAddress string
	SubjectRef         string
}

// Principal contains authority supplied by the host rather than the request.
type Principal struct {
	Identity         string
	Roles            []Role
	TargetName       string
	ControlSubjects  []SubjectBinding
	AudienceSubjects []SubjectBinding
}

// Security configures credentials, proxy trust, and request admission limits.
type Security struct {
	RequireVerifiedIdentity   bool
	TrustProxyIdentityHeaders bool
	VerifiedHeader            string
	IdentityHeader            string
	MaxRequestBytes           int64
	MaxPendingMutations       int
	MaxPendingRejectionAudits int
	TrustedIdentities         map[string]Principal
	BearerTokens              map[string]Principal
}
