package acquire

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// realClientServer serves the transfer cases over TLS. Each retry path fails
// once with its status.
func realClientServer(t *testing.T) (address, authority string) {
	t.Helper()
	var throttled, unavailable atomic.Bool
	small := func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }
	once := func(failed *atomic.Bool, status int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if failed.CompareAndSwap(false, true) {
				w.WriteHeader(status)
				return
			}
			small(w, r)
		}
	}
	routes := http.NewServeMux()
	routes.HandleFunc("/small", small)
	routes.HandleFunc("/retry429", once(&throttled, http.StatusTooManyRequests))
	routes.HandleFunc("/retry503", once(&unavailable, http.StatusServiceUnavailable))
	routes.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/small", http.StatusFound) })
	routes.HandleFunc("/plain", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://127.0.0.1/small")
		w.WriteHeader(http.StatusFound)
	})
	routes.HandleFunc("/oversize", func(w http.ResponseWriter, _ *http.Request) {
		// A flush removes the length, so only the received size can stop the client.
		_ = http.NewResponseController(w).Flush()
		_, _ = w.Write([]byte(strings.Repeat("x", 4096)))
	})
	routes.HandleFunc("/disconnect", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1024")
		_, _ = w.Write([]byte("partial"))
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	})
	routes.HandleFunc("/slow", func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	})
	server := httptest.NewUnstartedServer(routes)
	// Most download hosts offer HTTP/2 (#1475). The client must keep HTTP/1.1.
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)
	authority = filepath.Join(t.TempDir(), "authority.pem")
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(authority, certificate, 0o600); err != nil {
		t.Fatal(err)
	}
	return server.URL, authority
}

// TestRealClientKeepsTransferContract runs the qualified system client, not a
// replacement, against each transfer condition.
func TestRealClientKeepsTransferContract(t *testing.T) {
	if failure, err := preflight(context.Background()); err != nil || failure != "" {
		t.Skipf("this host has no qualified client: %s, %v", failure, err)
	}
	address, authority := realClientServer(t)
	tests := map[string]struct {
		path, authority, want string
		deadline              int
	}{
		"small":                {"/small", authority, reasonQualified, 0},
		"retry throttled":      {"/retry429", authority, reasonQualified, 0},
		"retry unavailable":    {"/retry503", authority, reasonQualified, 0},
		"secure redirect":      {"/redirect", authority, reasonQualified, 0},
		"plain redirect":       {"/plain", authority, "curl-transfer-failed", 0},
		"unknown length limit": {"/oversize", authority, "curl-size-limit-enforced", 0},
		"disconnect":           {"/disconnect", authority, "curl-transfer-failed", 0},
		"deadline":             {"/slow", authority, "curl-transfer-deadline", 1},
		"unknown authority":    {"/small", "", "curl-tls-rejected", 0},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			output := filepath.Join(t.TempDir(), "raw")
			got, err := transfer(context.Background(), transferSpec{url: address + tc.path, output: output, maxBytes: 1024, deadline: tc.deadline, budget: Generic, caCert: tc.authority})
			if err != nil || got != tc.want {
				t.Fatalf("transfer() = %q, %v; want %q", got, err, tc.want)
			}
			data, err := os.ReadFile(output) // #nosec G304 -- An output in this test's private temporary directory.
			if tc.want == reasonQualified && string(data) != "ok" || tc.want != reasonQualified && !os.IsNotExist(err) {
				t.Errorf("output = %q, %v", data, err)
			}
		})
	}
}
