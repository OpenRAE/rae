package control

// SummaryResources counts retained resources by domain, status, and type.
type SummaryResources struct {
	Total          int            `json:"total"`
	ByDomain       map[string]int `json:"by_domain"`
	ByStatus       map[string]int `json:"by_status"`
	ByResourceType map[string]int `json:"by_resource_type"`
}

// SummaryOperation describes one retained operation without its payload.
type SummaryOperation struct {
	OperationID      string   `json:"operation_id"`
	Domain           string   `json:"domain"`
	State            string   `json:"state"`
	SubmittedAt      string   `json:"submitted_at"`
	UpdatedAt        string   `json:"updated_at"`
	ChangedAddresses []string `json:"changed_addresses"`
	DiagnosticCount  int      `json:"diagnostic_count"`
	DiagnosticCodes  []string `json:"diagnostic_codes"`
}

// SummaryOperations counts operations and retains their recent summaries.
type SummaryOperations struct {
	Total   int                `json:"total"`
	ByState map[string]int     `json:"by_state"`
	Recent  []SummaryOperation `json:"recent"`
}

// SummaryAuditEvent contains the redacted fields of one retained audit event.
type SummaryAuditEvent struct {
	Timestamp   string  `json:"timestamp"`
	Action      string  `json:"action"`
	Identity    string  `json:"identity"`
	Allowed     bool    `json:"allowed"`
	Target      string  `json:"target"`
	OperationID *string `json:"operation_id"`
	Reason      *string `json:"reason"`
}

// SummaryAudit counts audit decisions and retains recent events.
type SummaryAudit struct {
	Total   int                 `json:"total"`
	Allowed int                 `json:"allowed"`
	Denied  int                 `json:"denied"`
	Recent  []SummaryAuditEvent `json:"recent"`
}

// ApparatusSummary projects one committed runtime state and its operation history.
type ApparatusSummary struct {
	Target          string            `json:"target"`
	Resources       SummaryResources  `json:"resources"`
	RuntimeSurfaces map[string]int    `json:"runtime_surfaces"`
	Operations      SummaryOperations `json:"operations"`
	Audit           SummaryAudit      `json:"audit"`
}
