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

// These special-use networks supplement the standard library's private and
// global-unicast checks. Construct prefixes once for all DNS results.
var documentationExcludedNetworks = [...]netip.Prefix{ //nolint:gochecknoglobals // Fixed link policy data.
	netip.PrefixFrom(netip.AddrFrom4([4]byte{}), 8),                             // This network.
	netip.PrefixFrom(netip.AddrFrom4([4]byte{100, 64}), 10),                     // Shared address space.
	netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 0, 0}), 24),                   // IETF protocol assignments.
	netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 0, 2}), 24),                   // Documentation.
	netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18}), 15),                     // Benchmarking.
	netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 51, 100}), 24),                // Documentation.
	netip.PrefixFrom(netip.AddrFrom4([4]byte{203, 0, 113}), 24),                 // Documentation.
	netip.PrefixFrom(netip.AddrFrom4([4]byte{240}), 4),                          // Reserved.
	netip.PrefixFrom(netip.AddrFrom16([16]byte{}), 96),                          // IPv4-compatible addresses.
	netip.PrefixFrom(netip.AddrFrom16([16]byte{0, 0x64, 0xff, 0x9b}), 96),       // Address translation.
	netip.PrefixFrom(netip.AddrFrom16([16]byte{0, 0x64, 0xff, 0x9b, 0, 1}), 48), // Local address translation.
	netip.PrefixFrom(netip.AddrFrom16([16]byte{1}), 64),                         // Discard-only network.
	netip.PrefixFrom(netip.AddrFrom16([16]byte{0x20, 1, 0x0d, 0xb8}), 32),       // Documentation.
	netip.PrefixFrom(netip.AddrFrom16([16]byte{0x20, 2}), 16),                   // 6to4 transition.
}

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
	for _, block := range documentationExcludedNetworks {
		if block.Contains(address) {
			return false
		}
	}
	return true
}
