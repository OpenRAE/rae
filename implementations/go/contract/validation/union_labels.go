package validation

import (
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"sync"
)

// The reference member labels of each SDL union of models without a
// discriminator, recorded by tools/parity_sdl_union_labels.py. A value that
// no member admits fails with the errors of every member, each located under
// its member label.
//
//go:embed sdl-union-labels.json
var unionLabelSource []byte

var unionLabels = sync.OnceValues(func() (map[string][]string, error) { //nolint:gochecknoglobals // Immutable recorded table, decoded once.
	labels := map[string][]string{}
	return labels, json.Unmarshal(unionLabelSource, &labels)
})

// SDLUnionLabels returns a copy of the recorded member labels, keyed by the
// schema pointer of each union property.
func SDLUnionLabels() (map[string][]string, error) {
	labels, err := unionLabels()
	if err != nil {
		return nil, err
	}
	result := make(map[string][]string, len(labels))
	for key, members := range maps.All(labels) {
		result[key] = slices.Clone(members)
	}
	return result, nil
}
