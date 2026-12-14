package governance

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

var (
	sdlCatalogLink           = regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)
	sdlCatalogDiagnosticTerm = regexp.MustCompile(`\b(?:Python|Pydantic|ValidationError|SDLParseError|SDLInstantiationError|SDLValidationError|SDLMigrationPolicy)\b`)
)

func sdlCatalogNormativeProse(text string) []Finding {
	var findings []Finding
	inEvidence := false
	for index, line := range pythonLines(text, false) {
		isQuote := strings.HasPrefix(line, ">")
		if isQuote && strings.Contains(line, "Implementation evidence (non-normative)") {
			inEvidence = true
		} else if !isQuote {
			inEvidence = false
		}
		if sdlCatalogDiagnosticTerm.MatchString(line) && !inEvidence {
			message := fmt.Sprintf("implementation-specific diagnostic term at line %d is not marked non-normative", index+1)
			findings = append(findings, sdlCatalogFinding(sdlCatalogDiagnostics, "normative-layer", message))
		}
	}
	return findings
}

func sdlCatalogExternalLink(target string) bool {
	return strings.HasPrefix(target, "#") || strings.HasPrefix(target, "http:") ||
		strings.HasPrefix(target, "https:") || strings.HasPrefix(target, "mailto:")
}

func sdlCatalogNormativeOwner(repo *repository, owner string) bool {
	links := sdlCatalogTargets(owner)
	if len(links) != 1 {
		return false
	}
	target := strings.TrimFunc(owner[links[0][2]:links[0][3]], pythonWhitespace)
	if strings.HasPrefix(target, "#") {
		return true
	}
	if sdlCatalogExternalLink(target) || path.IsAbs(target) {
		return false
	}
	name, _, _ := strings.Cut(target, "#")
	resolved, err := researchPath(repo, path.Dir(sdlCatalogReferences)+"/"+name)
	return err == nil && (strings.HasPrefix(resolved, "specs/") || strings.HasPrefix(resolved, "docs/decisions/adrs/"))
}

func sdlCatalogTargets(text string) [][]int {
	var links [][]int
	for _, match := range sdlCatalogLink.FindAllStringSubmatchIndex(text, -1) {
		if match[0] == 0 || text[match[0]-1] != '!' {
			links = append(links, match)
		}
	}
	return links
}

func sdlCatalogLinks(repo *repository, prose map[string]string) []Finding {
	var findings []Finding
	for _, source := range sdlCatalogProse() {
		text := prose[source]
		for _, match := range sdlCatalogTargets(text) {
			target := strings.TrimFunc(text[match[2]:match[3]], pythonWhitespace)
			if sdlCatalogExternalLink(target) {
				continue
			}
			name, _, _ := strings.Cut(target, "#")
			if name == "" || sdlCatalogLinkExists(repo, source, name) {
				continue
			}
			line := strings.Count(text[:match[0]], "\n") + 1
			message := fmt.Sprintf("internal Markdown target at line %d does not exist: %s", line, name)
			findings = append(findings, sdlCatalogFinding(source, "link-target", message))
		}
	}
	return findings
}

func sdlCatalogLinkExists(repo *repository, source, name string) bool {
	if path.IsAbs(name) {
		return false
	}
	resolved, err := researchPath(repo, path.Dir(source)+"/"+name)
	if err != nil {
		return false
	}
	_, err = repo.root.Stat(resolved)
	return err == nil
}
