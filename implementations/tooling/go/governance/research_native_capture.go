package governance

import (
	"context"
	"errors"
	"path"
	"strings"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/researchcapture"
)

// Native snapshots hold observations from the Go instrument. The historical
// template remains a separate immutable input, with its original version facts.
func replayNativeResearchCapture(ctx context.Context, repo *repository, request ResearchRequest) (Report, bool, error) {
	manifest, err := researchBundleObject(repo, request.ManifestPath)
	if err != nil {
		return Report{}, false, err
	}
	snapshotPath := scientificString(manifest, "snapshot_path")
	snapshot, err := researchBundleObject(repo, snapshotPath)
	if err != nil {
		return Report{}, false, err
	}
	if snapshot.get("profile") != "go-research-observations/v1" {
		return Report{}, false, nil
	}
	template, err := admitNativeResearchCapture(repo, request, manifest, snapshot)
	if err != nil {
		return Report{}, true, err
	}
	request.ManifestPath = template
	var report Report
	if request.Tool == formalValidationTool {
		report, err = replayFormalCapture(ctx, repo, request)
	} else {
		report, err = replaySpecificationCoverage(ctx, repo, request)
	}
	if err != nil {
		return Report{}, true, err
	}
	actual, err := researchBundleValue([]byte(report.Text), "native replay report")
	if err != nil || !dslSame(actual, snapshot.get("replay")) {
		return Report{}, true, errNativeResearchCapture
	}
	return report, true, nil
}

var errNativeResearchCapture = errors.New("native research capture provenance differs from its pinned observation")

func admitNativeResearchCapture(repo *repository, request ResearchRequest, manifest, snapshot *mapping) (string, error) {
	fields := specificationManifestKeys
	if request.Tool == formalValidationTool {
		fields = formalReleaseManifestKeys
	}
	if !researchFields(manifest, fields+" observation_run source_inventory") || !researchFields(snapshot, "profile source_state captured_at template_path template_sha256 replay") {
		return "", errNativeResearchCapture
	}
	for _, kind := range []string{"snapshot", "analysis"} {
		raw, readErr := researchBundleData(repo, scientificString(manifest, kind+"_path"))
		if readErr != nil || !dslMatches(manifest.get(kind+"_sha256"), researchDigest(raw)) {
			return "", errNativeResearchCapture
		}
	}
	state, err := publicationJSON(snapshot.get("source_state"))
	if err != nil || !researchcapture.RecordedSourceValid(state) || object(snapshot.get("source_state")).get("profile") != "go-reference-source/v1" {
		return "", errNativeResearchCapture
	}
	template, err := admitNativeTemplate(repo, request, snapshot)
	if err != nil {
		return "", err
	}
	if err = admitNativeRun(repo, request, manifest, snapshot); err != nil {
		return "", err
	}
	if err = admitNativeAnalysis(repo, manifest, snapshot); err != nil {
		return "", err
	}
	return template, nil
}
func admitNativeTemplate(repo *repository, request ResearchRequest, snapshot *mapping) (string, error) {
	template := scientificString(snapshot, "template_path")
	if template == request.ManifestPath || !strings.HasPrefix(template, "docs/research/"+request.Tool+"/") {
		return "", errNativeResearchCapture
	}
	raw, err := researchBundleData(repo, template)
	if err != nil || !dslMatches(snapshot.get("template_sha256"), researchDigest(raw)) {
		return "", errNativeResearchCapture
	}
	templateManifest, err := researchBundleObject(repo, template)
	if err != nil {
		return "", errNativeResearchCapture
	}
	original, err := researchBundleObject(repo, scientificString(templateManifest, "snapshot_path"))
	if err != nil || original.get("profile") == "go-research-observations/v1" {
		return "", errNativeResearchCapture
	}
	return template, nil
}
func admitNativeRun(repo *repository, request ResearchRequest, manifest, snapshot *mapping) error {
	runPath := path.Join(path.Dir(request.ManifestPath), "observation-run.json")
	runBytes, err := researchBundleData(repo, runPath)
	if err != nil || !dslMatches(manifest.get("observation_run"), researchDigest(runBytes)) {
		return errNativeResearchCapture
	}
	run, err := researchBundleValue(runBytes, runPath)
	if err != nil {
		return errNativeResearchCapture
	}
	if !dslSame(run.get("template_path"), snapshot.get("template_path")) || !dslSame(run.get("template_sha256"), snapshot.get("template_sha256")) || !dslSame(run.get("collected_at"), snapshot.get("captured_at")) || !dslSame(run.get("replay"), snapshot.get("replay")) {
		return errNativeResearchCapture
	}
	return nil
}
func admitNativeAnalysis(repo *repository, manifest, snapshot *mapping) error {
	analysis, err := researchBundleObject(repo, scientificString(manifest, "analysis_path"))
	if err != nil || !researchFields(analysis, "profile snapshot_path template_path template_sha256 report_sha256") || analysis.get("profile") != "go-research-analysis/v1" || analysis.get("snapshot_path") != "@snapshot" || !dslSame(analysis.get("template_path"), snapshot.get("template_path")) || !dslSame(analysis.get("template_sha256"), snapshot.get("template_sha256")) {
		return errNativeResearchCapture
	}
	recorded, err := publicationJSON(snapshot.get("replay"))
	if err != nil || !dslMatches(analysis.get("report_sha256"), researchDigest(recorded)) {
		return errNativeResearchCapture
	}
	return nil
}
