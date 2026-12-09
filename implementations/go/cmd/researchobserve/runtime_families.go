package main

import "github.com/OpenRAE/rae/implementations/go/internal/contract/sdlrules"

type observedRuntimeCollection struct {
	Collection string                      `json:"collection"`
	Identity   string                      `json:"identity"`
	Children   []observedRuntimeCollection `json:"children"`
}

type observedRuntimeFamilies struct {
	Families []observedRuntimeCollection `json:"runtime_families"`
}

func observeRuntimeFamilies() observedRuntimeFamilies {
	return observedRuntimeFamilies{Families: observeRuntimeCollections(sdlrules.RuntimeFamilies())}
}

func observeRuntimeCollections(collections []sdlrules.RuntimeCollection) []observedRuntimeCollection {
	rows := make([]observedRuntimeCollection, 0, len(collections))
	for _, family := range collections {
		rows = append(rows, observedRuntimeCollection{
			Collection: family.Collection,
			Identity:   family.Identity,
			Children:   observeRuntimeCollections(family.Children),
		})
	}
	return rows
}
