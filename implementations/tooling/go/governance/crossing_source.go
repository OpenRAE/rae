package governance

import (
	"embed"
	"strings"
)

// The compiler captures the exact package sources used by this executable.
// Every embedded Go file remains part of the compiled input identity.
//
//go:embed *.go
var crossingCompiledSources embed.FS

const crossingSourcePackage = "implementations/tooling/go/governance/"

func crossingExecutingPins() (map[string]string, error) {
	entries, err := crossingCompiledSources.ReadDir(".")
	if err != nil {
		return nil, err
	}
	pins := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		raw, err := crossingCompiledSources.ReadFile(entry.Name())
		if err != nil {
			return nil, err
		}
		pins[crossingSourcePackage+entry.Name()] = crossingDigest(raw)
	}
	return pins, nil
}
func crossingExecutingSourcesMatch(current map[string]string) error {
	expected, err := crossingExecutingPins()
	if err != nil {
		return err
	}
	count := 0
	for name, pin := range current {
		if !strings.HasPrefix(name, crossingSourcePackage) || !strings.HasSuffix(name, ".go") {
			continue
		}
		count++
		if expected[name] != pin {
			return crossingInvalid("crossing executing source identity drift")
		}
	}
	if count != len(expected) {
		return crossingInvalid("crossing executing source inventory drift")
	}
	return nil
}
