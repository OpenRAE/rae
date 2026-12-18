package httpapi

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func framingHandler(calls *atomic.Int32) *Handler {
	state := &handlerState{security: DefaultSecurity(), owner: control.OwnerDescription{Supervision: control.Supervision{Execution: time.Second}}, lanes: map[string]chan struct{}{readLane: make(chan struct{}, 1)}}
	state.security.MaxRequestBytes = 128
	state.routes = []route{{method: http.MethodPost, path: "/probe", public: true, lane: readLane, run: func(_ routeContext, _ *http.Request, body []byte) (any, string, int, error) {
		calls.Add(1)
		return map[string]int{"bytes": len(body)}, "", 200, nil
	}}}
	return &Handler{state: state}
}

func TestServedBodyLimitCountsStreamedBytesBeforeEndpoint(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(framingHandler(&calls))
	t.Cleanup(server.Close)
	for _, row := range []struct{ size, status int }{{128, 200}, {129, 413}} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/probe", strings.NewReader(strings.Repeat("x", row.size)))
		if err != nil {
			t.Fatal(err)
		}
		request.ContentLength = -1
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_, readErr := io.Copy(io.Discard, response.Body)
		closeErr := response.Body.Close()
		if readErr != nil || closeErr != nil || response.StatusCode != row.status || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("streamed size=%d: status=%d read=%v close=%v", row.size, response.StatusCode, readErr, closeErr)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("overflow reached endpoint: calls=%d", calls.Load())
	}
}

func TestServerRejectsConflictingFramingBeforeEndpoint(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(framingHandler(&calls))
	t.Cleanup(server.Close)
	connection, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	if _, err = fmt.Fprint(connection, "POST /probe HTTP/1.1\r\nHost: localhost\r\nContent-Length: 1\r\nContent-Length: 2\r\nConnection: close\r\n\r\nx"); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(connection), nil)
	if err != nil {
		t.Fatal(err)
	}
	if closeErr := response.Body.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if response.StatusCode != http.StatusBadRequest || calls.Load() != 0 {
		t.Fatalf("malformed framing reached endpoint: status=%d calls=%d", response.StatusCode, calls.Load())
	}
}
