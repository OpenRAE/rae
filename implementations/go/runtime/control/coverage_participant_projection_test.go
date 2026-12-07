package control

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type participantProjectionStore struct {
	*startupStore

	unavailable error
}

func (s participantProjectionStore) LoadSnapshotState(context.Context) (provider.SnapshotState, error) {
	return provider.SnapshotState{}, s.unavailable
}

type participantProjectionViewer struct{ crossingIdentity }

func (participantProjectionViewer) ScopeRef() string { return "role:viewer" }

func TestParticipantDirectedViewRefusesInvalidCutsBeforeResolution(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode, audience = "participants.blue.rl", "ep-blue-002", "audience:blue"
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	crossing := &crossingFixture{}
	owner.crossing = crossing
	evidence := CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:blue"}
	unavailable := errors.New("participant snapshot unavailable")
	before := store.snapshot
	for _, row := range []struct {
		name       string
		identity   Identity
		evidence   *CrossingEvidence
		snapshot   provider.AtomicStore
		category   fault.Category
		underlying error
	}{
		{name: "missing evidence", identity: identity, snapshot: store, category: fault.InvalidInput},
		{name: "audience alone", identity: participantProjectionViewer{identity}, evidence: &evidence, snapshot: store, category: fault.Authorization},
		{name: "store unavailable", identity: identity, evidence: &evidence, snapshot: participantProjectionStore{store, unavailable}, underlying: unavailable},
		{name: "episode missing", identity: identity, evidence: &evidence, snapshot: store, underlying: provider.ErrStaleBaseSnapshot},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner.store = row.snapshot
			defer func() { owner.store = store }()
			result, err := owner.DeliverParticipantDirectedView(t.Context(), row.identity, participant, view, row.evidence, "directed-view")
			checkParticipantProjectionRefusal(t, result, err, row.category, row.underlying)
		})
	}
	if !sameWire(store.snapshot, before) || len(store.records) != 0 || len(store.events) != 0 || crossing.calls != 0 {
		t.Fatal("invalid projection modified the ledger or reached the crossing resolver")
	}
	initializeParticipantProjectionEpisode(t, owner, identity, participant, episode)
	before, records, events := store.snapshot, len(store.records), len(store.events)
	testParticipantProjectionClaims(t, owner, identity, participant, view, evidence)
	if !sameWire(store.snapshot, before) || len(store.records) != records || len(store.events) != events || crossing.calls != 0 {
		t.Fatal("invalid claim modified the ledger or reached the crossing resolver")
	}
}

func initializeParticipantProjectionEpisode(t *testing.T, owner *runtimeOwner, identity Identity, participant, episode string) {
	t.Helper()
	runtime, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = runtime
	command, err := ParticipantCommand(ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{
		ParticipantAddress: participant, EpisodeID: &episode,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.TransitionParticipant(t.Context(), identity, ParticipantTransition{ParticipantAddress: participant, Command: command}); err != nil {
		t.Fatal(err)
	}
}

func checkParticipantProjectionRefusal(t *testing.T, result binding.ParticipantStatusViewV1, err error, category fault.Category, underlying error) {
	t.Helper()
	got, _ := fault.CategoryOf(err)
	if err == nil || result.ViewId.Present() || underlying != nil && !errors.Is(err, underlying) || underlying == nil && got != category {
		t.Fatalf("invalid projection returned a carrier or the wrong error: %v", err)
	}
}

func testParticipantProjectionClaims(t *testing.T, owner *runtimeOwner, identity Identity, participant string,
	view binding.ParticipantStatusViewV1, evidence CrossingEvidence) {
	t.Helper()
	invalid := view
	if err := setField(&invalid.ViewId, ""); err != nil {
		t.Fatal(err)
	}
	result, err := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, invalid, &evidence, "directed-view")
	checkParticipantProjectionRefusal(t, result, err, fault.InvalidInput, nil)
	invalidEvidence := evidence
	invalidEvidence.AuthorizationScope = ""
	result, err = owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, &invalidEvidence, "directed-view")
	checkParticipantProjectionRefusal(t, result, err, fault.InvalidInput, nil)
	result, err = owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, &evidence, strings.Repeat("x", 4096))
	checkParticipantProjectionRefusal(t, result, err, fault.InvalidInput, nil)
}
