package governance

import (
	"context"
	"encoding/json"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const nativeDocsConfig = "docs/site/hugo.toml"
const nativeSearchIndex = "searchindex.json"
const nativeSitemap = "sitemap.xml"
const nativeRouteRule = "public-docs-output-route"
const nativeSearchRule = "public-docs-search-index"
const nativeSitemapRouteRule = "public-docs-sitemap-route"
const nativeHome = "index.html"

var nativePageRoute = regexp.MustCompile(`^[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*\.html$`)

type nativeDocSite struct {
	repo      *repository
	output    string
	base      *url.URL
	pages     []string
	assets    map[string]string
	redirects map[string]string
}

func newNativeDocSite(r *repository, root, output string, entries []documentationEntry, sources []string) (*nativeDocSite, error) {
	if output == "." || output == root || strings.HasPrefix(output, root+"/") {
		return nil, policyInputError("documentation output must be outside the public source tree")
	}
	if resolved, err := r.resolve(output); err != nil || resolved != output {
		return nil, policyInputError("documentation output must not use a symbolic link")
	}
	source, err := r.readLimit(nativeDocsConfig, publicSourceLimit)
	if err != nil {
		return nil, err
	}
	var config struct {
		Base string `toml:"baseURL"`
	}
	if toml.Unmarshal(source, &config) != nil {
		return nil, policyInputError("invalid documentation site configuration")
	}
	base, err := url.Parse(config.Base)
	if err != nil || !nativeHTTPURL(base) || !strings.HasSuffix(base.Path, "/") || base.RawQuery != "" || base.Fragment != "" {
		return nil, policyInputError("invalid documentation base URL")
	}
	pages, _ := publicSourceRoutes(root, sources)
	site := &nativeDocSite{repo: r, output: output, base: base, pages: pages,
		assets: map[string]string{}, redirects: map[string]string{
			"genindex.html": nativeHome, "py-modindex.html": "api/index.html",
		}}
	for _, entry := range entries {
		route := strings.TrimPrefix(entry.name, root+"/")
		if entry.info.Mode().IsRegular() && strings.HasPrefix(route, "_static/") && !nativeHTML(route) {
			site.assets[route] = entry.name
		}
	}
	for _, redirect := range publicRedirects() {
		site.redirects[redirect[0]+".html"] = redirect[1]
	}
	return site, nil
}

func nativeHTML(route string) bool {
	extension := strings.ToLower(path.Ext(route))
	return extension == ".html" || extension == ".htm"
}

func (site *nativeDocSite) check(ctx context.Context, remote bool) []Finding {
	output, findings := site.inventory()
	if len(findings) != 0 {
		return findings
	}
	findings = append(findings, site.checkSearch()...)
	findings = append(findings, site.checkSitemap()...)
	for route, target := range site.redirects {
		if err := nativeRedirectOutput(site.repo, path.Join(site.output, route), target); err != nil {
			findings = append(findings, finding("public-docs-redirect-output", err.Error(), route))
		}
	}
	if len(findings) == 0 {
		findings = append(findings, site.checkLinks(ctx, output, remote)...)
	}
	sortFindings(findings)
	return findings
}

func (site *nativeDocSite) inventory() (map[string]bool, []Finding) {
	required := map[string]bool{nativeSearchIndex: true, nativeSitemap: true, "search.html": true}
	for _, route := range site.pages {
		required[route] = true
	}
	for route := range site.redirects {
		required[route] = true
	}
	for route := range site.assets {
		required[route] = true
	}
	files := map[string]bool{}
	findings := []Finding{}
	entries, err := documentationEntries(site.repo, site.output)
	if err != nil {
		return files, []Finding{finding(nativeRouteRule, "cannot inspect the generated site", site.output)}
	}
	for _, entry := range entries {
		route := strings.TrimPrefix(entry.name, site.output+"/")
		if entry.info.IsDir() {
			continue
		}
		if !entry.info.Mode().IsRegular() {
			findings = append(findings, finding(nativeRouteRule, "generated site contains a non-regular file", route))
			continue
		}
		files[route] = true
		findings = append(findings, site.checkAsset(route, required[route])...)
	}
	for route := range required {
		if !files[route] {
			findings = append(findings, finding(nativeRouteRule, "required documentation output is missing", route))
		}
	}
	sortFindings(findings)
	return files, findings
}

func (site *nativeDocSite) checkAsset(route string, required bool) []Finding {
	source := site.assets[route]
	if !required && (strings.HasPrefix(route, "_downloads/") || strings.HasPrefix(route, "_images/")) && !nativeHTML(route) {
		// Former Sphinx asset addresses may carry a byte-identical public copy.
		return site.checkLegacyAsset(route)
	}
	if !required {
		return []Finding{finding(nativeRouteRule, "generated file has no public source", route)}
	}
	if source != "" && !site.sameAsset(route, source) {
		return []Finding{finding("public-docs-output-asset", "generated asset differs from its public source", route)}
	}
	return nil
}

func (site *nativeDocSite) checkLegacyAsset(route string) []Finding {
	for _, source := range site.assets {
		if path.Base(route) == path.Base(source) && site.sameAsset(route, source) {
			return nil
		}
	}
	return []Finding{finding("public-docs-output-asset", "legacy asset has no byte-identical public source", route)}
}

func (site *nativeDocSite) sameAsset(route, source string) bool {
	want, wantErr := publicFileDigest(site.repo, source)
	actual, actualErr := publicFileDigest(site.repo, path.Join(site.output, route))
	return wantErr == nil && actualErr == nil && want == actual
}

func (site *nativeDocSite) checkSearch() []Finding {
	name := path.Join(site.output, nativeSearchIndex)
	data, err := site.repo.readLimit(name, publicIndexLimit)
	var records []struct {
		Route string `json:"route"`
		Title string `json:"title"`
	}
	if err != nil || json.Unmarshal(data, &records) != nil {
		return []Finding{finding(nativeSearchRule, "invalid documentation search index", nativeSearchIndex)}
	}
	routes := make([]string, 0, len(records))
	for _, record := range records {
		if !nativePageRoute.MatchString(record.Route) {
			return []Finding{finding(nativeSearchRule, "search index contains an unsafe page route", nativeSearchIndex)}
		}
		if record.Title == "" {
			return []Finding{finding(nativeSearchRule, "search index page is missing a title", record.Route)}
		}
		routes = append(routes, record.Route)
	}
	slices.Sort(routes)
	if !slices.Equal(routes, site.pages) {
		return []Finding{finding(nativeSearchRule, "search index differs from the public page inventory", nativeSearchIndex)}
	}
	return nil
}

func (site *nativeDocSite) checkSitemap() []Finding {
	data, err := site.repo.readLimit(path.Join(site.output, nativeSitemap), publicIndexLimit)
	if err != nil {
		return []Finding{finding("public-docs-sitemap", "invalid documentation sitemap", nativeSitemap)}
	}
	document, err := parsePolicyXML(data)
	if err != nil {
		return []Finding{finding("public-docs-sitemap", "invalid documentation sitemap", nativeSitemap)}
	}
	found := map[string]bool{}
	results := []Finding{}
	for _, location := range document.elements("*", "loc", true) {
		target, err := url.Parse(location.text.String())
		if err != nil || !nativeHTTPURL(target) || target.RawQuery != "" || target.Fragment != "" {
			results = append(results, finding(nativeSitemapRouteRule, "sitemap location is invalid", nativeSitemap))
			continue
		}
		page, local := site.localRoute(target)
		if !local {
			results = append(results, finding(nativeSitemapRouteRule, "sitemap location leaves the documentation site", nativeSitemap))
			continue
		}
		if slices.Contains(site.pages, page) {
			found[page] = true
		} else if site.redirects[page] == "" && page != "search.html" {
			results = append(results, finding(nativeSitemapRouteRule, "sitemap route has no public source", page))
		}
	}
	for _, route := range site.pages {
		if !found[route] {
			results = append(results, finding(nativeSitemapRouteRule, "sitemap omits a public page", route))
		}
	}
	return results
}
