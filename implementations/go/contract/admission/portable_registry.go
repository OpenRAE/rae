package admission

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"slices"
)

// The portable registry names each contract that the portable entry point
// checks, with its strongest context-free claim. Event streams are arrays of
// events; every other entry is an object.
//
//go:embed portable_registry.json
var portableRegistrySource []byte

const portableSemantic = "semantic"

type portableRegistry struct {
	Contracts    map[string]string `json:"contracts"`
	EventStreams []string          `json:"event_streams"`
}

// portableContracts is the registry. The embedded file is a build input, so
// a malformed file is a programming error and stops the program at start.
var portableContracts = mustPortableRegistry(portableRegistrySource) //nolint:gochecknoglobals // A fixed registry; no code writes it.

func mustPortableRegistry(raw []byte) portableRegistry {
	registry, err := decodePortableRegistry(raw)
	if err != nil {
		panic(err)
	}
	return registry
}

func decodePortableRegistry(raw []byte) (portableRegistry, error) {
	var registry portableRegistry
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&registry); err != nil {
		return portableRegistry{}, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return portableRegistry{}, errors.New("portable registry: data follows the registry")
	}
	for _, strength := range registry.Contracts {
		if !slices.Contains([]string{"structural", portableSemantic, "structural-context-required"}, strength) {
			return portableRegistry{}, errors.New("portable registry: unknown validation strength")
		}
	}
	if len(registry.Contracts) == 0 || len(registry.EventStreams) == 0 {
		return portableRegistry{}, errors.New("portable registry: empty registry")
	}
	return registry, nil
}

// PortableContract returns the registered JSON root shape, "object" or
// "array", and the strongest context-free validation claim of a portable
// contract. An unregistered contract returns ok false.
func PortableContract(id string) (root, strength string, ok bool) {
	if slices.Contains(portableContracts.EventStreams, id) {
		return "array", portableSemantic, true
	}
	strength, ok = portableContracts.Contracts[id]
	if !ok {
		return "", "", false
	}
	return "object", strength, true
}
