package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// recorder copies the server output so the test can inspect every frame.
type recorder struct {
	mu     sync.Mutex
	copied bytes.Buffer
	next   io.WriteCloser
}

func (r *recorder) Write(data []byte) (int, error) {
	r.mu.Lock()
	r.copied.Write(data)
	r.mu.Unlock()
	return r.next.Write(data)
}

func (r *recorder) Close() error { return r.next.Close() }

// TestStandardOutputCarriesOnlyTheProtocol runs the executable entry point
// with a client and checks that each output line is a JSON-RPC message and
// that a normal session writes no log record.
func TestStandardOutputCarriesOnlyTheProtocol(t *testing.T) {
	clientIn, serverOut := io.Pipe()
	serverIn, clientOut := io.Pipe()
	out := &recorder{next: serverOut}
	var errOut bytes.Buffer
	status := make(chan int, 1)
	go func() { status <- run(serverIn, out, &errOut) }()
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(t.Context(), &sdk.IOTransport{Reader: clientIn, Writer: clientOut}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = session.CallTool(t.Context(), &sdk.CallToolParams{Name: "sdl_overview"}); err != nil {
		t.Fatal(err)
	}
	if _, err = session.CallTool(t.Context(), &sdk.CallToolParams{Name: "sdl_validate", Arguments: map[string]any{"sdl_content": 5}}); err != nil {
		t.Fatal(err)
	}
	_ = session.Close()
	select {
	case code := <-status:
		if code != 0 {
			t.Fatalf("status = %d", code)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("server did not stop when the client closed the session")
	}
	out.mu.Lock()
	defer out.mu.Unlock()
	scanner := bufio.NewScanner(&out.copied)
	scanner.Buffer(nil, 16<<20)
	frames := 0
	for scanner.Scan() {
		var frame struct {
			Version string `json:"jsonrpc"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &frame); err != nil || frame.Version != "2.0" {
			t.Fatalf("output line is not a JSON-RPC message: %.80q", scanner.Text())
		}
		frames++
	}
	if frames < 3 {
		t.Fatalf("frames = %d", frames)
	}
	if errOut.Len() != 0 {
		t.Fatalf("a normal session wrote log records: %q", errOut.String())
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("do-not-disclose-42") }
func (brokenReader) Close() error             { return nil }

type discard struct{}

func (discard) Write(data []byte) (int, error) { return len(data), nil }
func (discard) Close() error                   { return nil }

// TestTransportFailureExitsOne logs one value-free record and returns 1.
func TestTransportFailureExitsOne(t *testing.T) {
	var errOut bytes.Buffer
	if code := run(brokenReader{}, discard{}, &errOut); code != 1 {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(errOut.String(), "unexpected error") || strings.Contains(errOut.String(), "do-not-disclose-42") {
		t.Fatalf("records = %q", errOut.String())
	}
}
