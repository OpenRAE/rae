package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type serviceCrossingSubjects struct {
	crossingFixture

	subjects map[string]admission.Fragment
}

func (f *serviceCrossingSubjects) Resolve(ctx context.Context, intent CrossingIntent, snapshot binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	document, _ := intent.Subject.Document().(map[string]any)
	f.subjects[controlText(document, keySubjectRef)] = intent.Subject
	return f.crossingFixture.Resolve(ctx, intent, snapshot)
}

func (f *serviceCrossingSubjects) ValidationContext(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	value, err := f.crossingFixture.ValidationContext(ctx, snapshot, participant)
	value.KnownSubjects = make([]admission.Fragment, 0, len(f.subjects))
	for _, subject := range f.subjects {
		value.KnownSubjects = append(value.KnownSubjects, subject)
	}
	return value, err
}

func TestParticipantServiceCommitsChangedViewsWithStablePublicIDs(t *testing.T) {
	owner, _ := emptyOwner(t)
	const participant, episode, audience = "participants.blue.rl", "ep-blue-002", "audience:blue"
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	initializeParticipantProjectionEpisode(t, owner, identity, participant, episode)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation")
	policy := crossingFixture{policy: transformationTestPolicy(t, owner)}
	resolver := &serviceCrossingSubjects{crossingFixture: policy, subjects: map[string]admission.Fragment{}}
	owner.crossing = resolver
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	scope := ParticipantViewScope{IdempotencyKey: "original-history", Evidence: &CrossingEvidence{
		AudienceScopeRef: audience, AuthorizationScope: "scope:blue", ProvenanceRefs: []string{"provenance:crossing-review"},
		EvidenceRefs: []string{"evidence:crossing-review"}, RequiredEvidenceRefs: []string{"requirement:crossing-review"},
		ObjectMarkingRefs: []string{"marking:blue"}, LossAndLimitations: []string{"limitation:governed-projection"},
	}}
	checkParticipantHistoryRefresh(t, owner, service, identity, scope, participant, episode)
	checkParticipantContextRefresh(t, service, identity, scope, participant)
	if resolver.calls != 5 || len(resolver.subjects) != 5 {
		t.Fatalf("fresh and replayed views used %d decisions and %d subjects", resolver.calls, len(resolver.subjects))
	}
}

func checkParticipantHistoryRefresh(t *testing.T, owner *runtimeOwner, service ParticipantService, identity Identity,
	scope ParticipantViewScope, participant, episode string) {
	t.Helper()
	first, revision, err := service.ReadHistory(t.Context(), identity, participant, episode, scope)
	if err != nil || first == nil {
		t.Fatalf("read first history: %v", err)
	}
	if replay, source, replayErr := service.ReadHistory(t.Context(), identity, participant, episode, scope); replayErr != nil || source != revision || !sameWire(replay, first) {
		t.Fatalf("replay of first history: %v", replayErr)
	}
	command, err := ParticipantCommand(ParticipantCommandInput{Terminate: &runtimecontract.EpisodeTerminateRequest{ParticipantAddress: participant, TerminalReason: "completed"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, transitionErr := owner.TransitionParticipant(t.Context(), identity, ParticipantTransition{ParticipantAddress: participant, Command: command}); transitionErr != nil {
		t.Fatal(transitionErr)
	}
	if _, _, staleErr := service.ReadHistory(t.Context(), identity, participant, episode, scope); !errors.Is(staleErr, provider.ErrIdempotencyConflict) {
		t.Fatalf("changed history reused its old key: %v", staleErr)
	}
	scope.IdempotencyKey = "fresh-history"
	fresh, _, err := service.ReadHistory(t.Context(), identity, participant, episode, scope)
	if err != nil || fresh == nil || !sameWire(first.ViewId, fresh.ViewId) || sameWire(first.EpisodeHistory, fresh.EpisodeHistory) {
		t.Fatalf("fresh history did not keep its public ID and changed content: %v", err)
	}
}

func checkParticipantContextRefresh(t *testing.T, service ParticipantService, identity Identity, scope ParticipantViewScope, participant string) {
	t.Helper()
	// Both requests use the same episode, which gives them the same public ID.
	status, _, err := service.ReadStatus(t.Context(), identity, participant, ParticipantViewScope{Evidence: scope.Evidence})
	if err != nil || status == nil {
		t.Fatalf("read current status: %v", err)
	}
	raw, _ := status.EpisodeId.Value()
	var episode string
	if decodeErr := json.Unmarshal(raw, &episode); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	scope.IdempotencyKey = "first-context"
	first, _, err := service.ReadContext(t.Context(), identity, participant, ParticipantContextRequest{ViewRef: "context.first", EpisodeID: episode}, scope)
	if err != nil || first == nil {
		t.Fatalf("read first context: %v", err)
	}
	scope.IdempotencyKey = "second-context"
	second, _, err := service.ReadContext(t.Context(), identity, participant, ParticipantContextRequest{ViewRef: "context.second", EpisodeID: episode}, scope)
	if err != nil || second == nil || !sameWire(first.ViewId, second.ViewId) || sameWire(first.ViewRef, second.ViewRef) {
		t.Fatalf("fresh context did not keep its public ID and changed content: %v", err)
	}
}

func TestParticipantServiceProjectsRecordedViews(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode = "participants.blue.rl", "ep-blue-002"
	identity := policyTestIdentity{startupIdentity("operator"), participant, "controller"}
	initializeParticipantProjectionEpisode(t, owner, identity, participant, episode)
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	status, revision, err := service.ReadStatus(t.Context(), identity, participant, ParticipantViewScope{})
	if err != nil || status == nil || revision != store.snapshot.Revision {
		t.Fatalf("read status at revision %d: %v", revision, err)
	}
	if id, _ := status.ViewId.Value(); id != "runtime.participant-view.status."+participant+"."+episode {
		t.Fatalf("view ID = %q", id)
	}
	history, _, err := service.ReadHistory(t.Context(), identity, participant, episode, ParticipantViewScope{})
	if err != nil || history == nil {
		t.Fatalf("read history: %v", err)
	}
	if rows, _ := history.EpisodeHistory.Value(); len(rows) == 0 {
		t.Fatal("history lacks the recorded initialization")
	}
	contextView, _, err := service.ReadContext(t.Context(), identity, participant, ParticipantContextRequest{ViewRef: "view.blue"}, ParticipantViewScope{})
	if err != nil || contextView == nil {
		t.Fatalf("read context: %v", err)
	}
	if ref, _ := contextView.MeaningRef.Value(); ref != "view.blue" {
		t.Fatalf("meaning ref = %q", ref)
	}
	if view, _, err := service.ReadStatus(t.Context(), participantProjectionViewer{}, participant, ParticipantViewScope{}); view != nil {
		t.Fatal("unauthorized read returned a view")
	} else if category, _ := fault.CategoryOf(err); category != fault.Authorization {
		t.Fatalf("unauthorized read: %v", err)
	}
}

type participantViewEvidenceFixture struct {
	serviceCrossingSubjects

	requests []ViewEvidenceRequest
	refuse   bool
}

func (f *participantViewEvidenceFixture) ResolveParticipantViewEvidence(_ context.Context, request ViewEvidenceRequest) (CrossingEvidence, error) {
	f.requests = append(f.requests, request)
	audience := request.AudienceBinding.AudienceScopeRef
	if f.refuse {
		audience = "audience:unrelated"
	}
	return CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:blue",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:blue"},
		LossAndLimitations: []string{"limitation:governed-projection"}}, nil
}

func TestParticipantServiceObtainsEvidenceForTheExactAudience(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode = "participants.blue.rl", "ep-blue-002"
	binding := ParticipantAudienceBinding{participant, "audience:blue"}
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{binding}}
	initializeParticipantProjectionEpisode(t, owner, identity, participant, episode)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation")
	resolver := &participantViewEvidenceFixture{}
	resolver.policy, resolver.subjects = transformationTestPolicy(t, owner), map[string]admission.Fragment{}
	owner.crossing = resolver
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	withMultiple := crossingIdentity{identity.startupIdentity, []ParticipantAudienceBinding{binding, {participant, "audience:reviewer"}}}
	checkParticipantViewAudienceRefusals(t, service, participant, binding, identity, withMultiple)
	if len(resolver.requests) != 0 {
		t.Fatal("an audience mismatch reached the evidence resolver")
	}
	cut := store.snapshot
	view, revision, err := service.ReadStatus(t.Context(), identity, participant, ParticipantViewScope{})
	if err != nil || view == nil || revision != cut.Revision || len(resolver.requests) != 1 {
		t.Fatalf("read with derived audience evidence: %v", err)
	}
	request := resolver.requests[0]
	if request.ParticipantAddress != participant || request.EpisodeID != episode || request.AudienceBinding != binding ||
		request.InteractionKind != "status-projection" || !sameWire(request.Snapshot, cut.Snapshot) {
		t.Fatal("trusted resolver did not receive the exact participant read cut")
	}
	resolver.refuse = true
	if view, _, err := service.ReadStatus(t.Context(), withMultiple, participant, ParticipantViewScope{Audience: &binding}); err == nil || view != nil ||
		len(resolver.requests) != 2 || store.snapshot.Revision != cut.Revision+1 {
		t.Fatalf("a resolver result for a different audience crossed the read boundary: %v", err)
	}
}

func checkParticipantViewAudienceRefusals(t *testing.T, service ParticipantService, participant string, scope ParticipantAudienceBinding,
	identity, ambiguous Identity) {
	t.Helper()
	for _, row := range []struct {
		name     string
		identity Identity
		scope    ParticipantViewScope
	}{
		{"missing audience", startupIdentity("operator"), ParticipantViewScope{}},
		{"ambiguous audience", ambiguous, ParticipantViewScope{}},
		{"wrong participant", identity, ParticipantViewScope{Audience: &ParticipantAudienceBinding{"participants.other", scope.AudienceScopeRef}}},
		{"evidence mismatch", identity, ParticipantViewScope{Audience: &scope, Evidence: &CrossingEvidence{AudienceScopeRef: "audience:reviewer"}}},
	} {
		t.Run(row.name, func(t *testing.T) {
			view, _, err := service.ReadStatus(t.Context(), row.identity, participant, row.scope)
			if category, _ := fault.CategoryOf(err); view != nil || category != fault.Authorization {
				t.Fatalf("read escaped the participant audience: %v", err)
			}
		})
	}
}
