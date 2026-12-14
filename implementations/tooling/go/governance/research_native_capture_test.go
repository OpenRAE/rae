package governance

import (
	"encoding/json"
	"path"
	"strings"
	"testing"
)

type nativeAdmissionFixture struct {
	repo               *repository
	request            ResearchRequest
	manifest, snapshot *mapping
}

func nativeAdmissionTestFixture(t *testing.T, family string) nativeAdmissionFixture {
	t.Helper()
	root := t.TempDir()
	folder := "docs/research/" + family
	template := folder + "/bundles/template.json"
	manifestPath := folder + "/captures/native/manifest.json"
	snapshotPath := path.Join(path.Dir(manifestPath), "snapshot.json")
	analysisPath := path.Join(path.Dir(manifestPath), "analysis.json")
	write := func(name string, value any) string {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		testWrite(t, root, name, raw)
		return researchDigest(raw)
	}
	write(folder+"/historical-snapshot.json", map[string]any{"profile": "historical-fixture"})
	templateSHA := write(template, map[string]any{"snapshot_path": folder + "/historical-snapshot.json"})
	replay := map[string]any{"version": 1, "findings": []any{}, "cases": map[string]any{"fixture": map[string]any{
		"verdict": "observed", "validation": "passed", "measures": map[string]any{}, "claim_scope": "fixture-only",
	}}}
	replayRaw, err := json.Marshal(replay)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := map[string]any{"profile": "go-research-observations/v1", "captured_at": "2026-03-03T00:00:00Z",
		"template_path": template, "template_sha256": templateSHA, "replay": replay,
		"source_state": map[string]any{"profile": "go-reference-source/v1", "source_repository": "OpenRAE/rae",
			"base_revision": strings.Repeat("a", 40), "checkout_state": "clean", "implementation_digest": strings.Repeat("b", 64),
			"sources": []any{map[string]any{"repository": "OpenRAE/rae", "commit": strings.Repeat("a", 40),
				"path": "implementations/go/fixture.go", "sha256": strings.Repeat("c", 64)}},
		}}
	keys := specificationManifestKeys
	if family == formalValidationTool {
		keys = formalReleaseManifestKeys
	}
	manifest := map[string]any{}
	for key := range strings.FieldsSeq(keys) {
		manifest[key] = "fixture-only"
	}
	manifest["snapshot_path"], manifest["snapshot_sha256"] = snapshotPath, write(snapshotPath, snapshot)
	manifest["analysis_path"], manifest["analysis_sha256"] = analysisPath, write(analysisPath, map[string]any{
		"profile": "go-research-analysis/v1", "snapshot_path": "@snapshot", "template_path": template,
		"template_sha256": templateSHA, "report_sha256": researchDigest(replayRaw),
	})
	manifest["observation_run"] = write(path.Join(path.Dir(manifestPath), "observation-run.json"), map[string]any{
		"template_path": template, "template_sha256": templateSHA, "collected_at": snapshot["captured_at"], "replay": replay,
	})
	manifest["source_inventory"] = strings.Repeat("d", 64)
	write(manifestPath, manifest)
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.root.Close() })
	manifestValue, err := researchBundleObject(repo, manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	snapshotValue, err := researchBundleObject(repo, snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	return nativeAdmissionFixture{repo: repo, request: ResearchRequest{Tool: family, Root: root, ManifestPath: manifestPath},
		manifest: manifestValue, snapshot: snapshotValue}
}

func TestNativeCaptureAdmissionBindsTemplateObservationAndAnalysis(t *testing.T) {
	t.Parallel()
	for _, family := range []string{formalValidationTool, specificationCoverageTool} {
		t.Run(family, func(t *testing.T) {
			fixture := nativeAdmissionTestFixture(t, family)
			got, err := admitNativeResearchCapture(fixture.repo, fixture.request, fixture.manifest, fixture.snapshot)
			if err != nil || got != scientificString(fixture.snapshot, "template_path") {
				t.Fatalf("native admission = %q, %v", got, err)
			}
		})
	}
}

func TestNativeCaptureAdmissionRejectsBrokenProvenance(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		edit func(nativeAdmissionFixture)
	}{
		{"manifest-member", func(f nativeAdmissionFixture) { f.manifest.set("unexpected", true) }},
		{"snapshot-member", func(f nativeAdmissionFixture) { f.snapshot.set("unexpected", true) }},
		{"snapshot-pin", func(f nativeAdmissionFixture) { f.manifest.set("snapshot_sha256", strings.Repeat("0", 64)) }},
		{"analysis-pin", func(f nativeAdmissionFixture) { f.manifest.set("analysis_sha256", strings.Repeat("0", 64)) }},
		{"source-state", func(f nativeAdmissionFixture) { f.snapshot.set("source_state", nil) }},
		{"template-self-reference", func(f nativeAdmissionFixture) { f.snapshot.set("template_path", f.request.ManifestPath) }},
		{"template-family", func(f nativeAdmissionFixture) { f.snapshot.set("template_path", "docs/research/other/template.json") }},
		{"template-pin", func(f nativeAdmissionFixture) { f.snapshot.set("template_sha256", strings.Repeat("0", 64)) }},
		{"run-pin", func(f nativeAdmissionFixture) { f.manifest.set("observation_run", strings.Repeat("0", 64)) }},
		{"run-observation", func(f nativeAdmissionFixture) { f.snapshot.set("captured_at", "different") }},
		{"run-report", func(f nativeAdmissionFixture) { f.snapshot.set("replay", newMapping()) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := nativeAdmissionTestFixture(t, formalValidationTool)
			test.edit(fixture)
			if _, err := admitNativeResearchCapture(fixture.repo, fixture.request, fixture.manifest, fixture.snapshot); err == nil {
				t.Fatal("broken provenance was admitted")
			}
		})
	}
}

func TestNativeCaptureReplayRefusesIncompleteTemplatesAndInputs(t *testing.T) {
	t.Parallel()
	for _, family := range []string{formalValidationTool, specificationCoverageTool} {
		t.Run(family, func(t *testing.T) {
			fixture := nativeAdmissionTestFixture(t, family)
			if _, recognized, err := replayNativeResearchCapture(t.Context(), fixture.repo, fixture.request); err == nil || !recognized {
				t.Fatalf("incomplete native template gave recognized %t, error %v", recognized, err)
			}
			testWrite(t, fixture.request.Root, scientificString(fixture.manifest, "snapshot_path"), []byte("{"))
			if _, _, err := replayNativeResearchCapture(t.Context(), fixture.repo, fixture.request); err == nil {
				t.Fatal("malformed native snapshot was accepted")
			}
			fixture.request.ManifestPath = "missing.json"
			if _, _, err := replayNativeResearchCapture(t.Context(), fixture.repo, fixture.request); err == nil {
				t.Fatal("missing native manifest was accepted")
			}
		})
	}
	fixture := nativeAdmissionTestFixture(t, formalValidationTool)
	fixture.manifest.set("snapshot_sha256", "unpinned")
	raw, err := publicationJSON(fixture.manifest)
	if err != nil {
		t.Fatal(err)
	}
	testWrite(t, fixture.request.Root, fixture.request.ManifestPath, raw)
	if _, recognized, err := replayNativeResearchCapture(t.Context(), fixture.repo, fixture.request); err == nil || !recognized {
		t.Fatalf("unbound native snapshot gave recognized %t, error %v", recognized, err)
	}
}
