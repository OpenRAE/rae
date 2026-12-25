package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
)

const keyRoot = "cli root"

// commandGroupKeys names the invocations that select no leaf command. Their
// standard output is a release identity, help text or empty.
var commandGroupKeys = []string{ //nolint:gochecknoglobals // Fixed inventory of the recorded command groups.
	keyRoot, "cli conformance", "cli processor", "cli runtime", "cli sdl", "cli semantic",
}

// groupStdout applies the recorder's projection of a command group. It keeps
// the release identity and drops help text.
func groupStdout(c Case, stdout []byte) any {
	if c.Key() == keyRoot && (slices.Contains(c.Args, "--version") || slices.Contains(c.Args, "-V")) {
		return strings.TrimSpace(string(stdout))
	}
	return nil
}

// mcpRegistry reads the tool list from a session of the production adapter.
func mcpRegistry(ctx context.Context, _ Case) (json.RawMessage, error) {
	server, err := mcpServer()
	if err != nil {
		return nil, err
	}
	requests := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"parity","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	if err = server.Serve(ctx, io.NopCloser(strings.NewReader(requests)), &output); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(&output)
	var initialized, listed struct {
		Result struct {
			Tools []map[string]any `json:"tools"`
		} `json:"result"`
	}
	if err = errors.Join(decoder.Decode(&initialized), decoder.Decode(&listed)); err != nil {
		return nil, err
	}
	tools := map[string]any{}
	for _, tool := range listed.Result.Tools {
		name, _ := tool[parameterNameKey].(string)
		if _, duplicate := tools[name]; name == "" || duplicate {
			return nil, errors.New("the tool list has an absent or repeated name")
		}
		tools[name] = schemaMachine(tool)
	}
	return json.Marshal(map[string]any{"tools": tools})
}

// redirected returns the request that the recording client sends after a
// temporary redirect. It keeps the method, headers and body.
func redirected(r *http.Request, location string) (*http.Request, error) {
	target, err := r.URL.Parse(location)
	if err != nil {
		return nil, err
	}
	if target.Host != r.URL.Host || r.GetBody == nil && r.Body != nil && r.Body != http.NoBody {
		return nil, errors.New("the recorded redirect leaves its origin or cannot repeat its body")
	}
	next := r.Clone(r.Context())
	next.URL = target
	if r.GetBody != nil {
		if next.Body, err = r.GetBody(); err != nil {
			return nil, err
		}
	}
	return next, nil
}
