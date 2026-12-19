package control

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const directedParticipant = "participant.behavior.red-agent"
const directedAddress = "participant.behavior-specification.red-briefing.inject-delivery.briefing"
const directedAudience = "audience.participant.red-agent"

type directedDeliveryFixture struct {
	content  binding.ParticipantInjectDeliveryV1
	evidence admission.Fragment
	calls    int
}

func (d *directedDeliveryFixture) ResolveDelivery(_ context.Context, _ admission.Fragment, application binding.ParticipantInjectApplicationV1,
	correlation binding.InjectOccurrenceCorrelationV1, _ binding.RuntimeSnapshotV1) (InjectResolution, error) {
	d.calls++
	content := d.content
	if err := setField(&content.Application, application); err != nil {
		return InjectResolution{}, err
	}
	if err := setField(&content.Correlation, correlation); err != nil {
		return InjectResolution{}, err
	}
	key, _ := application.RequestKey.Value()
	return InjectResolution{Content: content, Evidence: d.evidence, Cut: LiveCut{RequestRef: key, EffectiveOrder: 5}}, nil
}

type directedCrossingFixture struct {
	crossingFixture

	required []string
}

func (d *directedCrossingFixture) ValidationContext(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	witness, err := d.crossingFixture.ValidationContext(ctx, snapshot, participant)
	witness.KnownEvidenceRefs = append(witness.KnownEvidenceRefs, d.required...)
	return witness, err
}

// directedDeliverySource gives the directed delivery scenario with a world inject that the operator can release.
func directedDeliverySource(t *testing.T, replacements ...string) string {
	t.Helper()
	source, err := os.ReadFile("../../../../contracts/fixtures/sdl/participant-inject-delivery-v1/valid/participant-directed.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer(append([]string{
		"    environment: [set-exercise-banner]", "    source: {name: operator-notice, version: \"*\"}",
		"    resources: {ram: 1 gib, cpu: 1}", "    resources: {ram: 1 gib, cpu: 1}\n    roles: {operator: {username: operator}}\n    injects: {briefing-inject: operator}",
	}, replacements...)...).Replace(string(source))
}

func TestRuntimeDeliversOnlyTheScheduledInjectResult(t *testing.T) {
	owner, store, plan := plannerRuntimeConfigured(t, directedDeliverySource(t), func(manifest *binding.BackendManifestV2, components *Components, _ *planning.Options) {
		configureDirectedDeliveryPlanner(t, manifest, components)
	})
	actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{directedParticipant, directedAudience}}}
	world := submitDirectedWorldFixture(t, owner, store, plan, actor)
	application, spec, resolver := installScheduledDeliveryFixture(t, owner, store, plan, actor, world)
	checkScheduledDeliveryRefusals(t, owner, store, actor, resolver, application)
	receipt, err := owner.DeliverParticipantInject(t.Context(), actor, application)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	delivered, err := owner.InjectDelivery(t.Context(), actor, id)
	if err != nil || delivered == nil || resolver.calls != 1 {
		t.Fatalf("delivery verification failed for %q: %v", spec.Inject, err)
	}
	if replay, err := owner.DeliverParticipantInject(t.Context(), actor, application); err != nil || !sameCarrier(replay, receipt) || resolver.calls != 1 {
		t.Fatalf("delivery was not replayed from its retained crossing: %v", err)
	}
}

func checkScheduledDeliveryRefusals(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity,
	resolver *directedDeliveryFixture, application binding.ParticipantInjectApplicationV1) {
	t.Helper()
	revision := store.snapshot.Revision
	if _, err := owner.DeliverParticipantInject(t.Context(), startupIdentity("other"), application); err == nil {
		t.Fatal("delivery crossed its declared audience")
	}
	stale := application
	if err := setField(&stale.ExpectedSnapshotRevision, revision-1); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.DeliverParticipantInject(t.Context(), actor, stale); err == nil {
		t.Fatal("delivery used an obsolete participant snapshot")
	}
	foreign := application
	if err := setField(&foreign.WorldOperationId, "another-world-release"); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.DeliverParticipantInject(t.Context(), actor, foreign); err == nil {
		t.Fatal("delivery used a missing world release")
	}
	setDeliveryFixtureClock(t, owner.delivery, &store.snapshot.Snapshot, 7)
	if _, err := owner.DeliverParticipantInject(t.Context(), actor, application); err == nil {
		t.Fatal("delivery continued outside its scheduled time window")
	}
	setDeliveryFixtureClock(t, owner.delivery, &store.snapshot.Snapshot, 5)
	if resolver.calls != 0 || store.snapshot.Revision != revision {
		t.Fatalf("refused deliveries resolved content or changed the snapshot at revision %d", store.snapshot.Revision)
	}
}

func configureDirectedDeliveryPlanner(t *testing.T, manifest *binding.BackendManifestV2, components *Components) {
	t.Helper()
	updated, err := stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true, WithTime: true, WithObservation: true, WithRealizationEnvelope: true})
	if err != nil {
		t.Fatal(err)
	}
	capabilities, _ := updated.Capabilities.Value()
	raw, _ := capabilities.Observation.Value()
	observation, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	observation["capture_offers"] = []any{map[string]any{
		"offer_id": "briefing-evidence", "offer_version": "1.0.0", "output_contract": "experiment-evidence-record-v1",
		"field_selectors": []string{""}, "artifact_roles": []string{"delivery_evidence"}, "media_types": []string{"application/json"},
		"capture_kind": "log", "source_classes": []string{"*"}, "source_refs": []string{"*"},
		"scopes": []string{"*"}, "scope_refs": []string{"web", "nodes.web", "provision.node.web"},
		"channel_kinds": []string{"backend-log"}, "window_kinds": []string{"*"}, "integrity_modes": []string{"*"},
		"sensitivity": "plain", "availability": "available", "fidelity": "complete", "disclosure": "full",
		"export_policy": "not-required", "retention_policy_refs": []string{"study_lifetime"},
	}}
	if err := setField(&capabilities.Observation, observation); err != nil {
		t.Fatal(err)
	}
	if err := setField(&updated.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
	*manifest, components.Time = updated, testTimeRuntime{}
}

func submitDirectedWorldFixture(t *testing.T, owner *runtimeOwner, store *startupStore, plan planning.ExecutionPlan, actor Identity) string {
	t.Helper()
	fixture, command := prepareDirectedReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	receipt, err := owner.SubmitInject(t.Context(), actor, command)
	if err != nil {
		t.Fatal(err)
	}
	checkReleaseReadback(t, owner, store, actor, receipt)
	id, _ := receipt.OperationId.Value()
	return id
}

func prepareDirectedReleaseFixture(t *testing.T, owner *runtimeOwner, plan planning.ExecutionPlan) (*releaseResolverFixture, binding.InjectTriggerRequestV1) {
	t.Helper()
	fixture, command := prepareReleaseFixture(t, owner, plan)
	fixture.tick = 5
	content := map[string]string{"binding": "orchestration.inject-binding.web.briefing-inject", "node": "provision.node.web",
		"instance": "web-1", "revision": "realization-r1"}
	setDirectedSchedule(t, &command, content)
	rows, _ := fixture.outcome["bindings"].([]any)
	row, _ := rows[0].(map[string]any)
	row["binding"] = content
	return fixture, command
}

func setDirectedSchedule(t *testing.T, request *binding.InjectTriggerRequestV1, content map[string]string) {
	t.Helper()
	if err := setField(&request.Inject, "orchestration.inject.briefing-inject"); err != nil {
		t.Fatal(err)
	}
	if err := setField(&request.Bindings, []map[string]string{content}); err != nil {
		t.Fatal(err)
	}
	if err := setField(&request.Placement, map[string]string{"kind": "schedule", "event": "orchestration.event.briefing-event",
		"script": "orchestration.script.briefing-script", "story": "orchestration.story.briefing-story", "slot": "briefing-slot"}); err != nil {
		t.Fatal(err)
	}
}

func installScheduledDeliveryFixture(t *testing.T, owner *runtimeOwner, store *startupStore, plan planning.ExecutionPlan,
	actor Identity, world string) (binding.ParticipantInjectApplicationV1, injectDeliverySpec, *directedDeliveryFixture) {
	t.Helper()
	const episode = "briefing-episode"
	resolver := &directedDeliveryFixture{}
	configured, err := NewInjectDeliveryBinding(plan.Model(), resolver)
	if err != nil {
		t.Fatal(err)
	}
	installed, ok := configured.(*injectDeliveryInstallation)
	if !ok {
		t.Fatal("delivery did not return its native installation")
	}
	owner.delivery = installed
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery")
	initializeDirectedEpisode(t, owner, actor, episode)
	deliveries, _ := plan.Model().Document()["participant_inject_deliveries"].(map[string]any)
	row, _ := deliveries[directedAddress].(map[string]any)
	var spec injectDeliverySpec
	if decodeErr := encodeTo(row, &spec); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	pin, err := commitmentOf(row["spec"])
	if err != nil {
		t.Fatal(err)
	}
	var application binding.ParticipantInjectApplicationV1
	if err := encodeTo(map[string]any{"schema_version": "participant-inject-application/v1", "request_key": "directed-briefing",
		"delivery_address": directedAddress, "delivery_digest": pin, "world_operation_id": world, "participant_address": directedParticipant,
		"episode_id": episode, "expected_snapshot_revision": store.snapshot.Revision}, &application); err != nil {
		t.Fatal(err)
	}
	setDeliveryFixtureClock(t, installed, &store.snapshot.Snapshot, 5)
	fillDirectedCrossingFixture(t, owner, store.snapshot, episode, spec, resolver)
	return application, spec, resolver
}

func initializeDirectedEpisode(t *testing.T, owner *runtimeOwner, actor Identity, episode string) {
	t.Helper()
	component, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	command, err := ParticipantCommand(ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{
		ParticipantAddress: directedParticipant, EpisodeID: &episode,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, transitionErr := owner.TransitionParticipant(t.Context(), actor, ParticipantTransition{ParticipantAddress: directedParticipant, Command: command}); transitionErr != nil {
		t.Fatal(transitionErr)
	}
}

func fillDirectedCrossingFixture(t *testing.T, owner *runtimeOwner, baseline provider.SnapshotState, episode string, spec injectDeliverySpec,
	resolver *directedDeliveryFixture) {
	t.Helper()
	var content map[string]any
	loadInjectFixture(t, "participant-inject-delivery-v1/valid/basic.json", &content)
	content["participant_address"], content["episode_id"] = directedParticipant, episode
	content["source_snapshot_ref"] = "runtime.snapshot.revision." + strconv.FormatInt(baseline.Revision, 10)
	content["visibility_projection_ref"], content["observation_boundary_ref"] = spec.Projection, spec.Observation
	item, _ := content["disclosed_item"].(map[string]any)
	item["artifact_id"] = spec.ResultItem
	if err := encodeTo(content, &resolver.content); err != nil {
		t.Fatal(err)
	}
	required := make([]any, 0, len(spec.Requirements))
	for _, ref := range spec.Requirements {
		required = append(required, ref)
	}
	evidence, err := admission.AdmitFragment(owner.validator, admission.ParticipantCrossingEvidence, map[string]any{
		"audience_scope_ref": directedAudience, "authorization_scope": "scope:briefing", "required_evidence_refs": required,
		"provenance_refs": []any{"provenance:crossing-review"}, "evidence_refs": []any{"evidence:crossing-review"},
		"object_marking_refs": []any{"marking:briefing"}, "loss_and_limitations": []any{"limitation:bounded-disclosure"},
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	resolver.evidence = evidence
	policy, err := admission.AdmitFragment(owner.validator, admission.CrossingPolicy, map[string]any{
		"policy_id": spec.Policy, "policy_revision": spec.PolicyRevision, "policy_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"policy_decision_ref": "decision:briefing", "decision_cut_ref": "cut:briefing", "effective_order": json.Number("5"),
		"valid_from_order": json.Number("4"), "valid_until_order": json.Number("12"),
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	owner.crossing = &directedCrossingFixture{policy: policy, required: spec.Requirements}
}
