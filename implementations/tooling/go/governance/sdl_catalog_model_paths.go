package governance

import (
	"context"
	"errors"
)

func readSDLCatalogModelPaths(ctx context.Context, observer *researchObserver, rows []sdlCatalogReference) (map[string]bool, error) {
	paths := make([]string, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		if !seen[row.source] {
			paths = append(paths, row.source)
			seen[row.source] = true
		}
	}
	result, refusal, err := observer.request(ctx, "observe-reference-paths", struct {
		Paths []string `json:"paths"`
	}{paths})
	if err != nil {
		return nil, err
	}
	if refusal != nil || !researchFields(result, "paths") {
		return nil, errors.New("invalid native model path observation")
	}
	return admitSDLCatalogModelPaths(object(result.get("paths")), paths)
}

func admitSDLCatalogModelPaths(observed *mapping, paths []string) (map[string]bool, error) {
	if observed == nil || observed.size() != len(paths) {
		return nil, errors.New("native model path observation is incomplete")
	}
	results := make(map[string]bool, len(paths))
	for _, path := range paths {
		value, valid := observed.get(path).(bool)
		if !valid || !observed.has(path) {
			return nil, errors.New("native model path observation changed the requested paths")
		}
		results[path] = value
	}
	return results, nil
}
