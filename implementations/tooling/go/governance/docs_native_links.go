package governance

import (
	"bytes"
	"context"
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

const nativeLinkRule = "public-docs-output-link"

type nativeDocPage struct {
	anchors map[string]bool
	links   []string
}

func nativeRedirectOutput(r *repository, name, target string) error {
	source, err := publicBoundedOutputText(r, name, publicRedirectLimit, "redirect page is missing or exceeds the inspection limit")
	if err != nil {
		return err
	}
	document, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return policyInputError("invalid redirect HTML")
	}
	failure := policyInputError("redirect page does not point to its curated public target")
	valid := false
	for node := range document.Descendants() {
		if node.Type != html.ElementNode || node.Data != "meta" || node.Namespace != "" {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(nativeMetaAttribute(node, "http-equiv")), "refresh") {
			continue
		}
		if valid || !nativeRefreshTarget(nativeMetaAttribute(node, "content"), target) {
			return failure
		}
		valid = true
	}
	if valid {
		return nil
	}
	return failure
}

func nativeMetaAttribute(node *html.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func nativeRefreshTarget(content, target string) bool {
	delay, destination, found := strings.Cut(content, ";")
	key, value, assigned := strings.Cut(strings.TrimSpace(destination), "=")
	return found && assigned && strings.TrimSpace(delay) == "0" &&
		strings.EqualFold(strings.TrimSpace(key), "url") && strings.TrimSpace(value) == target
}

func (site *nativeDocSite) readPages(output map[string]bool) (map[string]nativeDocPage, []Finding) {
	pages := map[string]nativeDocPage{}
	findings := []Finding{}
	for route := range output {
		if !nativeHTML(route) {
			continue
		}
		data, err := site.repo.readLimit(path.Join(site.output, route), publicIndexLimit)
		if err != nil {
			findings = append(findings, finding(nativeLinkRule, "cannot inspect generated HTML", route))
			continue
		}
		document, err := html.Parse(bytes.NewReader(data))
		if err != nil {
			findings = append(findings, finding(nativeLinkRule, "invalid generated HTML", route))
			continue
		}
		pages[route] = readNativeDocPage(document)
	}
	return pages, findings
}

func readNativeDocPage(document *html.Node) nativeDocPage {
	page := nativeDocPage{anchors: map[string]bool{}}
	for node := range document.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}
		for _, attribute := range node.Attr {
			switch {
			case attribute.Key == "id" || node.Data == "a" && attribute.Key == nameField:
				page.anchors[attribute.Val] = true
			case attribute.Key == "href" || attribute.Key == "src":
				page.links = append(page.links, attribute.Val)
			}
		}
	}
	return page
}

func (site *nativeDocSite) checkLinks(ctx context.Context, output map[string]bool, remote bool) []Finding {
	pages, findings := site.readPages(output)
	destinations := map[string]string{}
	for _, route := range slices.Sorted(maps.Keys(pages)) {
		pageURL := site.base.ResolveReference(&url.URL{Path: route})
		for _, link := range pages[route].links {
			target, problem := site.checkLink(pageURL, link, output, pages)
			if problem != "" {
				findings = append(findings, finding(nativeLinkRule, problem, route))
			}
			if remote && target != "" && destinations[target] == "" {
				destinations[target] = route
			}
		}
	}
	if remote && len(findings) == 0 {
		findings = append(findings, checkPublicHTTPLinks(ctx, destinations)...)
	}
	return findings
}

func (site *nativeDocSite) checkLink(pageURL *url.URL, raw string, output map[string]bool, pages map[string]nativeDocPage) (string, string) {
	link, err := url.Parse(raw)
	if err != nil || link.Opaque != "" && link.Scheme != "mailto" {
		return "", "invalid link URL"
	}
	if link.Scheme == "mailto" {
		return "", ""
	}
	target := pageURL.ResolveReference(link)
	if !nativeHTTPURL(target) {
		return "", "link uses an unsafe URL"
	}
	route, local := site.localRoute(target)
	if !local {
		if !link.IsAbs() && link.Host == "" {
			return "", "link leaves the documentation site path"
		}
		target.Fragment, target.RawFragment = "", ""
		if nativeOwnRepositoryLink(target) {
			return "", ""
		}
		return target.String(), ""
	}
	if !output[route] {
		return "", "link target is missing from the generated site: " + route
	}
	if target.Fragment != "" && nativeHTML(route) && !pages[route].anchors[target.Fragment] {
		return "", "link fragment is missing from the generated site: " + route
	}
	return "", ""
}

func (site *nativeDocSite) localRoute(target *url.URL) (string, bool) {
	if target.Host != site.base.Host || target.Scheme != site.base.Scheme {
		return "", false
	}
	if target.Path == strings.TrimSuffix(site.base.Path, "/") {
		return nativeHome, true
	}
	route, contained := strings.CutPrefix(target.Path, site.base.Path)
	if route == "" || strings.HasSuffix(route, "/") {
		route += nativeHome
	}
	return route, contained
}

func nativeOwnRepositoryLink(link *url.URL) bool {
	repository := strings.ToLower(link.Path)
	return link.Hostname() == "github.com" &&
		(repository == "/openrae/rae" || strings.HasPrefix(repository, "/openrae/rae/"))
}

func nativeHTTPURL(link *url.URL) bool {
	return link != nil && (link.Scheme == "https" || link.Scheme == "http") &&
		link.Hostname() != "" && link.User == nil && link.Opaque == ""
}
