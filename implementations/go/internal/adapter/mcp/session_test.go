package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// serve sends all frames before the end of the input and returns each response.
func serve(t *testing.T, input string) []any {
	t.Helper()
	var output bytes.Buffer
	if err := server(t).Serve(t.Context(), io.NopCloser(strings.NewReader(input)), &output); err != nil {
		t.Fatal(err)
	}
	responses := []any{}
	decoder := json.NewDecoder(&output)
	for decoder.More() {
		var response any
		if err := decoder.Decode(&response); err != nil {
			t.Fatal(err)
		}
		responses = append(responses, response)
	}
	return responses
}

// TestSessionReference compares complete sessions with the released server.
func TestSessionReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/session.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]struct {
		Frames    []string `json:"frames"`
		Responses []any    `json:"responses"`
	}
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("the session fixture is empty")
	}
	for name, recorded := range cases {
		t.Run(name, func(t *testing.T) {
			got := serve(t, strings.Join(recorded.Frames, "\n")+"\n")
			if diff := cmp.Diff(recorded.Responses, got); diff != "" {
				t.Fatalf("responses (-reference +server):\n%s", diff)
			}
		})
	}
}

// TestSessionFrameLimit checks both sides of the bound. An oversized frame gives
// one parse error and ends the session.
func TestSessionFrameLimit(t *testing.T) {
	const prefix, suffix = `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"a":"`, `"}}` + "\n"
	ping := `{"jsonrpc":"2.0","id":2,"method":"ping"}` + "\n"
	padding := strings.Repeat("x", maxFrameBytes-len(prefix)-len(suffix))
	if got := serve(t, prefix+padding+suffix+ping); len(got) != 2 {
		t.Fatalf("a frame at the limit gave %v", got)
	}
	want := []any{map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": float64(codeParse), "message": "Parse error"}}}
	if diff := cmp.Diff(want, serve(t, prefix+padding+"x"+suffix+ping)); diff != "" {
		t.Fatal(diff)
	}
	if got := serve(t, strings.TrimSuffix(ping, "\n")); len(got) != 1 {
		t.Fatalf("a last frame without a line end gave %v", got)
	}
	if diff := cmp.Diff(want, serve(t, "{\"\xff\":1}\n")); diff != "" {
		t.Fatal(diff)
	}
}

// TestSessionRefusesAnOpenOversizedFrame keeps the input open after the first
// byte over the limit. The session must not wait for more input.
func TestSessionRefusesAnOpenOversizedFrame(t *testing.T) {
	reader, writer := io.Pipe()
	defer func() {
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
	}()
	var output bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- server(t).Serve(t.Context(), reader, &output) }()
	go func() {
		if _, err := io.WriteString(writer, strings.Repeat("x", maxFrameBytes+1)); err != nil && !errors.Is(err, io.ErrClosedPipe) {
			t.Error(err)
		}
	}()
	select {
	case err := <-done:
		if err != nil || !strings.Contains(output.String(), "Parse error") {
			t.Fatalf("session = %v, output %q", err, output.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the session waits after the frame limit")
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestSessionReportsStreamFailures(t *testing.T) {
	failure := errors.New("stream failure")
	if err := server(t).Serve(t.Context(), io.NopCloser(failingReader{failure}), io.Discard); !errors.Is(err, failure) {
		t.Fatalf("read failure = %v", err)
	}
	if err := server(t).Serve(t.Context(), io.NopCloser(strings.NewReader("{}\n")), failingWriter{failure}); !errors.Is(err, failure) {
		t.Fatalf("write failure = %v", err)
	}
}

func TestSessionStopsWithItsContext(t *testing.T) {
	reader, writer := io.Pipe()
	defer func() {
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
	}()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- server(t).Serve(ctx, reader, io.Discard) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("session error = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the session did not stop")
	}
}
