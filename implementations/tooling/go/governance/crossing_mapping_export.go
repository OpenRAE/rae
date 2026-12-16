package governance

import (
	"context"
	"maps"
)

func buildCrossingMappingBundle(ctx context.Context, repo *repository, request ResearchRequest) (map[string][]byte, error) {
	before, err := crossingSourcePins(ctx, repo)
	if err != nil {
		return nil, err
	}
	observations, safety, err := observeCrossingMapping(ctx, repo, request)
	if err != nil {
		return nil, err
	}
	reports := map[string]any{}
	counts := map[string]int{}
	for _, name := range crossingMappingCases() {
		report := assessCrossingMapping(observations[name], safety[name])
		reports[name] = report
		classification, _ := report["classification"].(string)
		counts[classification]++
	}
	model, err := buildCrossingModelBundle(ctx, repo, false)
	if err != nil {
		return nil, err
	}
	identity, err := crossingDecode(model[crossingTextManifestJSON], 2<<20)
	if err != nil {
		return nil, err
	}
	if identity["profile_id"] != "participant-crossing-dpbb-finite-v1" || identity["profile_revision"] != crossingTextRev2 || identity[crossingTextProjection] != crossingTextParticipantCrossingProjectionRev1 || identity["catalog_revision"] != "rev8" {
		return nil, crossingInvalid("crossing mapping profile identity drift")
	}
	cases, err := crossingJSON(reports)
	if err != nil {
		return nil, err
	}
	pins := map[string]string{}
	for name, raw := range model {
		pins[name] = crossingDigest(raw)
	}
	manifest := map[string]any{
		jsonSchemaMode: "participant-crossing-runtime-mapping/v1", crossingTextProfile: crossingTextParticipantCrossingDpbbFiniteV1Rev2, "model": "api-423-run-319-crossing-kernel@rev2", crossingTextProjection: crossingTextParticipantCrossingProjectionRev1, "taxonomy": "raes-behavioral-relations@rev8",
		crossingTextSourceDigests: before, "source_exclusions": map[string]string{"contracts/schema-publication/tombstones": "Historical schema removals are not live runtime-mapping inputs."}, "model_artifact_digests": pins, crossingTextArtifactDigests: map[string]string{crossingTextCasesJSON: crossingDigest(cases)}, "case_counts": counts, crossingTextCaseCount: len(reports),
		crossingTextEquivalenceResult: crossingTextNotEstablished, crossingTextRuntimeRealization: crossingTextNotEstablished, "backend_conformance": crossingTextNotEstablished,
		crossingTextLimitations: []string{"Selected public Go calls with synthetic local policy/providers and a stub backend.", "A case match compares witnessed states and transitions; it proves no enabled-choice completeness.", "Ingress cases explicitly disable the final sink; egress cases explicitly enable it.", "Unprofiled fixtures claim no P0/P1/P2/P3 conformance, HTTP authentication or process-loss recovery.", "No bisimulation, independent reproduction, whole-runtime, timing, probability or concurrency claim.", "Additional operations, transformed ingress revalidation, errors and absent observations remain explicit."},
	}
	metadata, err := crossingJSON(manifest)
	if err != nil {
		return nil, err
	}
	if len(cases) > 2<<20 || len(metadata) > 2<<20 {
		return nil, crossingInvalid("crossing mapping artifact exceeds limit")
	}
	after, err := crossingSourcePins(ctx, repo)
	if err != nil {
		return nil, err
	}
	if !maps.Equal(before, after) {
		return nil, crossingInvalid("crossing mapping source identity drift")
	}
	return map[string][]byte{crossingTextCasesJSON: cases, crossingTextManifestJSON: metadata}, nil
}
func checkCrossingMapping(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	if _, err := buildCrossingMappingBundle(ctx, repo, request); err != nil {
		return Report{}, err
	}
	return Report{Text: "participant-crossing runtime mapping verified; no runtime equivalence or backend conformance claimed"}, nil
}
