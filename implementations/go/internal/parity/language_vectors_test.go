package parity

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// languageVectors are reference results of language and inspection tools
// for argument values that the corpus requests do not use: completions at
// the reference cursors of corpus inputs and of language-inputs, lookups of
// qualified symbols, and calls of other tools with replaced arguments. A
// vector names a corpus case, an input file, or neither when the call
// supplies no source. tools/parity_language_vectors.py records them.
type languageVectors struct {
	Completions []languageVector  `json:"completions"`
	References  []languageVector  `json:"references"`
	Calls       []languageVector  `json:"calls"`
	Results     []json.RawMessage `json:"results"`
}

type languageVector struct {
	Tool      string            `json:"tool"`
	Case      string            `json:"case"`
	Input     string            `json:"input"`
	Cursor    string            `json:"cursor"`
	Symbol    string            `json:"symbol"`
	Arguments map[string]string `json:"arguments"`
	Result    int               `json:"result"`
}

// arguments returns the tool arguments that the vector replaces, and a
// bounded subtest name.
func (v languageVector) arguments() (map[string]any, string) {
	var replaced map[string]any
	var name string
	switch v.Tool {
	case "sdl_completions":
		replaced, name = map[string]any{"cursor_path": v.Cursor}, v.Cursor
	case "sdl_references":
		replaced, name = map[string]any{"symbol": v.Symbol}, v.Symbol
	default:
		replaced = map[string]any{}
		parts := []string{}
		for _, key := range slices.Sorted(maps.Keys(v.Arguments)) {
			replaced[key] = v.Arguments[key]
			parts = append(parts, key+"="+v.Arguments[key])
		}
		name = strings.Join(parts, " ")
	}
	if len(name) > 120 {
		name = name[:120]
	}
	return replaced, name
}

// TestLanguageVectorsMatchTheReference checks language and inspection tool
// results for argument values that the corpus requests do not use.
func TestLanguageVectorsMatchTheReference(t *testing.T) {
	vectors := readLanguageVectors(t)
	cases, err := loadTestCases()
	if err != nil {
		t.Fatal(err)
	}
	for i := range vectors.Completions {
		vectors.Completions[i].Tool = "sdl_completions"
	}
	for i := range vectors.References {
		vectors.References[i].Tool = "sdl_references"
	}
	inputs := casesByKey(cases)
	registered := runners()
	for _, group := range [][]languageVector{vectors.Completions, vectors.References, vectors.Calls} {
		for _, vector := range group {
			key := "mcp " + vector.Tool
			run, known := registered[key]
			if !known || vector.Result < 0 || vector.Result >= len(vectors.Results) {
				t.Fatalf("%s vector %s%s names no runner or result", vector.Tool, vector.Case, vector.Input)
			}
			arguments := vectorArguments(t, inputs[key], vector)
			replaced, name := vector.arguments()
			t.Run(vector.Tool+"/"+vector.Case+vector.Input+"/"+name, func(t *testing.T) {
				t.Parallel()
				checkLanguageVector(t, run, arguments, replaced, vectors.Results[vector.Result])
			})
		}
	}
}

// casesByKey indexes corpus cases by command key and name.
func casesByKey(cases []Case) map[string]map[string]Case {
	inputs := map[string]map[string]Case{}
	for _, c := range cases {
		if inputs[c.Key()] == nil {
			inputs[c.Key()] = map[string]Case{}
		}
		inputs[c.Key()][c.Name] = c
	}
	return inputs
}

// checkLanguageVector compares one tool result with its recorded result.
func checkLanguageVector(t *testing.T, run Runner, arguments []byte, replaced map[string]any, recorded json.RawMessage) {
	t.Helper()
	got := toolResult(t, run, arguments, replaced)
	var want any
	if err := json.Unmarshal(recorded, &want); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("%v mismatch (-want +got):\n%s", replaced, diff)
	}
}

func readLanguageVectors(t *testing.T) languageVectors {
	t.Helper()
	compressed, err := os.ReadFile("language-vectors.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	var vectors languageVectors
	if err = json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors.Completions) == 0 || len(vectors.References) == 0 || len(vectors.Calls) == 0 {
		t.Fatal("no language vectors")
	}
	return vectors
}

// vectorArguments returns the recorded arguments of a corpus case, the
// content of an input file, or no arguments.
func vectorArguments(t *testing.T, inputs map[string]Case, vector languageVector) []byte {
	t.Helper()
	if vector.Case == "" && vector.Input == "" {
		return []byte("{}")
	}
	if vector.Input == "" {
		input, found := inputs[vector.Case]
		if !found {
			t.Fatalf("vector names no corpus case %q", vector.Case)
		}
		return input.Files["arguments.json"]
	}
	content, err := os.ReadFile(filepath.Join("language-inputs", filepath.Base(vector.Input)))
	if err != nil {
		t.Fatal(err)
	}
	arguments, err := json.Marshal(map[string]any{"sdl_content": string(content)})
	if err != nil {
		t.Fatal(err)
	}
	return arguments
}

// toolResult runs a tool with some arguments replaced and returns its machine
// result.
func toolResult(t *testing.T, run Runner, recorded []byte, replaced map[string]any) any {
	t.Helper()
	var arguments map[string]any
	if err := json.Unmarshal(recorded, &arguments); err != nil {
		t.Fatal(err)
	}
	maps.Copy(arguments, replaced)
	encoded, err := json.Marshal(arguments)
	if err != nil {
		t.Fatal(err)
	}
	output, err := run(t.Context(), Case{Files: map[string][]byte{"arguments.json": encoded}})
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Content []struct {
			Text any `json:"text"`
		} `json:"content"`
	}
	if err = json.Unmarshal(output, &envelope); err != nil || len(envelope.Content) != 1 {
		t.Fatalf("tool output = %s, error = %v", output, err)
	}
	return envelope.Content[0].Text
}
