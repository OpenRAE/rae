package governance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNativeDocumentationOutput(t *testing.T) {
	const asset = "_static/theme.css"
	const legacyAsset = "_downloads/old/theme.css"
	const css = "body {color: black}"
	tests := []struct {
		name        string
		change      func(map[string]string)
		findingPath string
	}{
		{name: "verified site"},
		{
			name:        "missing source route",
			change:      func(files map[string]string) { delete(files, "site/guides/python.html") },
			findingPath: "guides/python.html",
		},
		{
			name: "broken local fragment",
			change: func(files map[string]string) {
				files["site/index.html"] = `<a href="guides/cli.html#missing">CLI guide</a>`
			},
			findingPath: "index.html",
		},
		{
			name: "changed redirect destination",
			change: func(files map[string]string) {
				files["site/explain/getting-started.html"] = `<meta http-equiv="refresh" content="0; url=../research.html">`
			},
			findingPath: "explain/getting-started.html",
		},
		{
			name: "changed module index destination",
			change: func(files map[string]string) {
				files["site/py-modindex.html"] = `<meta http-equiv="refresh" content="0; url=index.html">`
			},
			findingPath: "py-modindex.html",
		},
		{
			name: "redirect destination has the expected prefix",
			change: func(files map[string]string) {
				files["site/genindex.html"] = `<meta http-equiv="refresh" content="0; url=index.html-missing"><a href="index.html">Index</a>`
			},
			findingPath: "genindex.html",
		},
		{
			name: "unsafe search route",
			change: func(files map[string]string) {
				files["site/searchindex.json"] = `[{"route":"javascript:example.html","title":"Guide"}]`
			},
			findingPath: nativeSearchIndex,
		},
		{
			name: "extra asset",
			change: func(files map[string]string) {
				files["site/_static/internal.txt"] = "Example private artifact"
			},
			findingPath: "_static/internal.txt",
		},
		{
			name: "identical legacy asset",
			change: func(files map[string]string) {
				files["docs/public/"+asset], files["site/"+asset], files["site/"+legacyAsset] = css, css, css
			},
		},
		{
			name: "changed public asset",
			change: func(files map[string]string) {
				files["docs/public/"+asset], files["site/"+asset] = css, "corrupted"
			},
			findingPath: asset,
		},
		{
			name: "changed legacy asset",
			change: func(files map[string]string) {
				files["docs/public/"+asset], files["site/"+asset], files["site/"+legacyAsset] = css, css, "corrupted"
			},
			findingPath: legacyAsset,
		},
		{
			name: "sitemap escapes the site",
			change: func(files map[string]string) {
				files["site/sitemap.xml"] = strings.ReplaceAll(files["site/sitemap.xml"], "openrae.github.io", "different.invalid")
			},
			findingPath: nativeSitemap,
		},
		{
			name: "sitemap lists an unpublished page",
			change: func(files map[string]string) {
				files["site/sitemap.xml"] = strings.Replace(files["site/sitemap.xml"], "/guides/python.html", "/unpublished.html", 1)
			},
			findingPath: "unpublished.html",
		},
		{
			name: "sitemap lists a URL with a query",
			change: func(files map[string]string) {
				files["site/sitemap.xml"] = strings.Replace(files["site/sitemap.xml"], "/guides/python.html", "/guides/python.html?ref=preview", 1)
			},
			findingPath: nativeSitemap,
		},
		{
			name:        "invalid sitemap XML",
			change:      func(files map[string]string) { files["site/sitemap.xml"] = `<urlset>` },
			findingPath: nativeSitemap,
		},
		{
			name:        "invalid search JSON",
			change:      func(files map[string]string) { files["site/searchindex.json"] = `[{` },
			findingPath: nativeSearchIndex,
		},
		{
			name:        "search page lacks a title",
			change:      func(files map[string]string) { files["site/searchindex.json"] = `[{"route":"index.html"}]` },
			findingPath: nativeHome,
		},
		{
			name:        "search omits the public pages",
			change:      func(files map[string]string) { files["site/searchindex.json"] = `[]` },
			findingPath: nativeSearchIndex,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := nativeDocumentationFixture(t)
			if tt.change != nil {
				tt.change(files)
			}
			report := checkNativeDocumentation(t, files, "public-docs")
			if tt.findingPath == "" {
				if report.ExitCode != 0 {
					t.Fatalf("valid site failed: %v", report.Findings)
				}
				return
			}
			requireNativeDocumentationFinding(t, report, tt.findingPath)
		})
	}
}

func TestNativeDocumentationLinkTargets(t *testing.T) {
	for _, target := range []string{"ftp://different.invalid/file", "javascript:example", "../outside.html", "guides/missing.html", "%ZZ"} {
		t.Run(target, func(t *testing.T) {
			files := nativeDocumentationFixture(t)
			files["site/index.html"] = fmt.Sprintf(`<a href=%q>Target</a>`, target)
			report := checkNativeDocumentation(t, files, "public-docs")
			requireNativeDocumentationFinding(t, report, nativeHome)
		})
	}
	files := nativeDocumentationFixture(t)
	files["site/index.html"] = `<a href="mailto:docs@example.invalid">Mail</a><a href="https://github.com/OpenRAE/rae/tree/main">Source</a><a href="/rae">Home</a>`
	if report := checkNativeDocumentation(t, files, publicDocsLinksCheck); report.ExitCode != 0 {
		t.Fatalf("valid handles and repository links failed: %v", report.Findings)
	}
}

func TestNativeDocumentationConfigurationRefusesUnsafeOutput(t *testing.T) {
	for _, test := range []struct {
		name   string
		config string
		output string
		want   string
	}{
		{name: "malformed TOML", config: "[invalid", output: "site", want: "site configuration"},
		{name: "relative base", config: `baseURL="/rae/"`, output: "site", want: "base URL"},
		{name: "output in source tree", output: "docs/public", want: "outside the public source tree"},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := nativeDocumentationFixture(t)
			if test.config != "" {
				files[nativeDocsConfig] = test.config
			}
			root := seedRepositoryReference(t, repositoryReference{Files: files})
			_, err := Check(t.Context(), Request{Tool: "public-docs", Root: root, OutputRoot: test.output})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("output check error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestNativeDocumentationOutputRefusesSymlinks(t *testing.T) {
	files := nativeDocumentationFixture(t)
	root := seedRepositoryReference(t, repositoryReference{Files: files})
	const alias = "link.html"
	if err := os.Symlink("index.html", filepath.Join(root, "site", alias)); err != nil {
		t.Fatal(err)
	}
	report, err := Check(t.Context(), Request{Tool: "public-docs", Root: root, OutputRoot: "site"})
	if err != nil {
		t.Fatal(err)
	}
	requireNativeDocumentationFinding(t, report, alias)
	if linkErr := os.Symlink(t.TempDir(), filepath.Join(root, "linked-site")); linkErr != nil {
		t.Fatal(linkErr)
	}
	report, err = Check(t.Context(), Request{Tool: "public-docs", Root: root, OutputRoot: "linked-site"})
	if err != nil {
		t.Fatal(err)
	}
	requireNativeDocumentationFinding(t, report, "linked-site")
}

func TestNativeDocumentationSourceRefusesUnsafeRoute(t *testing.T) {
	files := nativeDocumentationFixture(t)
	const source = "docs/public/javascript:example.md"
	files[source] = "# Guide\n"
	root := seedRepositoryReference(t, repositoryReference{Files: files})
	report, err := Check(t.Context(), Request{Tool: "public-docs", Root: root})
	if err != nil {
		t.Fatal(err)
	}
	requireNativeDocumentationFinding(t, report, source)
}

func TestNativeDocumentationExternalLinksRefuseLocalConnections(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	files := nativeDocumentationFixture(t)
	files["site/index.html"] = fmt.Sprintf(`<a href=%q>Private endpoint</a>`, server.URL)

	report := checkNativeDocumentation(t, files, publicDocsLinksCheck)
	requireNativeDocumentationFinding(t, report, "index.html")
	if count := calls.Load(); count != 0 {
		t.Fatalf("the link checker made %d private requests", count)
	}
}

func nativeDocumentationFixture(t *testing.T) map[string]string {
	t.Helper()
	fixture := readReference[struct{ Base map[string]string }](t, "public-docs-reference")
	files := fixture.Base
	for _, redirect := range publicRedirects() {
		files["site/"+redirect[0]+".html"] = `<meta http-equiv="refresh" content="0; url=` + redirect[1] + `">`
	}
	files["docs/site/hugo.toml"] = "baseURL = \"https://openrae.github.io/rae/\"\n"

	routes := []string{}
	for name := range files {
		if source, ok := strings.CutPrefix(name, "docs/public/"); ok && path.Ext(source) == ".md" {
			routes = append(routes, strings.TrimSuffix(source, ".md")+".html")
		}
	}
	slices.Sort(routes)

	var sitemap strings.Builder
	sitemap.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	index := []map[string]string{}
	for _, route := range routes {
		files["site/"+route] = `<h1 id="guide">Guide</h1>`
		fmt.Fprintf(&sitemap, "<url><loc>https://openrae.github.io/rae/%s</loc></url>", route)
		index = append(index, map[string]string{"route": route, "title": "Guide", "text": "Public text"})
	}
	sitemap.WriteString("</urlset>")
	files["site/sitemap.xml"] = sitemap.String()
	encoded, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	files["site/searchindex.json"] = string(encoded)
	files["site/genindex.html"] = `<meta http-equiv="refresh" content="0; url=index.html">`
	files["site/py-modindex.html"] = `<meta http-equiv="refresh" content="0; url=api/index.html">`
	files["site/search.html"] = `<h1>Search</h1>`
	files["site/index.html"] = `<a href="/rae/guides/cli.html#guide">CLI guide</a>`
	return files
}

func checkNativeDocumentation(t *testing.T, files map[string]string, tool string) Report {
	t.Helper()
	root := seedRepositoryReference(t, repositoryReference{Files: files})
	report, err := Check(t.Context(), Request{Tool: tool, Root: root, OutputRoot: "site"})
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func requireNativeDocumentationFinding(t *testing.T, report Report, relativePath string) {
	t.Helper()
	if report.ExitCode != 0 && slices.ContainsFunc(report.Findings, func(f Finding) bool {
		return f.Path != nil && (*f.Path == relativePath || strings.HasSuffix(*f.Path, "/"+relativePath))
	}) {
		return
	}
	t.Fatalf("expected a refusal for %s, got exit %d: %v", relativePath, report.ExitCode, report.Findings)
}

func TestDocumentationOutputNeedsSiteConfiguration(t *testing.T) {
	for _, request := range []Request{{Tool: "public-docs", OutputRoot: "site"}, {Tool: publicDocsLinksCheck}} {
		files := nativeDocumentationFixture(t)
		delete(files, nativeDocsConfig)
		request.Root = seedRepositoryReference(t, repositoryReference{Files: files})
		report, err := Check(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Findings) != 1 || report.Findings[0].RuleID != "public-docs-output-root" {
			t.Errorf("%s findings = %+v", request.Tool, report.Findings)
		}
	}
}
