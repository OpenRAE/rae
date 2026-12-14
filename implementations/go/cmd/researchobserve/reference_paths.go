package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

func parseReferencePaths(fields map[string]json.RawMessage) ([]string, error) {
	var values []any
	if len(fields) != 1 || json.Unmarshal(fields["paths"], &values) != nil || values == nil || len(values) > 512 {
		return nil, errors.New("reference paths require a bounded string list")
	}
	paths := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		path, valid := value.(string)
		if !valid {
			return nil, errors.New("reference paths must be strings")
		}
		if seen[path] {
			return nil, errors.New("reference paths must be unique")
		}
		seen[path] = true
		paths = append(paths, path)
	}
	return paths, nil
}

func observeReferencePaths(ctx context.Context, paths []string) (observationOutput, error) {
	if err := ctx.Err(); err != nil {
		return observationOutput{}, err
	}
	parser, err := authoring.New(source.DefaultLimits())
	if err != nil {
		return observationOutput{}, err
	}
	results := make(map[string]bool, len(paths))
	for _, path := range paths {
		if err = ctx.Err(); err != nil {
			return observationOutput{}, err
		}
		results[path] = parser.ResearchModelPath(path)
	}
	return observationOutput{Version: 1, Operation: referencePathsOp, Result: map[string]any{"paths": results}}, nil
}
