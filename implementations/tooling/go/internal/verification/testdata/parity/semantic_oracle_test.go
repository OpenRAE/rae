package parity

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io/fs"
	"os"
	"testing"
)

const semanticSchema = "raes-sdl-semantic-oracle/v2"

// readRecording expands one retained reference recording.
func readRecording(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := readLimited(os.DirFS("testdata"), name, 2*pieceLimit)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	content, err := readBounded(stream, blobLimit)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// semanticRows joins each retained reference result with its corpus source.
func semanticRows(t *testing.T) []map[string]json.RawMessage {
	t.Helper()
	cases, err := loadTestCases()
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]json.RawMessage{}
	for _, c := range cases {
		if c.Key() != "mcp sdl_parse" {
			continue
		}
		var arguments struct {
			Source json.RawMessage `json:"sdl_content"`
		}
		if err = json.Unmarshal(c.Files["arguments.json"], &arguments); err != nil {
			t.Fatal(err)
		}
		if arguments.Source == nil {
			arguments.Source = json.RawMessage("null")
		}
		sources[c.Name] = arguments.Source
	}
	names, err := fs.Glob(os.DirFS("testdata"), "semantic/*.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	rows := []map[string]json.RawMessage{}
	for _, name := range names {
		var part struct {
			Schema string                       `json:"schema"`
			Cases  []map[string]json.RawMessage `json:"cases"`
		}
		if err = json.Unmarshal(readRecording(t, name), &part); err != nil || part.Schema != semanticSchema {
			t.Fatalf("invalid semantic recording %s: %v", name, err)
		}
		for _, row := range part.Cases {
			var caseName string
			if err = json.Unmarshal(row["name"], &caseName); err != nil {
				t.Fatal(err)
			}
			source, present := sources[caseName]
			if !present {
				t.Fatalf("semantic result %q has no unused corpus source", caseName)
			}
			delete(sources, caseName)
			row["source"] = source
			rows = append(rows, row)
		}
	}
	if len(sources) != 0 || len(rows) == 0 {
		t.Fatalf("%d corpus sources have no semantic result", len(sources))
	}
	return rows
}

// TestSemanticOracleCoversTheCorpus requires one recorded result for each
// retained source. The parity lane gives the joined rows to the SDL owner.
func TestSemanticOracleCoversTheCorpus(t *testing.T) {
	rows := semanticRows(t)
	output := os.Getenv("RAES_SEMANTIC_ORACLE_OUTPUT")
	if output == "" {
		return
	}
	raw, err := json.Marshal(map[string]any{"schema": semanticSchema, "complete": true, "cases": rows})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(output, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
