package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type deliveryTestResolver struct{}

func (deliveryTestResolver) ResolveDelivery(context.Context, admission.Fragment, binding.ParticipantInjectApplicationV1,
	binding.InjectOccurrenceCorrelationV1, binding.RuntimeSnapshotV1) (InjectResolution, error) {
	return InjectResolution{}, invalidCommand()
}

func TestRuntimeInjectDeliveryPinsInstalledCut(t *testing.T) {
	raw, err := os.ReadFile("../../../../contracts/fixtures/sdl/participant-inject-delivery-v1/valid/participant-directed.yaml")
	if err != nil {
		t.Fatal(err)
	}
	scenario, err := sdl.Parse(raw, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	configured, err := NewInjectDeliveryBinding(compiled.Model(), deliveryTestResolver{})
	if err != nil {
		t.Fatal(err)
	}
	owner, store := emptyOwner(t)
	installed, ok := configured.(*injectDeliveryInstallation)
	if !ok {
		t.Fatal("constructor returned an unexpected binding")
	}
	owner.delivery = installed
	const participant = "participant.behavior.red-agent"
	const deliveryAddress = "participant.behavior-specification.red-briefing.inject-delivery.briefing"
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, "audience.participant.red-agent"}}}
	deliveries, _ := compiled.Document()["participant_inject_deliveries"].(map[string]any)
	row, _ := deliveries[deliveryAddress].(map[string]any)
	pin, err := commitmentOf(row["spec"])
	if err != nil {
		t.Fatal(err)
	}
	var application binding.ParticipantInjectApplicationV1
	if encodeErr := encodeTo(map[string]any{
		"schema_version": "participant-inject-application/v1", "request_key": "delivery-cut",
		"world_operation_id": "world-operation", "delivery_address": deliveryAddress, "delivery_digest": pin,
		"participant_address": participant, "episode_id": "ep-001", "expected_snapshot_revision": store.snapshot.Revision,
	}, &application); encodeErr != nil {
		t.Fatal(encodeErr)
	}
	spec, err := owner.authorizedDeliverySpec(identity, application)
	if err != nil {
		t.Fatal(err)
	}
	if updateErr := setField(&store.snapshot.Snapshot.ParticipantEpisodeResults, map[string]any{
		participant: map[string]any{"episode_id": "ep-001", "status": "running"},
	}); updateErr != nil {
		t.Fatal(updateErr)
	}
	setDeliveryFixtureClock(t, installed, &store.snapshot.Snapshot, 5)
	if err := owner.checkDeliveryCut(store.snapshot, application, spec); err != nil {
		t.Fatalf("compiled delivery window refused tick 5: %v", err)
	}
	setDeliveryFixtureClock(t, installed, &store.snapshot.Snapshot, 7)
	if err := owner.checkDeliveryCut(store.snapshot, application, spec); err == nil {
		t.Fatal("compiled delivery window admitted tick 7")
	}
	if err := setField(&application.DeliveryDigest, digest.SHA256([]byte("different specification"))); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.authorizedDeliverySpec(identity, application); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("different compiled delivery specification was accepted: %v", err)
	}
}

func setDeliveryFixtureClock(t *testing.T, installed *injectDeliveryInstallation, snapshot *binding.RuntimeSnapshotV1, tick int) {
	t.Helper()
	clock := installed.model.View().TimeModel.Clocks[0]
	coordinate := map[string]any{"segment": 0, "tick": tick, "microstep": 0}
	if err := setField(&snapshot.TimeModelState, map[string]any{
		"schema_version": "time-runtime-state/v1", "declaration_digest": compiledDeliveryTimeDigest(t, installed.declaration),
		"clocks": map[string]any{clock.Address: map[string]any{"clock_address": clock.Address,
			"time_domain_address": clock.TimeDomainAddress, "authority_kind": clock.AuthorityKind, "authority_ref": clock.AuthorityRef,
			"progression_policy_address": nil, "state": "running", "sequence": 0, "coordinate": coordinate,
			"history": []any{map[string]any{"sequence": 0, "kind": "initialize", "previous": nil, "resulting": coordinate, "resulting_state": "running"}},
		}},
	}); err != nil {
		t.Fatal(err)
	}
}

func compiledDeliveryTimeDigest(t *testing.T, declarationValue *binding.TimeModelV1) string {
	t.Helper()
	declaration, err := json.Marshal(declarationValue)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := canonjson.Sorted(declaration, true)
	if err != nil {
		t.Fatal(err)
	}
	return digest.SHA256(canonical)
}
