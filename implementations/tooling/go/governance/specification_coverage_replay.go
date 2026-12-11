package governance

import (
	"context"
	"errors"
	"strings"
)

// replaySpecificationArtifacts verifies portable stages of a supplied fixture.
// Release discovery and admission belong to the capture owner.
func (b *specificationBundle) replaySpecificationArtifacts(ctx context.Context, observer *researchObserver) error {
	if observer == nil {
		return errors.New("specification coverage requires an admitted product observer")
	}
	b.validateSourceDeviations()
	b.validateSourceIdentity()
	site := specificationSite{b, b.snapshotPath}
	records := site.list(b.snapshot.get("artifacts"), "artifacts", "artifacts")
	stages := map[string]*mapping{}
	for _, raw := range records {
		row := object(raw)
		path := scientificString(row, researchPathField)
		if !researchFields(row, specificationArtifactKeys) {
			continue
		}
		if err := site.replayArtifact(ctx, observer, row, stages, path); err != nil {
			return err
		}
	}
	site.replayStagePointers(stages)
	return ctx.Err()
}

func (site specificationSite) replayArtifact(ctx context.Context, observer *researchObserver, row *mapping, stages map[string]*mapping, path string) error {
	artifactSite := specificationSite{site.bundle, path}
	fixture, readErr := researchReadPinnedArtifact(site.bundle.repo, path, researchBundleMaxBytes)
	if readErr != nil {
		site.add("artifact-path", "artifact "+pythonRepr(row.get("artifact_id"))+" path is unsafe or missing")
		return nil //nolint:nilerr // A rejected artifact is recorded as a finding.
	}
	digest := scientificString(row, "sha256")
	switch {
	case !relatedWorkSHA.MatchString(digest):
		artifactSite.add("artifact-digest", "artifact digest is invalid")
	case digest != researchDigest(fixture):
		artifactSite.add("artifact-digest", "artifact digest is stale")
	}
	result, refusal, err := site.observeSpecificationArtifact(ctx, observer, scientificString(row, researchKindField), path, fixture)
	if err != nil {
		return err
	}
	stages[path] = result
	if refusal != nil {
		artifactSite.add("artifact-execution", "artifact "+pythonRepr(row.get("artifact_id"))+" failed its production boundary: "+refusal.message)
	}
	return nil
}

func (site specificationSite) observeSpecificationArtifact(ctx context.Context, observer *researchObserver, kind, path string, fixture []byte) (*mapping, *observationRefusal, error) {
	switch kind {
	case "documentation":
		return newMapping(), nil, nil
	case "sdl":
		return observeResearchSDL(ctx, site.bundle.repo, observer, path, "compile", "", fixture)
	case "experiment-task", "experiment-apparatus-context", "backend-profile":
		stage := "contract"
		if kind == "backend-profile" {
			stage = "profile-manifest"
		}
		payload := struct {
			Kind     string `json:"kind"`
			Document []byte `json:"document"`
		}{Kind: kind, Document: fixture}
		result, refusal, err := observer.request(ctx, "observe-coverage-contract", payload)
		return specificationStageResponse(result, refusal, err, stage)
	default:
		return nil, &observationRefusal{message: "unsupported artifact kind " + pythonRepr(kind)}, nil
	}
}

func specificationStageResponse(result *mapping, refusal *observationRefusal, err error, fields string) (*mapping, *observationRefusal, error) {
	if err != nil || refusal != nil {
		return result, refusal, err
	}
	if !researchFields(result, fields) {
		return nil, nil, errors.New("invalid portable stage observation")
	}
	for field := range strings.FieldsSeq(fields) {
		if object(result.get(field)) == nil {
			return nil, nil, errors.New("invalid portable stage payload")
		}
	}
	return result, nil, nil
}

func (site specificationSite) replayStagePointers(stages map[string]*mapping) {
	for _, raw := range dslRows(site.bundle.snapshot.get("concept_results")) {
		row := object(raw)
		for _, rawStage := range dslRows(row.get("stage_results")) {
			stage := object(rawStage)
			if stage.get("outcome") == researchPassed {
				site.replayStagePointer(row, stage, stages)
			}
		}
	}
}

func (site specificationSite) replayStagePointer(row, stage *mapping, stages map[string]*mapping) {
	path := scientificString(stage, "artifact_path")
	stageID := scientificString(stage, "stage_id")
	pointer := scientificString(stage, "pointer")
	document := stages[path].get(stageID)
	_, found := coveragePointer(document, pointer)
	if document == nil || !strings.HasPrefix(pointer, "/") || !found {
		findingSite := site
		if path != "" {
			findingSite.path = path
		}
		findingSite.add("typed-evidence", pythonRepr(row.get("concept_id"))+" stage "+pythonRepr(stage.get("stage_id"))+" does not resolve its declared pointer")
	}
}
