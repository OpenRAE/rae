package control

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// captureDemand is an authored observation demand of the delivery evidence requirement.
const captureDemand = `    observation_demand:
      rule_id: %s
      scope: /nodes/web
      purpose: experimental
      mode: selected
      selector: {semantic_scope: /nodes/web, data_kind: stream, names: [%s]}
      collection: require
      retention: disable
      export: disable
      redaction: none
      integrity: checksum
      required: %t
`

const optionalCaptureRequirement = `  optional-diagnostics:
    description: capture optional delivery diagnostics
    source_refs:
      - behavior_specifications.red-briefing.participant_inject_deliveries.briefing
    scope_refs: [web]
    window: briefing delivery window
    channel: log
    artifact_role: delivery_evidence
    sensitivity: plain
    redaction: none
    integrity: checksum
    retention: study_lifetime
    loss_disclosure: required
`

type injectCaptureSource struct {
	ObservationProvider

	failing   map[string]bool
	collected []string
}

func (*injectCaptureSource) Capabilities() []ObservationCapability {
	capabilities := make([]ObservationCapability, 0, 2)
	for _, name := range []string{"log", "optional-diagnostics"} {
		capabilities = append(capabilities, ObservationCapability{ID: "capture-" + name, Capture: "log", Channel: "backend-log",
			Selector: ObservationSelector{Scope: "/nodes/web", Kind: "stream", Names: []string{name}},
			Stages:   []string{"collection"}, Integrity: []string{"checksum"}})
	}
	return capabilities
}

func (s *injectCaptureSource) Collect(_ context.Context, request ObservationRequest) ([]any, error) {
	name := request.Selector.Names[0]
	if s.failing[name] {
		return nil, errors.New("fixture capture failure")
	}
	s.collected = append(s.collected, name)
	return []any{"captured " + name}, nil
}

func (*injectCaptureSource) Protect(_ context.Context, _ ObservationRequest, item ObservationItem) (ObservationItem, error) {
	return ObservationItem{Values: item.Values, IntegrityRef: "evidence:inject-capture"}, nil
}

// capturedDirectedRelease plans the directed delivery scenario with one required and an optional capture demand.
//
//nolint:ireturn // The fixture supplies the planner-owned sealed plan.
func capturedDirectedRelease(t *testing.T, optional bool) (*runtimeOwner, *startupStore, planning.ExecutionPlan) {
	t.Helper()
	authored := directedDeliverySource(t, "    loss_disclosure: required\n",
		"    loss_disclosure: required\n"+fmt.Sprintf(captureDemand, "briefing-capture", "log", true))
	if optional {
		requirement := optionalCaptureRequirement + fmt.Sprintf(captureDemand, "optional-diagnostics", "optional-diagnostics", false)
		authored = strings.Replace(authored, "observation_boundaries:\n", requirement+"observation_boundaries:\n", 1)
	}
	return plannerRuntimeConfigured(t, authored, func(manifest *binding.BackendManifestV2, components *Components, _ *planning.Options) {
		configureDirectedDeliveryPlanner(t, manifest, components)
	})
}

func TestRuntimeScheduledInjectRefusesMissingCaptureBeforeClaim(t *testing.T) {
	owner, store, plan := capturedDirectedRelease(t, false)
	fixture, command := prepareDirectedReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{directedParticipant, directedAudience}}}
	receipt, err := owner.SubmitInject(t.Context(), actor, command)
	accepted, _ := receipt.Accepted.Value()
	component, _ := owner.target.components.Operations.(*releaseProviderFixture)
	if err != nil || accepted || component == nil || component.starts != 0 || len(store.records) != 0 || fixture.fresh != 0 {
		t.Fatalf("a release without its capture owner was admitted: accepted %t, %d claims: %v", accepted, len(store.records), err)
	}
}

func TestRuntimeOptionalCaptureFailureKeepsWorldAndDelivery(t *testing.T) {
	for _, row := range []struct {
		name      string
		failing   string
		capture   string
		delivered bool
	}{
		{"optional capture fails", "optional-diagnostics", stateSucceeded, true},
		{"required capture fails", "log", stateFailed, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store, plan := capturedDirectedRelease(t, true)
			source := &injectCaptureSource{failing: map[string]bool{row.failing: true}}
			owner.target.observation = source
			actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{directedParticipant, directedAudience}}}
			world := submitDirectedWorldFixture(t, owner, store, plan, actor)
			evidence := provider.OperationData(store.records[world]).InjectEvidence
			if evidence == nil || evidence.CaptureState != row.capture || slices.Contains(source.collected, "log") != row.delivered {
				t.Fatalf("world capture = %+v after collecting %v, want %s", evidence, source.collected, row.capture)
			}
			application, _, _ := installScheduledDeliveryFixture(t, owner, store, plan, actor, world)
			_, err := owner.DeliverParticipantInject(t.Context(), actor, application)
			if row.delivered && err != nil || !row.delivered && !errors.Is(err, provider.ErrConflict) {
				t.Fatalf("delivery after %s returned %v, want delivered %t", row.name, err, row.delivered)
			}
		})
	}
}
