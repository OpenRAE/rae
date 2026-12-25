package mcp

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.yaml.in/yaml/v3"
)

// recordedRelease is the release of the recorded reference server.
const recordedRelease = "0.15.0"

// referenceCall is one tool call that the retained reference server recorded.
type referenceCall struct {
	Case      string          `json:"case"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Result    referenceResult `json:"result"`
}

type referenceResult struct {
	IsError bool `json:"is_error"`
	Content []struct {
		Text any `json:"text"`
	} `json:"content"`
}

func referenceCalls(t *testing.T) []referenceCall {
	t.Helper()
	file, err := os.Open("testdata/reference-calls.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := file.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	stream, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var calls []referenceCall
	if err := json.NewDecoder(stream).Decode(&calls); err != nil {
		t.Fatal(err)
	}
	return calls
}

// TestToolsReturnTheRecordedResults compares each tool with the recorded
// results of the reference server, which include its completions and references
// at chosen cursors. The record keeps the machine-readable values and no
// diagnostic wording.
func TestToolsReturnTheRecordedResults(t *testing.T) {
	t.Parallel()
	s, err := New(Options{Release: recordedRelease})
	if err != nil {
		t.Fatal(err)
	}
	called := map[string]bool{}
	for _, call := range referenceCalls(t) {
		called[call.Tool] = true
		t.Run(call.Case, func(t *testing.T) {
			t.Parallel()
			got := s.Call(t.Context(), call.Tool, call.Arguments)
			if got.IsError != call.Result.IsError {
				t.Fatalf("Call() error flag = %v, want %v: %s", got.IsError, call.Result.IsError, got.Text)
			}
			if got.IsError {
				return
			}
			if diff := cmp.Diff(call.Result.Content[0].Text, recordedText(got.Text)); diff != "" {
				t.Errorf("Call() result (-recorded +got):\n%s", diff)
			}
		})
	}
	for name := range handlers() {
		if !called[name] {
			t.Errorf("tool %s has no recorded call", name)
		}
	}
}

// recordedText projects a tool text as the recorder did. JSON text keeps its
// machine values, YAML text keeps a mapping or sequence, and prose has none.
func recordedText(text string) any {
	var document any
	if json.Unmarshal([]byte(text), &document) == nil {
		return withoutWording(document, false)
	}
	if yaml.Unmarshal([]byte(text), &document) != nil {
		return nil
	}
	switch document.(type) {
	case map[string]any, []any:
		raw, err := json.Marshal(document)
		if err != nil {
			return err
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		return value
	}
	return nil
}

func withoutWording(value any, diagnostic bool) any {
	switch value := value.(type) {
	case []any:
		for i, item := range value {
			value[i] = withoutWording(item, diagnostic)
		}
	case map[string]any:
		for key, item := range value {
			switch key {
			case "message", "detail", "msg":
				if diagnostic {
					delete(value, key)
					continue
				}
			case "payload":
				continue
			}
			value[key] = withoutWording(item, key == "diagnostics" || key == "source_diagnostics" || key == "advisories")
		}
	}
	return value
}
