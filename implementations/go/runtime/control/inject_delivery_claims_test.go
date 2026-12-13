package control

import (
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeLogicalInjectDeliveryIsDeliveredOnce(t *testing.T) {
	owner, store, plan := plannerRuntimeConfigured(t, directedDeliverySource(t), func(manifest *binding.BackendManifestV2, components *Components, _ *planning.Options) {
		configureDirectedDeliveryPlanner(t, manifest, components)
	})
	actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{directedParticipant, directedAudience}}}
	world := submitDirectedWorldFixture(t, owner, store, plan, actor)
	application, _, resolver := installScheduledDeliveryFixture(t, owner, store, plan, actor, world)
	first, err := owner.DeliverParticipantInject(t.Context(), actor, application)
	if err != nil {
		t.Fatal(err)
	}
	if replay, replayErr := owner.DeliverParticipantInject(t.Context(), actor, application); replayErr != nil || !sameCarrier(replay, first) {
		t.Fatalf("an exact retry did not return the retained delivery: %v", replayErr)
	}
	again := application
	if err = setField(&again.RequestKey, "directed-briefing-again"); err != nil {
		t.Fatal(err)
	}
	if err = setField(&again.ExpectedSnapshotRevision, store.snapshot.Revision); err != nil {
		t.Fatal(err)
	}
	records, revision, calls := len(store.records), store.snapshot.Revision, resolver.calls
	component, _ := owner.target.components.Operations.(*releaseProviderFixture)
	if _, err = owner.DeliverParticipantInject(t.Context(), actor, again); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("a new request key repeated the logical delivery: %v", err)
	}
	if len(store.records) != records || store.snapshot.Revision != revision || resolver.calls != calls || component == nil || component.starts != 1 {
		t.Fatal("a refused repeat changed the store, resolved content or refired the world")
	}
}

func TestInjectDeliveryClaimKeysEachWorldAndControlOnce(t *testing.T) {
	world := map[string]any{"contract_id": "inject-occurrence-v1", "artifact_id": "world-occurrence-1", "digest": "sha256:" + strings.Repeat("1", 64)}
	other := map[string]any{"contract_id": "inject-occurrence-v1", "artifact_id": "world-occurrence-2", "digest": "sha256:" + strings.Repeat("2", 64)}
	control := func(event string) map[string]any {
		return map[string]any{"event_id": event, "occurrence_revision": 1, "digest": "sha256:" + strings.Repeat("3", 64)}
	}
	claim := func(occurrence map[string]any, address string, applied map[string]any) deliveryClaim {
		t.Helper()
		var application binding.ParticipantInjectApplicationV1
		if err := encodeTo(map[string]any{"delivery_address": address, "control": applied}, &application); err != nil {
			t.Fatal(err)
		}
		var reference binding.InjectOccurrenceCorrelationV1
		if err := encodeTo(map[string]any{"occurrence": occurrence}, &reference); err != nil {
			t.Fatal(err)
		}
		key, err := deliveryClaimOf(application, reference)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	retained := claim(world, directedAddress, control("control-1"))
	for _, row := range []struct {
		name      string
		candidate deliveryClaim
		conflicts bool
	}{
		{"same world, delivery and control", claim(world, directedAddress, control("control-1")), true},
		{"same control through the same delivery", claim(other, directedAddress, control("control-1")), true},
		{"next control application", claim(world, directedAddress, control("control-2")), false},
		{"same control through another delivery", claim(other, "participant.other.inject-delivery.result", control("control-1")), false},
		{"disclosure of the same world", claim(world, directedAddress, nil), false},
	} {
		t.Run(row.name, func(t *testing.T) {
			if conflicts := row.candidate.conflicts(retained); conflicts != row.conflicts {
				t.Fatalf("claim conflict = %t, want %t", conflicts, row.conflicts)
			}
		})
	}
	if disclosure := claim(world, directedAddress, nil); !disclosure.conflicts(claim(world, directedAddress, nil)) {
		t.Fatal("a repeated disclosure did not conflict")
	}
}
