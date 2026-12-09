package governance

import "context"

func observeResearchSDL(ctx context.Context, repo *repository, observer *researchObserver, path, mode, caseID string, fixture []byte) (*mapping, *observationRefusal, error) {
	files := map[string][]byte{path: fixture}
	sources := exampleLibraryCheck{repo: repo, observer: observer}
	if err := sources.exampleImports(ctx, path, files); err != nil {
		return nil, nil, err
	}
	fields := "authored semantic"
	if mode == "compile" {
		fields += " instantiated compiled"
	}
	sourceInput := exampleSourceInput{Entry: path, Sources: files, Kind: mode}
	input := struct {
		exampleSourceInput

		CaseID string `json:"case_id,omitempty"`
	}{exampleSourceInput: sourceInput, CaseID: caseID}
	result, refusal, err := observer.request(ctx, "observe-portable-sdl", input)
	return specificationStageResponse(result, refusal, err, fields)
}
