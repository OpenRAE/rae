package conformance

// ClaimScope binds a finite claim to the recorded carriers, subject and evidence boundary.
type ClaimScope struct{ Left, Right, Subject, Boundary string }

// ModularOwnerObservation is an independent readback from the owner of one effect receipt.
type ModularOwnerObservation struct {
	EffectID, ReceiptRef, Disposition string
	EvidenceRefs                      []string
}

// ModularControlEvidence records runner measurements for one selected modular obligation.
type ModularControlEvidence struct {
	Obligation                                                   string
	SelectedObligations, ClaimedEffectKinds, ExcludedEffectKinds []string
	ArtifactDigests                                              map[string]string
	Support                                                      []map[string]any
	ExpectedCalls, ActualCalls                                   map[string]int
	OwnerOutcomes                                                map[string]string
	OwnerObservations                                            []ModularOwnerObservation
	Reopened                                                     bool
	ExactReplays                                                 int
	ReplayedAfterReopen                                          bool
	RefusalCauses                                                []string
}

// ParticipantPolicyAssumptions discloses the finite policy case's observation and execution assumptions.
type ParticipantPolicyAssumptions struct {
	OrderModel             string `json:"order_model"`
	SchedulerClass         string `json:"scheduler_class"`
	EnvironmentClass       string `json:"environment_class"`
	Nondeterminism         string `json:"nondeterminism"`
	TerminationAndProgress string `json:"termination_and_progress"`
	Timing                 string `json:"timing"`
	Probability            string `json:"probability"`
	PartialOrder           string `json:"partial_order"`
}

// ParticipantPolicyBinding binds a policy case to its participant, audience and exact policy cut.
type ParticipantPolicyBinding struct {
	Obligation                  string                       `json:"obligation"`
	Claim                       Claim                        `json:"claim"`
	ParticipantRef              string                       `json:"participant_ref"`
	AudienceRef                 string                       `json:"audience_ref"`
	MemoryScope                 string                       `json:"memory_scope"`
	PolicyID                    string                       `json:"policy_id"`
	PolicyRevision              string                       `json:"policy_revision"`
	PolicyDecisionRef           string                       `json:"policy_decision_ref"`
	DecisionCutRef              string                       `json:"decision_cut_ref"`
	Assumptions                 ParticipantPolicyAssumptions `json:"assumptions"`
	DeclassificationScheduleRef *string                      `json:"declassification_schedule_ref"`
	CounterexampleRef           *string                      `json:"counterexample_ref"`
}

// MixedComponentCoordinate identifies one installed component and its declared realization envelope.
type MixedComponentCoordinate struct {
	ComponentID         string  `json:"component_id"`
	TargetName          string  `json:"target_name"`
	BackendName         string  `json:"backend_name"`
	BackendVersion      string  `json:"backend_version"`
	ManifestDigest      string  `json:"manifest_digest"`
	EnvelopeID          *string `json:"envelope_id"`
	EnvelopeDigest      *string `json:"envelope_digest"`
	ConfigurationDigest *string `json:"configuration_digest"`
}

// MixedServiceCoordinate identifies the pinned implementation of one mixed service role.
type MixedServiceCoordinate struct {
	Role       string `json:"role"`
	ServiceRef string `json:"service_ref"`
	Version    string `json:"version"`
	Digest     string `json:"digest"`
}

// MixedEvidenceRecord attributes one retained stage to its admitted producer and evidence.
type MixedEvidenceRecord struct {
	Position     int      `json:"position"`
	Kind         string   `json:"kind"`
	ProducerRef  string   `json:"producer_ref"`
	Digest       string   `json:"digest"`
	Status       *string  `json:"status"`
	EvidenceRefs []string `json:"evidence_refs"`
}

// MixedBackendCaseBinding records the exact mixed configuration and retained stages that executed.
type MixedBackendCaseBinding struct {
	Subject          string                     `json:"subject"`
	Condition        string                     `json:"condition"`
	ObligationRef    *string                    `json:"obligation_ref"`
	ProfileID        *string                    `json:"profile_id"`
	ProfileRevision  *string                    `json:"profile_revision"`
	ProfileDigest    *string                    `json:"profile_digest"`
	PlanID           *string                    `json:"plan_id"`
	PlanEntryID      *string                    `json:"plan_entry_id"`
	RunID            *string                    `json:"run_id"`
	BindingID        *string                    `json:"binding_id"`
	BindingDigest    *string                    `json:"binding_digest"`
	TimeModelRef     *string                    `json:"time_model_ref"`
	TimeModelDigest  *string                    `json:"time_model_digest"`
	SourceClock      *string                    `json:"source_clock"`
	DestinationClock *string                    `json:"destination_clock"`
	MappingRef       *string                    `json:"mapping_ref"`
	OrderingBasis    *string                    `json:"ordering_basis"`
	TemporalCoupling *string                    `json:"temporal_coupling"`
	MappingLossRef   *string                    `json:"mapping_loss_ref"`
	ExpectedState    *string                    `json:"expected_state"`
	ObservedState    *string                    `json:"observed_state"`
	ControlPolicies  []string                   `json:"control_policies"`
	Components       []MixedComponentCoordinate `json:"components"`
	Services         []MixedServiceCoordinate   `json:"services"`
	Evidence         []MixedEvidenceRecord      `json:"evidence"`
}
