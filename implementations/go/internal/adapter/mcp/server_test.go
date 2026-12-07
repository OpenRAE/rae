package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/OpenRAE/rae/implementations/go/internal/app/authoring"
)

const sentinel = "do-not-disclose-42"

var testServer = sync.OnceValues(func() (*Server, error) { return New(Options{Release: "12.0.0"}) }) //nolint:gochecknoglobals // One immutable server per test binary; construction loads the packaged resources.

func server(t *testing.T) *Server {
	t.Helper()
	s, err := testServer()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// connect runs one session over pipes and returns a client session.
func connect(t *testing.T, s *Server) *sdk.ClientSession {
	t.Helper()
	clientIn, serverOut := io.Pipe()
	serverIn, clientOut := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, serverIn, serverOut) }()
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(ctx, &sdk.IOTransport{Reader: clientIn, Writer: clientOut}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := session.Close(); err != nil {
			t.Logf("session close: %v", err)
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Logf("session ended: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("server did not stop")
		}
	})
	return session
}

func text(t *testing.T, result *sdk.CallToolResult) string {
	t.Helper()
	if len(result.Content) != 1 {
		t.Fatalf("content items = %d", len(result.Content))
	}
	item, ok := result.Content[0].(*sdk.TextContent)
	if !ok {
		t.Fatalf("content is %T", result.Content[0])
	}
	return item.Text
}

// TestSessionInitializationKeepsTheServerIdentity checks the name, the
// instructions and the capabilities that a client sees.
func TestSessionInitializationKeepsTheServerIdentity(t *testing.T) {
	session := connect(t, server(t))
	init := session.InitializeResult()
	if init.ServerInfo.Name != "raes" || init.ServerInfo.Version != "12.0.0" {
		t.Fatalf("server info = %+v", init.ServerInfo)
	}
	if init.Instructions != instructions || !strings.HasSuffix(init.Instructions, "to check it.") || !strings.Contains(init.Instructions, "agentic environments") || !strings.Contains(init.Instructions, "authored scenario") {
		t.Fatal("instructions differ from the reference")
	}
	caps, err := json.Marshal(init.Capabilities)
	if err != nil {
		t.Fatal(err)
	}
	var advertised map[string]any
	if err = json.Unmarshal(caps, &advertised); err != nil {
		t.Fatal(err)
	}
	if !cmp.Equal(advertised, map[string]any{"prompts": map[string]any{}, "resources": map[string]any{}, "tools": map[string]any{}}) {
		t.Fatalf("capabilities = %s", caps)
	}
}

// TestToolListMatchesTheRecordedRegistry compares discovery with the frozen
// mcp-schema registry: names, input schemas and output schemas.
func TestToolListMatchesTheRecordedRegistry(t *testing.T) {
	matches, err := filepath.Glob("../../parity/testdata/cases/mcp-schema/registry/*.json")
	if err != nil || len(matches) != 1 {
		t.Fatal("missing recorded registry")
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Result struct {
			Tools map[string]any `json:"tools"`
		} `json:"result"`
	}
	if err = json.Unmarshal(raw, &recorded); err != nil {
		t.Fatal(err)
	}
	listed, err := connect(t, server(t)).ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]any{}
	for _, tool := range listed.Tools {
		encoded, err := json.Marshal(map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema, "outputSchema": tool.OutputSchema})
		if err != nil {
			t.Fatal(err)
		}
		var value any
		if err = json.Unmarshal(encoded, &value); err != nil {
			t.Fatal(err)
		}
		got[tool.Name] = withoutProse(value)
		if tool.Description == "" {
			t.Errorf("%s has no description", tool.Name)
		}
	}
	if len(got) != 31 {
		t.Fatalf("tools = %d, want 31", len(got))
	}
	if diff := cmp.Diff(recorded.Result.Tools, got); diff != "" {
		t.Fatalf("tool registry (-recorded +listed):\n%s", diff)
	}
}

// withoutProse drops the title and description keywords, as the recorder
// does. Property names are data, so a property map keeps every key.
func withoutProse(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		result := map[string]any{}
		for key, item := range typed {
			switch {
			case key == "properties":
				properties, _ := item.(map[string]any)
				kept := map[string]any{}
				for name, schema := range properties {
					kept[name] = withoutProse(schema)
				}
				result[key] = kept
			case key != "title" && key != "description":
				result[key] = withoutProse(item)
			}
		}
		return result
	case []any:
		for i, item := range typed {
			typed[i] = withoutProse(item)
		}
	}
	return value
}

// TestToolCallCarriesTheTextTwice checks the success shape: one text item
// and the same text in structuredContent.result.
func TestToolCallCarriesTheTextTwice(t *testing.T) {
	result, err := connect(t, server(t)).CallTool(t.Context(), &sdk.CallToolParams{Name: "sdl_overview"})
	if err != nil {
		t.Fatal(err)
	}
	structured, _ := result.StructuredContent.(map[string]any)
	if result.IsError || structured["result"] != text(t, result) || !strings.Contains(text(t, result), "SDL") {
		t.Fatalf("result = %+v", result)
	}
}

// TestArgumentErrorsNameFieldsWithoutValues covers issue #1543 over a real
// session: the exact text, and no rejected value in any tool's error.
func TestArgumentErrorsNameFieldsWithoutValues(t *testing.T) {
	session := connect(t, server(t))
	secret := map[string]any{"secret": sentinel}
	cases := []struct {
		tool      string
		arguments map[string]any
		want      string
	}{
		{"sdl_validate", map[string]any{"sdl_content": secret}, "Invalid arguments for tool sdl_validate: sdl_content: expected string (string_type)"},
		{"experiment_validate", map[string]any{"spec_content": secret}, "Invalid arguments for tool experiment_validate: spec_content: expected string (string_type)"},
		{"sdl_validate", map[string]any{"unexpected": sentinel}, "Invalid arguments for tool sdl_validate: sdl_content: expected string (missing)"},
	}
	for _, c := range cases {
		result, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: c.tool, Arguments: c.arguments})
		if err != nil {
			t.Fatal(err)
		}
		if !result.IsError || text(t, result) != c.want {
			t.Errorf("%s: %q", c.tool, text(t, result))
		}
	}
	for _, tool := range server(t).tools {
		if len(tool.properties) > 0 {
			checkValueFreeArgumentError(t, session, tool)
		}
	}
}

// checkValueFreeArgumentError refuses an object for every argument of one
// tool and checks that the text names each field and no value.
func checkValueFreeArgumentError(t *testing.T, session *sdk.ClientSession, tool tool) {
	t.Helper()
	arguments := map[string]any{}
	for _, item := range tool.properties {
		arguments[item.name] = map[string]any{"secret": sentinel}
	}
	result, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: tool.Name, Arguments: arguments})
	if err != nil {
		t.Fatal(err)
	}
	got := text(t, result)
	if !result.IsError || !strings.HasPrefix(got, "Invalid arguments for tool "+tool.Name+": ") {
		t.Errorf("%s: %q", tool.Name, got)
	}
	for _, item := range tool.properties {
		if !strings.Contains(got, item.name+": expected "+item.kind+" (") {
			t.Errorf("%s: %q does not name %s", tool.Name, got, item.name)
		}
	}
	for _, leaked := range []string{sentinel, "secret", "input_value", "input_type"} {
		if strings.Contains(got, leaked) {
			t.Errorf("%s: %q contains %q", tool.Name, got, leaked)
		}
	}
}

// TestUnknownToolIsAToolError keeps the reference outcome: an error result,
// not a protocol error.
func TestUnknownToolIsAToolError(t *testing.T) {
	result, err := connect(t, server(t)).CallTool(t.Context(), &sdk.CallToolParams{Name: "no_such_tool"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError || !strings.Contains(text(t, result), "Unknown tool: no_such_tool") {
		t.Fatalf("result = %+v", result)
	}
}

// TestToolBoundaryKeepsTheSchema checks the issue #1678 schema guard.
func TestToolBoundaryKeepsTheSchema(t *testing.T) {
	entry := server(t).byName["sdl_validate"]
	var names []string
	required := 0
	for _, item := range entry.properties {
		names = append(names, item.name)
		if item.required {
			required++
		}
	}
	if !cmp.Equal(names, []string{"sdl_content", "structural_only", "accept_migration_syntax"}) || required != 1 || !entry.properties[0].required {
		t.Fatalf("properties = %+v", entry.properties)
	}
}

// TestUnexpectedFailureIsFixedAndLoggedOnce covers the issue #1678 boundary:
// an error or a panic gives the fixed text and one value-free record.
func TestUnexpectedFailureIsFixedAndLoggedOnce(t *testing.T) {
	for name, failing := range map[string]handler{
		"error": func(context.Context, *authoring.Service, arguments) (string, error) { return "", errors.New(sentinel) },
		"panic": func(context.Context, *authoring.Service, arguments) (string, error) { panic(sentinel) },
	} {
		t.Run(name, func(t *testing.T) {
			var records bytes.Buffer
			s, err := New(Options{Release: "12.0.0", Logger: slog.New(slog.NewTextHandler(&records, nil))})
			if err != nil {
				t.Fatal(err)
			}
			s.byName["sdl_overview"].call = failing
			result := s.Call(t.Context(), "sdl_overview", nil)
			if !result.IsError || result.Text != internalError {
				t.Fatalf("result = %+v", result)
			}
			if strings.Count(records.String(), "\n") != 1 || strings.Contains(records.String(), sentinel) || !strings.Contains(records.String(), "sdl_overview") {
				t.Fatalf("records = %q", records.String())
			}
		})
	}
}

// TestOversizedInputIsATextRefusal keeps the 64 KiB tool input limit.
func TestOversizedInputIsATextRefusal(t *testing.T) {
	arguments, err := json.Marshal(map[string]any{"sdl_content": strings.Repeat("a", 230_000)})
	if err != nil {
		t.Fatal(err)
	}
	result := server(t).Call(t.Context(), "sdl_validate", arguments)
	if result.IsError || !strings.Contains(result.Text, "INPUT TOO LARGE") {
		t.Fatalf("result = %+v", result)
	}
}

// TestDecoderLimitsAreInvalidJSON covers the issue #1678 sweep: JSON beyond
// the decoder limits is invalid JSON, not an internal error. Nesting beyond
// the decoder depth needs more than the 64 KiB tool input limit.
func TestDecoderLimitsAreInvalidJSON(t *testing.T) {
	digits := strings.Repeat("9", 5000)
	scenario := "name: example\nnodes:\n  server: {type: compute}\n"
	for _, c := range []struct {
		tool      string
		arguments map[string]any
		want      string
	}{
		{"sdl_instantiate", map[string]any{"sdl_content": scenario, "parameters_json": digits}, "Invalid JSON in parameters_json"},
		{"sdl_compile", map[string]any{"sdl_content": scenario, "parameters_json": digits}, `"stage": "parameter_parsing"`},
		{"sdl_apply_edit", map[string]any{"sdl_content": scenario, "operation": "replace", "pointer": "/name", "value_json": digits}, "Invalid JSON in value_json"},
	} {
		arguments, err := json.Marshal(c.arguments)
		if err != nil {
			t.Fatal(err)
		}
		result := server(t).Call(t.Context(), c.tool, arguments)
		if result.IsError || !strings.Contains(result.Text, c.want) {
			t.Errorf("%s: %+v", c.tool, result)
		}
	}
}

// TestLargeFrameReachesTheToolLimit checks that a frame below the transport
// bound reaches the tool, which refuses the oversized input as text.
func TestLargeFrameReachesTheToolLimit(t *testing.T) {
	result, err := connect(t, server(t)).CallTool(t.Context(), &sdk.CallToolParams{Name: "sdl_summarize", Arguments: map[string]any{"sdl_content": strings.Repeat("\x01", 1<<20)}})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || !strings.Contains(text(t, result), "INPUT TOO LARGE") || maxFrameBytes < 6*(1<<20) {
		t.Fatalf("result = %+v", result)
	}
}
