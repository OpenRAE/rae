package governance

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"
)

type docsRoundTrip func(*http.Request) (*http.Response, error)

func (roundTrip docsRoundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

func TestNativeDocumentationHTTPStatus(t *testing.T) {
	for _, test := range []struct {
		name      string
		statuses  []int
		wantError string
	}{
		{name: "HEAD accepted", statuses: []int{http.StatusOK}},
		{name: "GET fallback", statuses: []int{http.StatusMethodNotAllowed, http.StatusNoContent}},
		{name: "unreachable fallback", statuses: []int{http.StatusForbidden, 0},
			wantError: "external documentation link could not be reached through a public HTTP connection"},
		{name: "missing page", statuses: []int{http.StatusNotFound}, wantError: "external documentation link returned Not Found"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var methods []string
			client := &http.Client{Transport: docsRoundTrip(func(request *http.Request) (*http.Response, error) {
				status := test.statuses[len(methods)]
				methods = append(methods, request.Method)
				if status == 0 {
					return nil, errors.New("fixture transport failure")
				}
				return &http.Response{StatusCode: status, Body: http.NoBody}, nil
			})}
			message := ""
			if err := checkPublicHTTPLink(t.Context(), client, "https://example.invalid/guide"); err != nil {
				message = err.Error()
			}
			if message != test.wantError {
				t.Fatalf("link check error = %q, want %q", message, test.wantError)
			}
			if want := []string{http.MethodHead, http.MethodGet}[:len(test.statuses)]; !slices.Equal(methods, want) {
				t.Fatalf("methods = %v, want %v", methods, want)
			}
		})
	}
}

func TestNativeDocumentationCredentialsAreRefused(t *testing.T) {
	if err := checkPublicHTTPLink(t.Context(), &http.Client{}, "https://user@example.invalid/"); err == nil || !strings.Contains(err.Error(), "unsafe URL") {
		t.Fatalf("credentialed URL was not refused: %v", err)
	}
}

func TestNativeDocumentationRedirectRules(t *testing.T) {
	client := publicDocumentationClient()
	request := &http.Request{URL: &url.URL{Scheme: "https", Host: "example.invalid"}, Header: make(http.Header)}
	request.Header.Set("Referer", "https://previous.invalid/")
	if err := client.CheckRedirect(request, []*http.Request{request}); err != nil || request.Header.Get("Referer") != "" {
		t.Fatalf("public redirect must drop the referrer, got %v and %v", err, request.Header)
	}
	if err := client.CheckRedirect(request, make([]*http.Request, 5)); err == nil {
		t.Fatal("excessive redirects were accepted")
	}
	request.URL.User = url.User("fixture")
	if err := client.CheckRedirect(request, nil); err == nil {
		t.Fatal("redirect containing credentials was accepted")
	}
}

func TestNativeDocumentationExternalLinkBudget(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	destinations := map[string]string{}
	for index := range 513 {
		destinations[fmt.Sprintf("https://example.invalid/%d", index)] = nativeHome
	}
	if found := checkPublicHTTPLinks(ctx, destinations); len(found) != 1 || !strings.Contains(found[0].Message, "link count") {
		t.Fatalf("expected a link count finding, got %v", found)
	}
	if found := checkPublicHTTPLinks(ctx, map[string]string{"https://example.invalid/": nativeHome}); len(found) != 2 || !strings.Contains(found[1].Message, "time limit") {
		t.Fatalf("expected a timeout finding after the request failure, got %v", found)
	}
}

func TestNativeDocumentationPublicIPRanges(t *testing.T) {
	for address, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700:4700::1111": true,
		"0.1.2.3": false, "127.0.0.1": false, "10.0.0.1": false, "100.64.0.1": false,
		"192.0.0.1": false, "192.0.2.1": false, "198.18.0.1": false, "198.51.100.1": false,
		"203.0.113.1": false, "240.0.0.1": false,
		"::1": false, "::2": false, "64:ff9b::a00:1": false, "64:ff9b:1::1": false,
		"100::1": false, "2001:db8::1": false, "2002::1": false,
	} {
		if got := publicDocumentationIP(netip.MustParseAddr(address)); got != want {
			t.Errorf("publicDocumentationIP(%s) = %v, want %v", address, got, want)
		}
	}
}
