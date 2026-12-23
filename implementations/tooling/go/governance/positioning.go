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
	positioningMetadata(ctx, r, &findings)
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

func positioningMetadata(ctx context.Context, r *repository, findings *[]Finding) {
	const projectPath = "implementations/python/pyproject.toml"
	if source := positioningText(r, projectPath, findings); source != "" {
		description, valid := positioningTOMLDescription([]byte(source))
		if !valid || !strings.Contains(cases.Fold().String(description), "reproducible agentic environments") {
			*findings = append(*findings, finding(positioningMetadataRule, "package description must identify reproducible agentic environments", projectPath))
		}
	}
	configPath, project, title := positioningDocsIdentity(ctx, r, findings)
	if project != "Open Reproducible Agentic Environments" || title != "OpenRAE Documentation" {
		renderer := "Sphinx"
		if configPath == nativeDocsConfig {
			renderer = "Hugo"
		}
		*findings = append(*findings, finding(positioningMetadataRule, renderer+" metadata must identify the OpenRAE system and documentation surface", configPath))
	}
	const catalogPath = "examples/library/catalog.yaml"
	source := positioningText(r, catalogPath, findings)
	value, err := yamlValue([]byte(source), false)
	catalog, _ := value.(*mapping)
	description, _ := catalog.get("description").(string)
	if err != nil || !positioningTerms(description, "domain-neutral", agenticEnvironment) {
		*findings = append(*findings, finding(positioningMetadataRule, "example catalog description must identify its domain-neutral agentic-environment role", catalogPath))
	}
	for _, assignment := range [][2]string{{"implementations/python/packages/raes_mcp/server.py", "_INSTRUCTIONS"}, {"implementations/python/packages/raes_mcp/tools/reference.py", "_OVERVIEW_TEXT"}} {
		source = positioningText(r, assignment[0], findings)
		value := pythonLiteralAssignments(ctx, source, assignment[1])[assignment[1]]
		if !positioningTerms(value, agenticEnvironment, "OpenRAE SDL", "authored scenario") {
			*findings = append(*findings, finding(positioningMetadataRule, "MCP positioning must distinguish OpenRAE agentic environments from authored OpenRAE SDL scenarios", assignment[0]))
		}
	}
}

func positioningDocsIdentity(ctx context.Context, r *repository, findings *[]Finding) (string, string, string) {
	if r.file(nativeDocsConfig) {
		project, title := nativeDocumentationIdentity([]byte(positioningText(r, nativeDocsConfig, findings)))
		return nativeDocsConfig, project, title
	}
	const configPath = "docs/public/conf.py"
	source := positioningText(r, configPath, findings)
	metadata := pythonLiteralAssignments(ctx, source, "project", "html_title")
	return configPath, metadata["project"], metadata["html_title"]
}
