package governance

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"time"
)

const nativeRemoteLinkRule = "public-docs-external-link"
const publicHTTPTimeout = 15 * time.Second

func checkPublicHTTPLinks(ctx context.Context, destinations map[string]string) []Finding {
	if len(destinations) > 512 {
		return []Finding{finding(nativeRemoteLinkRule, "the external link count exceeds the inspection limit", publicDocsRoot)}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	client := publicDocumentationClient()
	defer client.CloseIdleConnections()
	findings := []Finding{}
	for _, destination := range slices.Sorted(maps.Keys(destinations)) {
		if err := checkPublicHTTPLink(ctx, client, destination); err != nil {
			findings = append(findings, finding(nativeRemoteLinkRule, err.Error(), destinations[destination]))
		}
		if ctx.Err() != nil {
			findings = append(findings, finding(nativeRemoteLinkRule, "external link checking did not finish within its time limit", publicDocsRoot))
			break
		}
	}
	return findings
}

func checkPublicHTTPLink(ctx context.Context, client *http.Client, destination string) error {
	status, err := publicDocumentationHTTPStatus(ctx, client, http.MethodHead, destination)
	if err != nil {
		return err
	}
	if status == http.StatusForbidden || status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented {
		status, err = publicDocumentationHTTPStatus(ctx, client, http.MethodGet, destination)
		if err != nil {
			return err
		}
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return policyInputError("external documentation link returned " + http.StatusText(status))
	}
	return nil
}

func publicDocumentationHTTPStatus(ctx context.Context, client *http.Client, method, destination string) (int, error) {
	request, err := http.NewRequestWithContext(ctx, method, destination, http.NoBody)
	if err != nil || !nativeHTTPURL(request.URL) {
		return 0, policyInputError("external documentation link uses an unsafe URL")
	}
	request.Header.Set("User-Agent", "RAES documentation link check")
	response, err := client.Do(request)
	if err != nil {
		return 0, policyInputError("external documentation link could not be reached through a public HTTP connection")
	}
	_ = response.Body.Close()
	return response.StatusCode, nil
}

func publicDocumentationClient() *http.Client {
	transport := &http.Transport{
		DialContext:            dialPublicDocumentation,
		MaxResponseHeaderBytes: 64 * 1024,
		IdleConnTimeout:        publicHTTPTimeout,
		TLSHandshakeTimeout:    publicHTTPTimeout,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   publicHTTPTimeout,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= 5 || !nativeHTTPURL(request.URL) {
				return policyInputError("external documentation link has an unsafe or excessive redirect")
			}
			request.Header.Del("Referer")
			return nil
		},
	}
}

// dialPublicDocumentation validates the resolved addresses before dialing an
// address instead of the original host name. HTTP still verifies the host's
// TLS identity through the original request URL.
func dialPublicDocumentation(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(addresses) == 0 {
		return nil, policyInputError("external documentation link has no approved endpoint")
	}
	for _, endpoint := range addresses {
		if !publicDocumentationIP(endpoint.Unmap()) {
			return nil, policyInputError("external documentation link resolves to a non-public address")
		}
	}
	dialer := net.Dialer{Timeout: publicHTTPTimeout}
	var refused error
	for _, endpoint := range addresses {
		connection, err := dialer.DialContext(ctx, network, net.JoinHostPort(endpoint.Unmap().String(), port))
		if err == nil {
			return connection, nil
		}
		refused = errors.Join(refused, err)
	}
	return nil, refused
}

func publicDocumentationIP(address netip.Addr) bool {
	if !address.IsGlobalUnicast() || address.IsPrivate() || address.Zone() != "" {
		return false
	}
	for _, block := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001:db8::/32", "2002::/16",
	} {
		if netip.MustParsePrefix(block).Contains(address) {
			return false
		}
	}
	return true
}
