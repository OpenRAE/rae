package governance

import (
	"context"
	"encoding/json"
)

func replayFormalCapture(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	release, err := loadFormalRelease(repo, request.ManifestPath)
	if err != nil {
		return Report{}, err
	}
	if release.validatePins() {
		release.validateProtocol()
		cases := release.validateCorpus()
		release.validateSnapshot(cases)
		release.validateAnalysis()
		release.validateScopeSupplement()
	}
	if len(release.findings) == 0 {
		if err = release.replayFormalValidation(ctx, request); err != nil {
			return Report{}, err
		}
	}
	result := researchReplayReport{Version: 1, Findings: append([]Finding{}, release.findings...), Cases: map[string]researchReplayCase{}}
	validation := researchPassed
	if len(release.findings) > 0 {
		validation = researchFailed
	}
	for id, row := range release.observed {
		row.Validation = validation
		result.Cases[id] = row
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return Report{}, err
	}
	return Report{Text: string(raw)}, ctx.Err()
}
