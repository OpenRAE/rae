package parity

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRedirectedRequestStaysAtItsOrigin(t *testing.T) {
	first := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://testserver/snapshot/", http.NoBody)
	first.Header.Set("X-Test", "kept")
	first.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("body")), nil }
	next, err := redirected(first, "/snapshot?x=1")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(next.Body)
	if err != nil || string(body) != "body" || next.URL.String() != "http://testserver/snapshot?x=1" || next.Method != http.MethodPost || next.Header.Get("X-Test") != "kept" {
		t.Errorf("redirected request = %s %s %q, %v", next.Method, next.URL, body, err)
	}
	if _, err := redirected(first, "https://other.example/snapshot"); err == nil {
		t.Error("a redirect to another origin was followed")
	}
	first.GetBody, first.Body = nil, io.NopCloser(strings.NewReader("consumed"))
	if _, err := redirected(first, "/snapshot"); err == nil {
		t.Error("a request with a consumed body was repeated")
	}
}
