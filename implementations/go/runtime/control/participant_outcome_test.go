package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// The reference file is the ACT-618 Python production of each case.
type outcomeReferenceCase struct {
	Name     string          `json:"name"`
	Scenario json.RawMessage `json:"scenario"`
	Snapshot json.RawMessage `json:"snapshot"`
	Request  struct {
		Participant string   `json:"participant_address"`
		Episode     string   `json:"episode_id"`
		Outcome     string   `json:"outcome_id"`
		Event       string   `json:"event_id"`
		Rule        string   `json:"rule_address"`
		Revision    int64    `json:"expected_revision"`
		Excluded    []string `json:"excluded_observation_refs"`
		Correction  *string  `json:"correction_basis"`
	} `json:"request"`
	Report map[string]any `json:"report"`
	Error  string         `json:"error"`
}

type outcomeReference struct {
	Participant  string                     `json:"participant"`
	Timestamp    string                     `json:"timestamp"`
	Scenario     json.RawMessage            `json:"scenario"`
	Canary       json.RawMessage            `json:"canary_scenario"`
	Cases        []outcomeReferenceCase     `json:"cases"`
	StaleCurrent outcomeReferenceCase       `json:"stale_current"`
	ResetAbsent  outcomeReferenceCase       `json:"reset_absent"`
	Roles        map[string]json.RawMessage `json:"roles"`
	Bindings     map[string]json.RawMessage `json:"declared_rule_bindings"`
	RoleSources  map[string]json.RawMessage `json:"role_sources"`
}

func loadOutcomeReference(t *testing.T) outcomeReference {
	t.Helper()
	raw, err := os.ReadFile("testdata/participant-outcome-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference outcomeReference
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	return reference
}

//nolint:ireturn // The compiled model is public only through its interface.
func outcomeModel(t *testing.T, scenario json.RawMessage) processor.RuntimeModel {
	t.Helper()
	parsed, err := sdl.Parse(scenario, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(parsed, nil)
	if err != nil {
		t.Fatal(err)
	}
	return compiled.Model()
}

func outcomeSnapshot(t *testing.T, raw json.RawMessage) binding.RuntimeSnapshotV1 {
	t.Helper()
	var snapshot binding.RuntimeSnapshotV1
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func (c outcomeReferenceCase) request(snapshotRevision int64) ParticipantOutcomeRequest {
	return ParticipantOutcomeRequest{
		ParticipantAddress: c.Request.Participant, EpisodeID: c.Request.Episode, OutcomeID: c.Request.Outcome,
		EventID: c.Request.Event, RuleAddress: c.Request.Rule, ExpectedRevision: c.Request.Revision,
		ExpectedSnapshotRevision: snapshotRevision, ExcludedObservationRefs: c.Request.Excluded, CorrectionBasis: c.Request.Correction,
	}
}

func outcomeIdentity(participant string) policyTestIdentity {
	return policyTestIdentity{startupIdentity: "operator", participant: participant, controller: "controller:operator"}
}

// outcomeOwner opens a production memory store at revision 1 with the snapshot.
func outcomeOwner(t *testing.T, model processor.RuntimeModel, snapshot binding.RuntimeSnapshotV1, configure ...func(*Options)) *runtimeOwner {
	t.Helper()
	owner := governedProductionTestOwner(t, append([]func(*Options){func(options *Options) {
		options.Participants.OutcomeModel = model
	}}, configure...)...)
	if _, err := owner.store.SaveSnapshot(t.Context(), snapshot, 0); err != nil {
		t.Fatal(err)
	}
	return owner
}

func outcomeHistoryOf(t *testing.T, owner *runtimeOwner) map[string]any {
	t.Helper()
	state, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	document, err := transportObject(state.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	history, _ := document[outcomeHistory].(map[string]any)
	return history
}

func outcomeAuditCount(t *testing.T, owner *runtimeOwner) int {
	t.Helper()
	events, err := owner.store.ReadAudit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range events {
		if event.Action == "record_participant_outcome" {
			count++
		}
	}
	return count
}

// The time-bound fields come from the store clock, not from the reference.
func withoutProductionTime(report map[string]any) map[string]any {
	clone, _ := isolatedSnapshotValue(report).(map[string]any)
	for _, field := range []string{"occurred_at", "recorded_at", "ingested_at"} {
		delete(clone, field)
	}
	return clone
}

func isolatedSnapshotValue(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var clone any
	if json.Unmarshal(raw, &clone) != nil {
		return nil
	}
	return clone
}

func TestParticipantOutcomeProductionMatchesTheReference(t *testing.T) {
	reference := loadOutcomeReference(t)
	for _, item := range reference.Cases {
		t.Run(item.Name, func(t *testing.T) { checkOutcomeReferenceCase(t, reference, item) })
	}
}

func checkOutcomeReferenceCase(t *testing.T, reference outcomeReference, item outcomeReferenceCase) {
	t.Helper()
	scenario := reference.Scenario
	if len(item.Scenario) != 0 {
		scenario = item.Scenario
	}
	owner := outcomeOwner(t, outcomeModel(t, scenario), outcomeSnapshot(t, item.Snapshot))
	before := outcomeHistoryOf(t, owner)
	_, err := owner.RecordParticipantOutcome(t.Context(), outcomeIdentity(item.Request.Participant), item.request(1))
	switch item.Error {
	case "conflict":
		if !errors.Is(err, provider.ErrConflict) || !sameWire(before, outcomeHistoryOf(t, owner)) {
			t.Fatalf("error = %v, want a conflict without a report", err)
		}
		return
	case "invalid":
		if category, _ := fault.CategoryOf(err); category != fault.InvalidInput || strings.Contains(err.Error(), "private-secret") {
			t.Fatalf("error = %v, want invalid input without the private value", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	reports, _ := outcomeHistoryOf(t, owner)[item.Request.Participant].([]any)
	produced, _ := reports[len(reports)-1].(map[string]any)
	if produced["occurred_at"] != "2026-01-02T00:00:00Z" {
		t.Fatalf("report time = %v, want the store clock", produced["occurred_at"])
	}
	if !sameWire(withoutProductionTime(produced), withoutProductionTime(item.Report)) {
		t.Fatalf("report differs from the reference:\n got %s\nwant %s",
			mustMarshal(t, withoutProductionTime(produced)), mustMarshal(t, withoutProductionTime(item.Report)))
	}
}

func TestParticipantOutcomeCommitsOnceAndRetriesTheReceipt(t *testing.T) {
	reference := loadOutcomeReference(t)
	item := reference.Cases[0]
	owner := outcomeOwner(t, outcomeModel(t, reference.Scenario), outcomeSnapshot(t, item.Snapshot))
	identity, request := outcomeIdentity(reference.Participant), item.request(1)
	receipt, err := owner.RecordParticipantOutcome(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	retried, err := owner.RecordParticipantOutcome(t.Context(), identity, request)
	if err != nil || !sameCarrier(receipt, retried) {
		t.Fatalf("retry = %v, want the retained receipt", err)
	}
	reports, _ := outcomeHistoryOf(t, owner)[reference.Participant].([]any)
	if len(reports) != 1 || outcomeAuditCount(t, owner) != 1 {
		t.Fatalf("retry committed %d reports and %d audits, want one", len(reports), outcomeAuditCount(t, owner))
	}
	changed := request
	changed.OutcomeID = "different"
	if _, err = owner.RecordParticipantOutcome(t.Context(), identity, changed); !errors.Is(err, provider.ErrIdempotencyConflict) {
		t.Fatalf("changed retry = %v, want an idempotency conflict", err)
	}
	// A new operation cannot reuse an event identity that a report holds.
	other := request
	other.ExpectedSnapshotRevision = 2
	other.ExpectedRevision = 1
	owner.store = &renamedOutcomeStore{AtomicStore: owner.store}
	if _, err = owner.RecordParticipantOutcome(t.Context(), outcomeIdentity(reference.Participant), other); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("duplicate event identity = %v, want a conflict", err)
	}
	if reports, _ = outcomeHistoryOf(t, owner)[reference.Participant].([]any); len(reports) != 1 {
		t.Fatal("a duplicate event identity was committed")
	}
}

// renamedOutcomeStore hides retained records so a request reaches the event identity check.
type renamedOutcomeStore struct{ provider.AtomicStore }

//nolint:ireturn,nilnil // The double hides the retained record.
func (*renamedOutcomeStore) FindByIdempotency(context.Context, string, *provider.OperationAdmissionContext) (provider.OperationRecord, error) {
	return nil, nil
}

type outcomeForeignTarget struct{ policyTestIdentity }

func (outcomeForeignTarget) TargetRef() string { return "target:other" }

type outcomeAuditor struct{}

func (outcomeAuditor) Authorize(_ context.Context, _ Identity, action, _ string) error {
	if action == participantControlKind {
		return errors.New("auditor cannot write")
	}
	return nil
}

func TestParticipantOutcomeRequiresOperatorTargetAndParticipantAuthority(t *testing.T) {
	reference := loadOutcomeReference(t)
	item := reference.Cases[0]
	bound := outcomeIdentity(reference.Participant)
	for name, setup := range map[string]struct {
		identity  Identity
		authority Authority
	}{
		"none":         {},
		"unbound":      {identity: startupIdentity("unbound")},
		"other-target": {identity: outcomeForeignTarget{bound}},
		"auditor":      {identity: bound, authority: outcomeAuditor{}},
		"other-participant": {identity: policyTestIdentity{startupIdentity: "operator",
			participant: "participant.behavior.other", controller: "controller:operator"}},
	} {
		t.Run(name, func(t *testing.T) {
			owner := outcomeOwner(t, outcomeModel(t, reference.Scenario), outcomeSnapshot(t, item.Snapshot), func(options *Options) {
				if setup.authority != nil {
					options.Authority = setup.authority
				}
			})
			_, err := owner.RecordParticipantOutcome(t.Context(), setup.identity, item.request(1))
			if category, _ := fault.CategoryOf(err); category != fault.Authorization || len(outcomeHistoryOf(t, owner)) != 0 {
				t.Fatalf("error = %v, want an authorization refusal without a report", err)
			}
		})
	}
}

func TestParticipantOutcomeRefusesStaleSnapshotAndInvalidRequests(t *testing.T) {
	reference := loadOutcomeReference(t)
	item := reference.Cases[0]
	owner := outcomeOwner(t, outcomeModel(t, reference.Scenario), outcomeSnapshot(t, item.Snapshot))
	identity := outcomeIdentity(reference.Participant)
	stale := item.request(9)
	if _, err := owner.RecordParticipantOutcome(t.Context(), identity, stale); !errors.Is(err, provider.ErrStaleBaseSnapshot) || len(outcomeHistoryOf(t, owner)) != 0 {
		t.Fatalf("stale snapshot = %v, want a stale snapshot refusal", err)
	}
	unknownRule := item.request(1)
	unknownRule.RuleAddress = "participant.outcome-interpretation-rule.unknown"
	if _, err := owner.RecordParticipantOutcome(t.Context(), identity, unknownRule); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("unknown rule = %v, want a binding conflict", err)
	}
	long := strings.Repeat("a", 257)
	overflow := make([]string, maxOutcomeExclusions+1)
	for index := range overflow {
		overflow[index] = "observation"
	}
	for name, change := range map[string]func(*ParticipantOutcomeRequest){
		"participant": func(request *ParticipantOutcomeRequest) { request.ParticipantAddress = "not an address" },
		"rule":        func(request *ParticipantOutcomeRequest) { request.RuleAddress = "private:unknown" },
		"revision":    func(request *ParticipantOutcomeRequest) { request.ExpectedRevision = -1 },
		"snapshot":    func(request *ParticipantOutcomeRequest) { request.ExpectedSnapshotRevision = -1 },
		"episode":     func(request *ParticipantOutcomeRequest) { request.EpisodeID = long },
		"outcome":     func(request *ParticipantOutcomeRequest) { request.OutcomeID = "" },
		"event":       func(request *ParticipantOutcomeRequest) { request.EventID = long },
		"excluded":    func(request *ParticipantOutcomeRequest) { request.ExcludedObservationRefs = []string{""} },
		"exclusions":  func(request *ParticipantOutcomeRequest) { request.ExcludedObservationRefs = overflow },
		"correction":  func(request *ParticipantOutcomeRequest) { request.CorrectionBasis = new(long) },
	} {
		request := item.request(1)
		change(&request)
		if _, err := owner.RecordParticipantOutcome(t.Context(), identity, request); err == nil {
			t.Fatalf("%s: an invalid request was admitted", name)
		} else if category, _ := fault.CategoryOf(err); category != fault.InvalidInput {
			t.Fatalf("%s: error = %v, want invalid input", name, err)
		}
	}
	if len(outcomeHistoryOf(t, owner)) != 0 || outcomeAuditCount(t, owner) != 0 {
		t.Fatal("a refused request published outcome state")
	}
}

func TestParticipantOutcomeIsTheSameForEachRole(t *testing.T) {
	reference := loadOutcomeReference(t)
	item := reference.Cases[0]
	for role, scenario := range reference.Roles {
		t.Run(role, func(t *testing.T) {
			owner := outcomeOwner(t, outcomeModel(t, scenario), outcomeSnapshot(t, item.Snapshot))
			if _, err := owner.RecordParticipantOutcome(t.Context(), outcomeIdentity(reference.Participant), item.request(1)); err != nil {
				t.Fatal(err)
			}
			reports, _ := outcomeHistoryOf(t, owner)[reference.Participant].([]any)
			report, _ := reports[0].(map[string]any)
			state, err := owner.store.LoadSnapshotState(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			evaluations, _ := state.Snapshot.EvaluationResults.Value()
			orchestrations, _ := state.Snapshot.OrchestrationResults.Value()
			if report["category"] != "task_completion" || report["attainment"] != "attained" || len(evaluations) != 0 || len(orchestrations) != 0 {
				t.Fatalf("role %s produced %v/%v", role, report["category"], report["attainment"])
			}
		})
	}
}

type failingOutcomeStore struct{ provider.AtomicStore }

func (failingOutcomeStore) CommitParticipantTransition(context.Context, provider.Transition) (provider.SnapshotState, error) {
	return provider.SnapshotState{}, errors.New("simulated store failure")
}

func TestParticipantOutcomeFailedCommitPublishesNothing(t *testing.T) {
	reference := loadOutcomeReference(t)
	item := reference.Cases[0]
	owner := outcomeOwner(t, outcomeModel(t, reference.Scenario), outcomeSnapshot(t, item.Snapshot))
	owner.store = failingOutcomeStore{owner.store}
	if _, err := owner.RecordParticipantOutcome(t.Context(), outcomeIdentity(reference.Participant), item.request(1)); err == nil {
		t.Fatal("a failed commit reported success")
	}
	if len(outcomeHistoryOf(t, owner)) != 0 || outcomeAuditCount(t, owner) != 0 {
		t.Fatal("a failed commit published outcome state")
	}
}

func TestParticipantOutcomeRequiresAnApplicableBehaviorSpecification(t *testing.T) {
	reference := loadOutcomeReference(t)
	item := reference.Cases[0]
	for name, scenario := range reference.Bindings {
		t.Run(name, func(t *testing.T) {
			owner := outcomeOwner(t, outcomeModel(t, scenario), outcomeSnapshot(t, item.Snapshot))
			_, err := owner.RecordParticipantOutcome(t.Context(), outcomeIdentity(reference.Participant), item.request(1))
			if !errors.Is(err, provider.ErrConflict) || len(outcomeHistoryOf(t, owner)) != 0 {
				t.Fatalf("error = %v, want a binding conflict", err)
			}
		})
	}
	for name, scenario := range reference.RoleSources {
		t.Run(name, func(t *testing.T) {
			owner := outcomeOwner(t, outcomeModel(t, scenario), outcomeSnapshot(t, item.Snapshot))
			if _, err := owner.RecordParticipantOutcome(t.Context(), outcomeIdentity(reference.Participant), item.request(1)); err != nil {
				t.Fatal(err)
			}
		})
	}
	unavailable := outcomeOwner(t, nil, outcomeSnapshot(t, item.Snapshot))
	_, err := unavailable.RecordParticipantOutcome(t.Context(), outcomeIdentity(reference.Participant), item.request(1))
	if category, _ := fault.CategoryOf(err); category != fault.Conflict {
		t.Fatalf("error = %v, want an unavailable outcome model", err)
	}
}

func TestParticipantOutcomeRefusalsDoNotDiscloseThePrivateCriterion(t *testing.T) {
	reference := loadOutcomeReference(t)
	item := reference.Cases[0]
	owner := outcomeOwner(t, outcomeModel(t, reference.Canary), outcomeSnapshot(t, item.Snapshot))
	identity := outcomeIdentity(reference.Participant)
	if _, err := owner.RecordParticipantOutcome(t.Context(), identity, item.request(1)); err != nil {
		t.Fatal(err)
	}
	_, err := owner.RecordParticipantOutcome(t.Context(), identity, item.request(1))
	status, statusErr := owner.Operation(t.Context(), identity, "missing")
	for _, text := range []string{errorText(err), errorText(statusErr), string(mustMarshal(t, status))} {
		if strings.Contains(text, "private-criterion-canary") {
			t.Fatal("a control response disclosed the private criterion")
		}
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func mustMarshal(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCurrentParticipantOutcomeReportsFreshness(t *testing.T) {
	reference := loadOutcomeReference(t)
	var recorded outcomeReferenceCase
	for _, item := range reference.Cases {
		if item.Name == "stale-predecessor" {
			recorded = item
		}
	}
	for name, want := range map[string]struct {
		snapshot json.RawMessage
		state    string
	}{
		"current": {recorded.Snapshot, "current"},
		"stale":   {reference.StaleCurrent.Snapshot, "stale"},
		"absent":  {reference.ResetAbsent.Snapshot, "absent"},
	} {
		report, state, err := currentParticipantOutcome(outcomeSnapshot(t, want.snapshot), reference.Participant, "local-task")
		if err != nil || state != want.state || (state == "absent") != (report == nil) {
			t.Fatalf("%s: state = %s, %v, want %s", name, state, err, want.state)
		}
	}
}

func TestParticipantOutcomeReplayRejectsTamperedHistory(t *testing.T) {
	reference := loadOutcomeReference(t)
	var recorded, correction outcomeReferenceCase
	for _, item := range reference.Cases {
		switch item.Name {
		case "stale-predecessor":
			recorded = item
		case "correction":
			correction = item
		}
	}
	owner := outcomeOwner(t, outcomeModel(t, reference.Scenario), outcomeSnapshot(t, recorded.Snapshot))
	if err := requireOutcomeHistory(outcomeSnapshot(t, recorded.Snapshot)); err != nil {
		t.Fatalf("the reference history did not replay: %v", err)
	}
	for name, tamper := range map[string]func(report map[string]any, document map[string]any){
		"attainment": func(report, _ map[string]any) { report["attainment"] = "not_attained" },
		"evidence":   func(report, _ map[string]any) { report[keyEvidenceRefs] = []any{} },
		"cut-length": func(report, _ map[string]any) { report["behavior_history_length"] = 99 },
		"cut-digest": func(report, _ map[string]any) {
			report["behavior_history_digest"] = "sha256:" + strings.Repeat("0", 64)
		},
		"rule-digest": func(report, _ map[string]any) { report["rule_digest"] = "sha256:" + strings.Repeat("0", 64) },
		"revision":    func(report, _ map[string]any) { report["revision"] = 2 },
		"observation": func(report, _ map[string]any) { report["observation_refs"] = []any{} },
		"participant": func(report, document map[string]any) {
			document[outcomeHistory] = map[string]any{"participant.behavior.other": []any{report}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			tampered := editSnapshot(t, outcomeSnapshot(t, recorded.Snapshot), func(document map[string]any) {
				histories, _ := document[outcomeHistory].(map[string]any)
				reports, _ := histories[reference.Participant].([]any)
				report, _ := reports[0].(map[string]any)
				tamper(report, document)
			})
			if err := requireOutcomeHistory(tampered); err == nil {
				t.Fatal("a tampered report replayed")
			}
			// A write on top of the tampered history commits nothing. The store
			// may refuse the tampered snapshot first.
			writer := governedProductionTestOwner(t, func(options *Options) { options.Participants.OutcomeModel = owner.participantModel })
			if _, err := writer.store.SaveSnapshot(t.Context(), tampered, 0); err != nil {
				return
			}
			before := outcomeHistoryOf(t, writer)
			if _, err := writer.RecordParticipantOutcome(t.Context(), outcomeIdentity(reference.Participant), correction.request(1)); err == nil ||
				!sameWire(before, outcomeHistoryOf(t, writer)) {
				t.Fatalf("a write on a tampered history = %v", err)
			}
		})
	}
}

func TestParticipantOutcomeRetrySurvivesRestart(t *testing.T) {
	reference := loadOutcomeReference(t)
	item := reference.Cases[0]
	model := outcomeModel(t, reference.Scenario)
	target, _ := episodeTarget(t, true)
	directory := t.TempDir()
	withModel := func(options *Options) { options.Participants.OutcomeModel = model }
	first, release, err := durableEpisodeOwner(t, target, directory, withModel)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = first.store.SaveSnapshot(t.Context(), outcomeSnapshot(t, item.Snapshot), 0); err != nil {
		t.Fatal(err)
	}
	identity, request := outcomeIdentity(reference.Participant), item.request(1)
	receipt, err := first.RecordParticipantOutcome(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	release()
	restarted, release, err := durableEpisodeOwner(t, target, directory, withModel)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	retried, err := restarted.RecordParticipantOutcome(t.Context(), identity, request)
	reports, _ := outcomeHistoryOf(t, restarted)[reference.Participant].([]any)
	if err != nil || !sameCarrier(receipt, retried) || len(reports) != 1 {
		t.Fatalf("retry after restart = %v with %d reports, want the retained receipt", err, len(reports))
	}
}

// TestParticipantViewsDoNotDiscloseOutcomeReports ports the ACT-618 view
// case: participant status, history and context views do not carry the
// private criterion, the outcome identity or the report identity.
func TestParticipantViewsDoNotDiscloseOutcomeReports(t *testing.T) {
	reference := loadOutcomeReference(t)
	item := reference.Cases[0]
	owner := outcomeOwner(t, outcomeModel(t, reference.Canary), outcomeSnapshot(t, item.Snapshot))
	identity := outcomeIdentity(reference.Participant)
	request := item.request(1)
	if _, err := owner.RecordParticipantOutcome(t.Context(), identity, request); err != nil {
		t.Fatal(err)
	}
	if reports, _ := outcomeHistoryOf(t, owner)[reference.Participant].([]any); len(reports) != 1 {
		t.Fatal("the outcome report was not recorded")
	}
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	status, _, err := service.ReadStatus(t.Context(), identity, reference.Participant, ParticipantViewScope{IdempotencyKey: "outcome-status"})
	if err != nil || status == nil {
		t.Fatalf("status view = %v", err)
	}
	history, _, err := service.ReadHistory(t.Context(), identity, reference.Participant, request.EpisodeID, ParticipantViewScope{IdempotencyKey: "outcome-history"})
	if err != nil || history == nil {
		t.Fatalf("history view = %v", err)
	}
	contextView, _, err := service.ReadContext(t.Context(), identity, reference.Participant, ParticipantContextRequest{ViewRef: "view:outcome-context"},
		ParticipantViewScope{IdempotencyKey: "outcome-context"})
	if err != nil || contextView == nil {
		t.Fatalf("context view = %v", err)
	}
	for _, view := range [][]byte{mustMarshal(t, status), mustMarshal(t, history), mustMarshal(t, contextView)} {
		for _, private := range []string{"private-criterion-canary", request.OutcomeID, request.EventID} {
			if strings.Contains(string(view), private) {
				t.Fatalf("a participant view disclosed %q", private)
			}
		}
	}
}
