package main

import (
	"context"
	_ "embed"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// The reference edge registry is independent of the catalog being checked.
// Each record keeps its source field, target, phase, owner and failure policy.
//
//go:embed sdl_reference_edges.json
var referenceEdges []byte

type observedReferenceEdge struct {
	Source  string `json:"source"`
	Target  string `json:"target"`
	Phase   string `json:"phase"`
	Owner   string `json:"owner"`
	Failure string `json:"failure"`
}

type observedReferenceFacts struct {
	Families    []observedRuntimeCollection `json:"runtime_families"`
	Edges       []observedReferenceEdge     `json:"reference_edges"`
	Completions map[string][]string         `json:"completion_domains"`
}

func observeSDLCatalog(ctx context.Context, operation string) (observationOutput, error) {
	parser, err := authoring.New(source.DefaultLimits())
	if err != nil {
		return observationOutput{}, err
	}
	response := observationOutput{Version: 1, Operation: operation}
	if operation == catalogFactsOp {
		response.Result, err = parser.ResearchCatalog()
	} else {
		response.Result, err = observeReferenceFacts(parser)
	}
	if err != nil {
		return observationOutput{}, err
	}
	return response, ctx.Err()
}

func observeReferenceFacts(parser *authoring.Parser) (observedReferenceFacts, error) {
	var edges []observedReferenceEdge
	if err := json.Unmarshal(referenceEdges, &edges); err != nil {
		return observedReferenceFacts{}, err
	}
	return observedReferenceFacts{
		Families:    observeRuntimeFamilies().Families,
		Edges:       edges,
		Completions: parser.ResearchCompletionDomains(),
	}, nil
}
