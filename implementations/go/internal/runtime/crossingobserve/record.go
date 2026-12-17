package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

const recordParticipant = "participants.agent"
const recordEpisode = "episode:one"
const recordAudience = "audience:one"

// The fixed apparatus is synthetic and local. Its support disclosures remain
// those of the native stub; no production backend conformance is inferred.
type recordIdentity struct{}

func (recordIdentity) ActorRef() string  { return "operator" }
func (recordIdentity) ScopeRef() string  { return "role:operator" }
func (recordIdentity) TargetRef() string { return "target:stub" }
func (recordIdentity) AuthorizationScopes() []string {
	return []string{"role:operator", "participant-control:" + recordParticipant + ":controller:one"}
}
func (recordIdentity) ParticipantAudienceSubjects() []control.ParticipantAudienceBinding {
	return []control.ParticipantAudienceBinding{{ParticipantAddress: recordParticipant, AudienceScopeRef: recordAudience}}
}

type recordAuthority struct{}

func (recordAuthority) Authorize(ctx context.Context, _ control.Identity, _, _ string) error {
	return ctx.Err()
}

func recordClock() time.Time { return time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC) }

type recordPolicy struct {
	policy   admission.Fragment
	subjects []admission.Fragment
	intents  []intentWire
	deny     bool
}

func (p *recordPolicy) Resolve(ctx context.Context, intent control.CrossingIntent, _ binding.RuntimeSnapshotV1) (control.CrossingResolution, error) {
	p.subjects = append(p.subjects, intent.Subject)
	p.intents = append(p.intents, intentWire{ParticipantAddress: intent.ParticipantAddress, EpisodeID: intent.EpisodeID, AudienceScopeRef: intent.AudienceScopeRef, ControllerRef: intent.ControllerRef})
	gate := termPermit
	if p.deny {
		gate = termDeny
	}
	return control.CrossingResolution{Policy: p.policy, ReasonCode: "synthetic-status-policy", RequiredSupportLevel: "exact", Gates: control.CrossingGates{ParticipantAuthority: gate, ActionAdmission: termNotApplicable, Visibility: termPermit, MarkingAuthorization: termPermit, Declassification: termNotApplicable, TransformationValidity: termNotApplicable}}, ctx.Err()
}
func (p *recordPolicy) ValidationContext(ctx context.Context, _ binding.RuntimeSnapshotV1, _ string) (control.CrossingValidation, error) {
	return control.CrossingValidation{Policies: []admission.Fragment{p.policy}, KnownSubjects: p.subjects, KnownEvidenceRefs: []string{termCrossingEvidence, termCrossingRequirement}, KnownAuthorityBasisRefs: []string{"runtime.authority:participant-projection"}}, ctx.Err()
}
func (*recordPolicy) ResolveParticipantViewEvidence(ctx context.Context, _ control.ViewEvidenceRequest) (control.CrossingEvidence, error) {
	return control.CrossingEvidence{AudienceScopeRef: recordAudience, AuthorizationScope: "scope:one", ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{termCrossingEvidence}, RequiredEvidenceRefs: []string{termCrossingRequirement}, ObjectMarkingRefs: []string{"marking:one"}, LossAndLimitations: []string{"synthetic-local-apparatus"}}, ctx.Err()
}

type recordingStore struct {
	provider.AtomicStore

	commits []commitWire
}

func recordWires(records map[string]provider.OperationRecord) map[string]json.RawMessage {
	wires := map[string]json.RawMessage{}
	for id, record := range records {
		wires[id] = record.JSON()
	}
	return wires
}

func recordedObservations(ctx context.Context) (map[string]observation, error) {
	cases := map[string]observation{}
	for _, denied := range []bool{false, true} {
		o, err := recordStatus(ctx, denied)
		if err != nil {
			return nil, err
		}
		id := "native-status-unsupported"
		if denied {
			id = "native-status-denied"
		}
		cases[id] = o
	}
	return cases, nil
}

func recordStatus(ctx context.Context, denied bool) (observation, error) {
	//nolint:contextcheck // control.New has no context argument; each native operation below receives ctx.
	app, err := openRecordingRuntime(denied)
	if err != nil {
		return observation{}, err
	}
	defer func() { _ = app.plane.Close() }()
	plane, ledger, resolver := app.plane, app.ledger, app.resolver
	command, err := control.ParticipantCommand(control.ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: recordParticipant, EpisodeID: new(recordEpisode)}})
	if err != nil {
		return observation{}, err
	}
	if _, err = plane.TransitionParticipant(ctx, recordIdentity{}, control.ParticipantTransition{ParticipantAddress: recordParticipant, Command: command}); err != nil {
		return observation{}, err
	}
	ledger.commits = nil
	o, err := recordBaseline(ctx, ledger)
	if err != nil {
		return observation{}, err
	}
	service, err := control.ParticipantServiceFor(plane, nil)
	if err != nil {
		return observation{}, err
	}
	view, _, readErr := service.ReadStatus(ctx, recordIdentity{}, recordParticipant, control.ParticipantViewScope{IdempotencyKey: "status-recording"})
	if readErr == nil || view != nil || len(resolver.intents) != 1 {
		return observation{}, errors.New("synthetic native status did not reach its expected refusal cut")
	}
	o.ErrorType = new("native-crossing-refusal")
	o.Intents = resolver.intents
	if denied {
		o.InputClass = "forbidden"
	}
	context, err := recordContext(resolver)
	if err != nil {
		return observation{}, err
	}
	o.Context = context
	after, err := ledger.LoadSnapshotState(ctx)
	if err != nil {
		return observation{}, err
	}
	o.After, err = json.Marshal(after.Snapshot)
	if err != nil {
		return observation{}, err
	}
	o.AfterRevision = after.Revision
	records, err := ledger.LoadRecords(ctx)
	if err != nil {
		return observation{}, err
	}
	o.RecordsAfter = recordWires(records)
	o.Audit, err = ledger.ReadAudit(ctx)
	o.Commits = ledger.commits
	return o, err
}
func recordContext(p *recordPolicy) (crossingContext, error) {
	c := crossingContext{Evidence: []string{termCrossingEvidence, termCrossingRequirement}, Authority: []string{"runtime.authority:participant-projection"}}
	for _, subject := range p.subjects {
		raw, err := json.Marshal(subject.Document())
		if err != nil {
			return c, err
		}
		c.Subjects = append(c.Subjects, raw)
	}
	raw, err := json.Marshal(p.policy.Document())
	c.Policies = [][]byte{raw}
	return c, err
}

func (s *recordingStore) CommitParticipantTransition(ctx context.Context, c provider.Transition) (provider.SnapshotState, error) {
	before, err := s.ReadAudit(ctx)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	state, err := s.AtomicStore.CommitParticipantTransition(ctx, c)
	if err != nil {
		return state, err
	}
	audit, err := s.ReadAudit(ctx)
	if err != nil {
		return state, err
	}
	records, err := s.LoadRecords(ctx)
	if err != nil {
		return state, err
	}
	actual, err := json.Marshal(state.Snapshot)
	if err != nil {
		return state, err
	}
	expected, err := json.Marshal(c.Snapshot)
	if err != nil {
		return state, err
	}
	s.commits = append(s.commits, commitWire{Snapshot: actual, ExpectedSnapshot: expected, Record: c.Record.JSON(), ExpectedRecord: c.Record.JSON(), Audit: audit, ExpectedAudit: c.Audit, AuditBefore: before, ExpectedRevision: c.ExpectedRevision, Revision: state.Revision, Records: recordWires(records)})
	return state, nil
}

type recordApp struct {
	plane    control.ControlPlane
	ledger   *recordingStore
	resolver *recordPolicy
}

func openRecordingRuntime(denied bool) (recordApp, error) {
	manifest, err := stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true, WithParticipantRuntime: true})
	if err != nil {
		return recordApp{}, err
	}
	provisioner, err := stub.NewProvisioner()
	if err != nil {
		return recordApp{}, err
	}
	participant, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: recordClock})
	if err != nil {
		return recordApp{}, err
	}
	orchestrator, err := stub.NewOrchestrator()
	if err != nil {
		return recordApp{}, err
	}
	evaluator, err := stub.NewEvaluator()
	if err != nil {
		return recordApp{}, err
	}
	target, err := control.NewTarget(manifest, control.Components{Provisioner: provisioner, Orchestrator: orchestrator, Evaluator: evaluator, Participant: participant})
	if err != nil {
		return recordApp{}, err
	}
	ledger := &recordingStore{AtomicStore: store.NewMemory()}
	validator, err := admission.New()
	if err != nil {
		return recordApp{}, err
	}
	policy, err := admission.AdmitFragment(validator, admission.CrossingPolicy, map[string]any{"policy_id": "policy:one", "policy_revision": "1", "policy_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "policy_decision_ref": "policy-decision:one", "decision_cut_ref": "cut:old", "effective_order": json.Number("1"), "valid_from_order": json.Number("1"), "valid_until_order": json.Number("50")}, snapshotLimits())
	if err != nil {
		return recordApp{}, err
	}
	resolver := &recordPolicy{policy: policy, deny: denied}
	plane, err := control.New(target, control.Options{Store: ledger, Profile: profile.P0, Authority: recordAuthority{}, Clock: recordClock, EnforceFinalSinkFlowControl: new(false), CrossingPolicy: resolver})
	if err != nil {
		return recordApp{}, err
	}
	return recordApp{plane, ledger, resolver}, nil
}
