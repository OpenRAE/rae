package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestParticipantViewsRefuseInvalidScopeAtTheirPublicBoundary(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode = "participants.blue.rl", "ep-blue-002"
	operator := startupIdentity("operator")
	initializeParticipantProjectionEpisode(t, owner, operator, participant, episode)
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	request := ParticipantContextRequest{ViewRef: "context:read", EpisodeID: episode}
	scoped := admissionBoundaryIdentity{startupIdentity: operator,
		scopes: []string{operatorScope, "participant-control:" + participant + ":controller", "participant-control:participants.absent:controller"}}
	checkParticipantReadViews(t, service, scoped, participant, request, store.snapshot.Revision)
	checkParticipantReadAuthorization(t, service, operator, participant, request)
	checkParticipantViewNeedsFullStoreReadback(t, owner, store, service, scoped, participant)
	owner.crossing = &crossingFixture{}
	checkParticipantReadAudienceLimits(t, service, operator, participant)
	if store.snapshot.Revision != 13 {
		t.Fatal("an absent or refused participant view changed the snapshot")
	}
}

func TestParticipantViewsRequireAnAdministrativeRoleWithoutCrossing(t *testing.T) {
	owner, _ := emptyOwner(t)
	const participant, episode = "participants.blue.rl", "ep-blue-002"
	operator := startupIdentity("operator")
	initializeParticipantProjectionEpisode(t, owner, operator, participant, episode)
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"role:participant", "participant-control:" + participant + ":controller"} {
		t.Run(scope, func(t *testing.T) {
			actor := admissionBoundaryIdentity{startupIdentity: operator, scopes: []string{scope}}
			checkParticipantReadGrant(t, service, actor, participant, episode)
			actor.scopes = append(actor.scopes, "participant-control:participants.other:controller")
			checkParticipantReadGrant(t, service, actor, participant, episode)
		})
	}
}

func checkParticipantReadGrant(t *testing.T, service ParticipantService, actor Identity, participant, episode string) {
	t.Helper()
	scope := ParticipantViewScope{}
	status, revision, err := service.ReadStatus(t.Context(), actor, participant, scope)
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || status != nil || revision != 0 {
		t.Errorf("status read without an administrative role returned %v at revision %d", err, revision)
	}
	history, revision, err := service.ReadHistory(t.Context(), actor, participant, episode, scope)
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || history != nil || revision != 0 {
		t.Errorf("history read without an administrative role returned %v at revision %d", err, revision)
	}
	view, revision, err := service.ReadContext(t.Context(), actor, participant, ParticipantContextRequest{ViewRef: "context:read"}, scope)
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || view != nil || revision != 0 {
		t.Errorf("context read without an administrative role returned %v at revision %d", err, revision)
	}
}

type unavailableParticipantReadback struct {
	*startupStore

	cause error
	reads int
}

func (s *unavailableParticipantReadback) LoadSnapshotState(ctx context.Context) (provider.SnapshotState, error) {
	s.reads++
	if s.reads > 1 {
		return provider.SnapshotState{}, s.cause
	}
	return s.startupStore.LoadSnapshotState(ctx)
}

func checkParticipantViewNeedsFullStoreReadback(t *testing.T, owner *runtimeOwner, store *startupStore, service ParticipantService,
	operator Identity, participant string) {
	t.Helper()
	outage := errors.New("participant readback unavailable")
	for _, unavailable := range []provider.AtomicStore{
		unavailableEffectsLedger{AtomicStore: store, outage: outage},
		&unavailableParticipantReadback{startupStore: store, cause: outage},
	} {
		owner.store = unavailable
		view, revision, err := service.ReadStatus(t.Context(), operator, participant, ParticipantViewScope{})
		if !errors.Is(err, outage) || view != nil || revision != 0 {
			t.Fatalf("an incomplete operation readback returned a participant status: %v", err)
		}
	}
	owner.store = store
}

func checkParticipantReadViews(t *testing.T, service ParticipantService, operator Identity, participant string,
	request ParticipantContextRequest, currentRevision int64) {
	t.Helper()
	if view, revision, err := service.ReadStatus(t.Context(), operator, "participants.absent", ParticipantViewScope{}); view != nil || err != nil || revision != currentRevision {
		t.Fatalf("an absent participant returned %v at revision %d with %v", view, revision, err)
	}
	if view, revision, err := service.ReadHistory(t.Context(), operator, participant, "", ParticipantViewScope{}); view != nil || err == nil || revision != 0 {
		t.Fatalf("an invalid episode returned a history: %v", err)
	}
	if view, revision, err := service.ReadContext(t.Context(), operator, participant, ParticipantContextRequest{}, ParticipantViewScope{}); view != nil || err == nil || revision != 0 {
		t.Fatalf("an invalid context request returned a view: %v", err)
	}
	request.EpisodeID = "ep-absent"
	if view, revision, err := service.ReadContext(t.Context(), operator, participant, request, ParticipantViewScope{}); view != nil || err != nil || revision != currentRevision {
		t.Fatalf("an absent episode returned a context view at revision %d: %v", revision, err)
	}
	scope := ParticipantViewScope{Evidence: &CrossingEvidence{AudienceScopeRef: "audience:blue"}}
	view, _, err := service.ReadStatus(t.Context(), operator, participant, scope)
	category, _ := fault.CategoryOf(err)
	if category != fault.Conflict || view != nil {
		t.Fatalf("crossing evidence authorized a view without a resolver: %v", err)
	}
}

func checkParticipantReadAuthorization(t *testing.T, service ParticipantService, operator startupIdentity, participant string, request ParticipantContextRequest) {
	t.Helper()
	foreign := admissionBoundaryIdentity{startupIdentity: operator, scopes: []string{"role:foreign"}}
	if view, _, err := service.ReadContext(t.Context(), foreign, participant, request, ParticipantViewScope{}); err == nil || view != nil {
		t.Fatalf("a caller without a read role received context: %v", err)
	}
	if view, _, err := service.ReadHistory(t.Context(), foreign, participant, request.EpisodeID, ParticipantViewScope{}); err == nil || view != nil {
		t.Fatalf("a caller without a read role received history: %v", err)
	}
	if view, _, err := service.ReadStatus(t.Context(), operator, "", ParticipantViewScope{}); err == nil || view != nil {
		t.Fatalf("an invalid participant address received status: %v", err)
	}
}

func checkParticipantReadAudienceLimits(t *testing.T, service ParticipantService, operator startupIdentity, participant string) {
	t.Helper()
	for _, bindings := range [][]ParticipantAudienceBinding{
		make([]ParticipantAudienceBinding, 257),
		{{ParticipantAddress: "participants.foreign", AudienceScopeRef: "audience:other"}},
	} {
		actor := crossingIdentity{operator, bindings}
		view, _, err := service.ReadStatus(t.Context(), actor, participant, ParticipantViewScope{})
		category, _ := fault.CategoryOf(err)
		if category != fault.Authorization || view != nil {
			t.Fatalf("an unbound or unbounded audience received status: %v", err)
		}
	}
}
