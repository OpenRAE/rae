package control

import (
	"context"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const projectionSupport = "participant_egress_projection"
const downgradeBasis = "evidence:crossing-downgrade"

type downgradeCrossingFixture struct {
	crossingFixture

	level      string
	provenance *string
}

func (f *downgradeCrossingFixture) Resolve(ctx context.Context, intent CrossingIntent, snapshot binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	out, err := f.crossingFixture.Resolve(ctx, intent, snapshot)
	if f.level != "" {
		out.AllowedDowngrades = map[string]string{projectionSupport: f.level}
		out.DowngradePolicyRef, out.DowngradeProvenanceRef = new("policy:blue"), f.provenance
	}
	return out, err
}

func (f *downgradeCrossingFixture) ValidationContext(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	out, err := f.crossingFixture.ValidationContext(ctx, snapshot, participant)
	out.KnownEvidenceRefs = append(out.KnownEvidenceRefs, downgradeBasis)
	return out, err
}

func TestRuntimeCrossingRequiresAnExactAuthorizedSupportDowngrade(t *testing.T) {
	for _, test := range []struct {
		name, level string
		provenance  *string
		permit      bool
	}{
		{"missing policy exception", "", nil, false},
		{"exception for another support level", supportDisclosedWeak, new(downgradeBasis), false},
		{"missing downgrade provenance", "bounded", nil, false},
		{"exact downgrade", "bounded", new(downgradeBasis), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkCrossingDowngrade(t, test.level, test.provenance, test.permit)
		})
	}
}

func TestRuntimeCrossingSupportIgnoresDowngradesForUnusedFeatures(t *testing.T) {
	owner, _ := emptyOwner(t)
	owner.target.manifest = crossingManifest(t, projectionSupport)
	resolution := CrossingResolution{
		RequiredSupportLevel: "exact",
		AllowedDowngrades:    map[string]string{"participant_declassification": "bounded"},
	}
	posture, downgraded := owner.crossingPosture(CrossingIntent{Direction: "egress"}, resolution)
	if posture != "exact" || len(downgraded) != 0 {
		t.Fatal("an unused exception changed the declared crossing support")
	}
	owner.target.manifest = boundedProjectionManifest(t)
	posture, downgraded = owner.crossingPosture(CrossingIntent{Direction: "egress"}, resolution)
	if posture != policyUnsupported || len(downgraded) != 0 {
		t.Fatal("an unused exception authorized weaker crossing support")
	}
}

func checkCrossingDowngrade(t *testing.T, level string, provenance *string, permit bool) {
	t.Helper()
	owner, store := emptyOwner(t)
	const participant, episode, audience = "participants.blue.rl", "ep-blue-002", "audience:blue"
	actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	initializeParticipantProjectionEpisode(t, owner, actor, participant, episode)
	owner.target.manifest = boundedProjectionManifest(t)
	resolver := &downgradeCrossingFixture{level: level, provenance: provenance}
	resolver.policy = transformationTestPolicy(t, owner)
	owner.crossing = resolver
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	if err := setField(&view.SourceSnapshotRef, "runtime.snapshot.revision.13"); err != nil {
		t.Fatal(err)
	}
	evidence := &CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:blue",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:blue"},
		LossAndLimitations: []string{"limitation:bounded-view"}}
	result, err := owner.DeliverParticipantDirectedView(t.Context(), actor, participant, view, evidence, "support-downgrade")
	if permit != (err == nil) || result.ViewId.Present() != permit || store.snapshot.Revision != 14 {
		t.Fatalf("crossing with bounded support, want permitted %t, got %v", permit, err)
	}
	checkRecordedCrossingDowngrade(t, store, participant, permit)
}

func boundedProjectionManifest(t *testing.T) binding.BackendManifestV2 {
	t.Helper()
	manifest := crossingManifest(t, projectionSupport, "participant_transformation", "participant_directed_inject_delivery")
	capabilities, _ := manifest.Capabilities.Value()
	participant, _ := capabilities.ParticipantRuntime.Value()
	capability, err := transportObject(participant)
	if err != nil {
		t.Fatal(err)
	}
	row := controlIndexedRows(capability["feature_support"], "feature")[projectionSupport]
	row["support_level"] = "bounded"
	row["constraint_refs"] = []string{"constraint:bounded-projection"}
	row["limitation_refs"] = []string{"limitation:bounded-projection"}
	row["disclosure_refs"] = []string{"disclosure:bounded-projection"}
	if err := setField(&capabilities.ParticipantRuntime, capability); err != nil {
		t.Fatal(err)
	}
	if err := setField(&manifest.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func checkRecordedCrossingDowngrade(t *testing.T, store *startupStore, participant string, permit bool) {
	t.Helper()
	histories, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	rows := histories[participant]
	if len(rows) < 2 {
		t.Fatal("crossing result has no durable decision")
	}
	ref, _ := rows[1].EvidenceRefs.Value()
	event, err := transportObject(rows[1])
	if err != nil {
		t.Fatal(err)
	}
	detail := controlChild(event, "occurrence")
	if !permit {
		if detail["backend_posture"] != policyUnsupported || slices.Contains(ref, downgradeBasis) {
			t.Fatal("unsupported crossing recorded a downgrade")
		}
		return
	}
	limitations := controlStringSet(detail[keyLossAndLimitations])
	if detail["backend_posture"] != "bounded" || !limitations["limitation:"+projectionSupport+":admitted-downgrade"] || !slices.Contains(ref, downgradeBasis) {
		t.Fatal("crossing did not retain the effective downgrade and authorization evidence")
	}
}
