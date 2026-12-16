package main

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"strings"
)

//go:embed *.go
var observerCompiledSources embed.FS

func observerSourceDigests() (map[string]string, error) {
	entries, err := observerCompiledSources.ReadDir(".")
	if err != nil {
		return nil, err
	}
	pins := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		raw, err := observerCompiledSources.ReadFile(entry.Name())
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		pins["implementations/go/internal/runtime/cmd/crossingobserve/"+entry.Name()] = "sha256:" + hex.EncodeToString(sum[:])
	}
	return pins, nil
}
