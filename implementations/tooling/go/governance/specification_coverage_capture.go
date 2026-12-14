package governance

import (
	"context"
	"encoding/json"
)

type researchReplayCase struct {
	Verdict    string          `json:"verdict"`
	Validation string          `json:"validation"`
	Measures   json.RawMessage `json:"measures"`
	ClaimScope string          `json:"claim_scope"`
}

type researchReplayReport struct {
	Version  int                           `json:"version"`
	Findings []Finding                     `json:"findings"`
	Cases    map[string]researchReplayCase `json:"cases"`
}

func replaySpecificationCoverage(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	bundle, err := loadSpecificationBundle(repo, request.ManifestPath)
	if err != nil {
		return Report{}, err
	}
	bundle.validateProtocol()
	bundle.validateSnapshot()
	observer, err := openResearchObserver(request.ObserverPath, request.ObserverSHA256)
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = observer.file.Close() }()
	if err = bundle.replaySpecificationArtifacts(ctx, observer); err != nil {
		return Report{}, err
	}
	bundle.validateAnalysis()
	result := researchReplayReport{Version: 1, Findings: append([]Finding{}, bundle.findings...), Cases: map[string]researchReplayCase{}}
	validation := researchPassed
	if len(bundle.findings) != 0 {
		validation = researchFailed
	}
	for _, value := range dslRows(bundle.snapshot.get("concept_results")) {
		row := object(value)
		measures := newMapping()
		measures.set("completeness_disposition", row.get("completeness_disposition"))
		measures.set("stage_results", row.get("stage_results"))
		raw, encodeErr := publicationJSON(measures)
		if encodeErr != nil {
			return Report{}, encodeErr
		}
		result.Cases[scientificString(row, "concept_id")] = researchReplayCase{
			Verdict: scientificString(row, "classification"), Validation: validation,
			Measures: raw, ClaimScope: "concept-coverage",
		}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return Report{}, err
	}
	return Report{Text: string(raw)}, ctx.Err()
}
