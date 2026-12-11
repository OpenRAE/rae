package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

type deliveryWitnessPolicy struct {
	*directedCrossingFixture

	ingress  governedTestPolicy
	subjects []admission.Fragment
}

func (p *deliveryWitnessPolicy) Resolve(ctx context.Context, intent CrossingIntent, snapshot binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	if intent.Direction == ingressDirection {
		p.subjects = append(p.subjects, intent.Subject)
		return p.ingress.Resolve(ctx, intent, snapshot)
	}
	return p.directedCrossingFixture.Resolve(ctx, intent, snapshot)
}

func (p *deliveryWitnessPolicy) ValidationContext(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	witness, err := p.directedCrossingFixture.ValidationContext(ctx, snapshot, participant)
	witness.KnownSubjects = append(witness.KnownSubjects, p.subjects...)
	witness.KnownAuthorityBasisRefs = append(witness.KnownAuthorityBasisRefs, p.ingress.authority...)
	return witness, err
}

type deliveryWitnessBackend struct {
	backend.ParticipantRuntime

	calls                   int
	actionInstance, episode string
}

func (b *deliveryWitnessBackend) AdmitAction(ctx context.Context, request runtimecontract.ParticipantActionRequest,
	snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	b.calls++
	input, err := runtimecontract.ParticipantActionInputFor(request)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	episodes, _ := snapshot.ParticipantEpisodeResults.Value()
	episode := episodes[input.ParticipantAddress]
	b.episode, _ = episode.EpisodeId.Value()
	b.actionInstance = input.ActionInstanceID
	return b.ParticipantRuntime.AdmitAction(ctx, request, snapshot)
}

// The test caller sequences the delivery and its governed tool action.
// The runtime owns both records and independently admits the child action.
func TestRuntimeDirectedDeliveryToolActionSurvivesInterruptedCaller(t *testing.T) {
	owner, store, plan := participantDeliveryPlannerFixture(t)
	base := policyTestIdentity{startupIdentity("operator"), directedParticipant, "controller:red"}
	actor := admissionBoundaryIdentity{startupIdentity: base.startupIdentity, scopes: base.AuthorizationScopes(),
		audiences: []ParticipantAudienceBinding{{directedParticipant, directedAudience}}}
	world := submitDirectedWorldFixture(t, owner, store, plan, actor)
	application, _, delivery := installScheduledDeliveryFixture(t, owner, store, plan, actor, world)
	deliveryCrossing, ok := owner.crossing.(*directedCrossingFixture)
	if !ok {
		t.Fatal("directed delivery did not install its crossing policy")
	}
	policy := &deliveryWitnessPolicy{directedCrossingFixture: deliveryCrossing,
		ingress: governedTestPolicy{policy: deliveryCrossing.policy, actionGate: policyDeny}}
	owner.crossing = policy
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_ingress_admission",
		"participant_transformation", "participant_directed_inject_delivery")
	owner.participantModel = compiledParticipantFixture(t, "compiled-participant-reference-2.json", "participant_behavior_runtime_carries_act607_authority_scope_metadata")
	component := &deliveryWitnessBackend{ParticipantRuntime: owner.target.components.Participant}
	owner.target.components.Participant = component

	receipt, err := owner.DeliverParticipantInject(t.Context(), actor, application)
	deliveryID, _ := receipt.OperationId.Value()
	if err != nil || deliveryID == "" || delivery.calls != 1 {
		t.Fatalf("directed delivery was not committed: %v", err)
	}
	witness := deliveryActionWitness{plane: owner, actor: actor, deliveryID: deliveryID, action: governedActionFixture(t, owner.validator)}
	denied, err := witness.invoke(t.Context(), "denied", nil)
	if err != nil || component.calls != 0 {
		t.Fatalf("delivery conferred tool dispatch authority: %v", err)
	}
	checkDeliveryToolState(t, owner, actor, denied, stateFailed)

	policy.ingress.actionGate = policyPermit
	settled := checkInterruptedDeliveryTool(t, witness)
	episode, _ := application.EpisodeId.Value()
	if component.actionInstance != "delivery-tool:"+deliveryID+":permitted" || component.episode != episode {
		t.Fatal("the backend action did not bind the delivery and its episode")
	}
	snapshot, records, audit := store.snapshot, len(store.records), len(store.events)
	replay, err := witness.invoke(t.Context(), "permitted", nil)
	if err != nil || !sameWire(replay, settled) || component.calls != 1 || delivery.calls != 1 {
		t.Fatalf("delivery invocation repeated its settled child or scheduled delivery: %v", err)
	}
	if !sameWire(store.snapshot, snapshot) || len(store.records) != records || len(store.events) != audit {
		t.Fatal("delivery invocation retry changed the committed state or evidence")
	}
}

type deliveryActionWitness struct {
	plane      ControlPlane
	actor      Identity
	deliveryID string
	action     runtimecontract.ParticipantActionRequest
}

func (w deliveryActionWitness) invoke(ctx context.Context, attempt string, settled func(binding.OperationReceiptV1)) (binding.OperationReceiptV1, error) {
	content, err := w.plane.InjectDelivery(ctx, w.actor, w.deliveryID)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if content == nil {
		return binding.OperationReceiptV1{}, errors.New("directed delivery is unavailable")
	}
	input, err := runtimecontract.ParticipantActionInputFor(w.action)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	participant, _ := content.ParticipantAddress.Value()
	if participant != input.ParticipantAddress {
		return binding.OperationReceiptV1{}, errors.New("tool does not belong to the delivered participant")
	}
	child := "delivery-tool:" + w.deliveryID + ":" + attempt
	input.ActionInstanceID = child
	action, err := runtimecontract.BindParticipantAction(input)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	command, err := GovernedParticipantActionCommand(action, CrossingEvidence{
		AudienceScopeRef: directedAudience, AuthorizationScope: "scope:briefing",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:briefing"},
		LossAndLimitations: []string{"limitation:bounded-disclosure"},
	})
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	receipt, err := w.plane.Submit(ctx, w.actor, Request{Command: command, IdempotencyKey: child})
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if settled != nil {
		settled(receipt)
	}
	if err := ctx.Err(); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return receipt, nil
}

func checkInterruptedDeliveryTool(t *testing.T, witness deliveryActionWitness) binding.OperationReceiptV1 {
	t.Helper()
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	var settled binding.OperationReceiptV1
	result, err := witness.invoke(ctx, "permitted", func(receipt binding.OperationReceiptV1) {
		settled = receipt
		interrupt()
	})
	if !errors.Is(err, context.Canceled) || result.OperationId.Present() {
		t.Fatalf("the interrupted caller received a result: %v", err)
	}
	checkDeliveryToolState(t, witness.plane, witness.actor, settled, stateSucceeded)
	return settled
}

func checkDeliveryToolState(t *testing.T, plane ControlPlane, actor Identity, receipt binding.OperationReceiptV1, want string) {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	status, err := plane.Operation(t.Context(), actor, id)
	state, _ := status.State.Value()
	if err != nil || string(state) != want {
		t.Fatalf("delivery tool operation %q is %q, want %q: %v", id, state, want, err)
	}
}
