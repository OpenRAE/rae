package governance

import (
	"context"
	"strings"

	"golang.org/x/text/cases"
)

const positioningReadme = "README.md"
const positioningConcepts = "docs/public/concepts.md"
const agenticEnvironment = "agentic environment"

const positioningLimit = 512_000
const positioningSurfaceRule = "project-positioning-surface"
const positioningFramingRule = "project-positioning-framing"
const positioningMetadataRule = "project-positioning-metadata"

func positioningPrimary() []string { return []string{positioningReadme, "docs/public/index.md"} }
func positioningSupporting() []string {
	return []string{"docs/public/quickstart.md", positioningConcepts, "docs/public/sdl/index.md", "docs/public/backends.md", "docs/public/research.md", "examples/README.md"}
}

func (c *checker) projectPositioning(ctx context.Context, r *repository) (Report, error) {
	findings := []Finding{}
	surfaces := map[string]string{}
	for _, group := range [][]string{positioningPrimary(), positioningSupporting()} {
		for _, name := range group {
			surfaces[name] = positioningText(r, name, &findings)
		}
	}
	positioningFraming(surfaces, &findings)
	positioningMetadata(r, &findings)
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	entries, err := loadExceptions(r)
	if err != nil {
		return Report{}, err
	}
	findings, err = applyExceptions(findings, entries, "", c.request.Today)
	return finish(findings), err
}

func positioningText(r *repository, name string, findings *[]Finding) string {
	fail := func(message string) string {
		*findings = append(*findings, finding(positioningSurfaceRule, message, name))
		return ""
	}
	if !r.file(name) {
		return fail("required positioning surface is missing")
	}
	const unreadable = "positioning surface is not readable UTF-8 text"
	resolved, err := r.resolve(name)
	if err != nil {
		return fail(unreadable)
	}
	info, err := r.root.Stat(resolved)
	if err != nil {
		return fail(unreadable)
	}
	if info.Size() > positioningLimit {
		return fail("positioning surface exceeds the 512000-byte inspection limit")
	}
	text, err := r.text(name)
	if err != nil {
		return fail(unreadable)
	}
	return text
}

func positioningTerms(text string, terms ...string) bool {
	normalize := func(value string) string {
		return strings.Join(strings.FieldsFunc(cases.Fold().String(value), func(r rune) bool { return pythonWhitespace(r) || r == '-' }), " ")
	}
	text = normalize(text)
	for _, term := range terms {
		if !strings.Contains(text, normalize(term)) {
			return false
		}
	}
	return true
}

func positioningFraming(surfaces map[string]string, findings *[]Finding) {
	for _, name := range positioningPrimary() {
		if !positioningTerms(surfaces[name], "open reproducible agentic environments", agenticEnvironment) {
			*findings = append(*findings, finding(positioningFramingRule, "primary entrypoint must introduce OpenRAE and agentic environments", name))
		}
	}
	for _, name := range positioningSupporting() {
		if !positioningTerms(surfaces[name], "OpenRAE") {
			*findings = append(*findings, finding(positioningFramingRule, "supporting entrypoint must connect its subject to OpenRAE", name))
		}
	}
	readme := surfaces[positioningReadme]
	if !positioningTerms(readme, "cyber", "ai security", "ai safety", "testing", "research", "evaluation") || !positioningTerms(readme, "additional domains") && !positioningTerms(readme, "other domains") {
		*findings = append(*findings, finding("project-positioning-domains", "README must present the named application areas as non-exhaustive", positioningReadme))
	}
	if !positioningTerms(surfaces[positioningConcepts], "authored scenario", "realized environment", "bounded reproduction", "does not", "exact replay") {
		*findings = append(*findings, finding("project-positioning-claim-boundary", "concept guidance must retain the bounded reproduction and nonclaim boundary", positioningConcepts))
	}
}

func positioningMetadata(r *repository, findings *[]Finding) {
	configPath, project, title := positioningDocsIdentity(r, findings)
	if project != "Open Reproducible Agentic Environments" || title != "OpenRAE Documentation" {
		*findings = append(*findings, finding(positioningMetadataRule, "Hugo metadata must identify the OpenRAE system and documentation surface", configPath))
	}
	const catalogPath = "examples/library/catalog.yaml"
	source := positioningText(r, catalogPath, findings)
	value, err := yamlValue([]byte(source), false)
	catalog, _ := value.(*mapping)
	description, _ := catalog.get("description").(string)
	if err != nil || !positioningTerms(description, "domain-neutral", agenticEnvironment) {
		*findings = append(*findings, finding(positioningMetadataRule, "example catalog description must identify its domain-neutral agentic-environment role", catalogPath))
	}
	for _, name := range []string{"implementations/go/internal/adapter/mcp/instructions.txt", "implementations/go/internal/app/authoring/reference_texts.go"} {
		if !positioningTerms(positioningText(r, name, findings), agenticEnvironment, "OpenRAE SDL", "authored scenario") {
			*findings = append(*findings, finding(positioningMetadataRule, "MCP positioning must distinguish OpenRAE agentic environments from authored OpenRAE SDL scenarios", name))
		}
	}
}

func positioningDocsIdentity(r *repository, findings *[]Finding) (string, string, string) {
	project, title := nativeDocumentationIdentity([]byte(positioningText(r, nativeDocsConfig, findings)))
	return nativeDocsConfig, project, title
}
