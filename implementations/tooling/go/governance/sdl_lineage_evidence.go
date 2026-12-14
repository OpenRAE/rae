package governance

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/cases"
)

var (
	lineageDOILink = regexp.MustCompile(`(?i)\[([^\]]+)\]\(https://doi\.org/(10\.\d{4,9}/[^)\s]+)\)`)
	lineageYear    = regexp.MustCompile(`\b(?:18|19|20|21)\d{2}\b`)
)

func lineageProsePaths() []string {
	return []string{
		"docs/explain/sdl/precedents.md",
		"docs/explain/sdl/lineage.md",
		"docs/explain/sdl/related-work-comparison.md",
		"docs/explain/sdl/validation.md",
		"implementations/python/packages/raes/__init__.py",
	}
}

func lineageAuthorities(repo *repository, subjects []lineageSubject) []Finding {
	catalog, err := readPublicationCatalog(repo, func(name string) (string, error) { return researchText(repo, name) })
	items, valid := catalog.get("schemas").([]any)
	if err != nil || !valid {
		return []Finding{finding("lineage-schema-publication-manifest-invalid", "schema publication manifest has no schemas catalog", publicationManifest)}
	}
	published := map[string]string{}
	for _, item := range items {
		entry := object(item)
		if contract, ok := entry.get("contract_id").(string); ok {
			if path, ok := entry.get("schema_path").(string); ok {
				published[contract] = path
			}
		}
	}
	cache := map[string]lineageAuthorityDocument{}
	var findings []Finding
	for _, subject := range subjects {
		authority := subject.Authority
		if authority.Contract != "" && published[authority.Contract] != authority.Artifact {
			message := fmt.Sprintf("%s: contract %s is not published at %s", subject.ID, pythonRepr(authority.Contract), pythonRepr(authority.Artifact))
			findings = append(findings, sdlLineageFinding("authority-contract-mismatch", message))
		}
		if result := lineageAuthority(repo, subject, cache); result.RuleID != "" {
			findings = append(findings, result)
		}
	}
	return findings
}

type lineageAuthorityDocument struct {
	value any
	err   error
}

func lineageAuthority(repo *repository, subject lineageSubject, cache map[string]lineageAuthorityDocument) Finding {
	authority := subject.Authority
	path, exists := researchRegularPath(repo, authority.Artifact)
	if !exists {
		return sdlLineageFinding("authority-missing", subject.ID+": missing "+pythonRepr(authority.Artifact))
	}
	if subject.Disposition != lineageCurrent && !strings.HasPrefix(authority.Pointer, "#/") {
		return Finding{}
	}
	if filepath.Ext(path) != ".json" {
		return sdlLineageFinding("current-authority-not-json", subject.ID+": current authority must be JSON")
	}
	document, checked := cache[authority.Artifact]
	if !checked {
		_, document.value, document.err = readLineageJSON(repo, authority.Artifact)
		cache[authority.Artifact] = document
	}
	if document.err != nil {
		return sdlLineageFinding("authority-invalid", subject.ID+": invalid JSON authority")
	}
	if !lineagePointer(document.value, authority.Pointer) {
		message := fmt.Sprintf("%s: pointer %s does not resolve in %s", subject.ID, pythonRepr(authority.Pointer), authority.Artifact)
		return sdlLineageFinding("authority-pointer-missing", message)
	}
	return Finding{}
}

func lineagePointer(document any, pointer string) bool {
	if pointer == "#" {
		return true
	}
	if !strings.HasPrefix(pointer, "#/") {
		return false
	}
	_, found := coveragePointer(document, pointer)
	return found
}

type lineageReferences struct {
	artifacts  map[string]bool
	boundaries map[lineageBoundary]bool
}

func (refs lineageReferences) addReference(reference string, pointer bool) {
	artifact, suffix, hasPointer := strings.Cut(reference, "#")
	refs.artifacts[artifact] = true
	if pointer && hasPointer {
		refs.boundaries[lineageBoundary{Artifact: artifact, Pointer: "#" + suffix}] = true
	}
}

func (refs lineageReferences) addBoundaries(boundaries []lineageBoundary) {
	for _, boundary := range boundaries {
		refs.artifacts[boundary.Artifact] = true
		refs.boundaries[boundary] = true
	}
}

func lineageInternalPaths(repo *repository, ledger lineageLedger) ([]Finding, error) {
	refs := lineageReferences{artifacts: map[string]bool{}, boundaries: map[lineageBoundary]bool{}}
	findings, err := lineageCapturePins(repo, ledger, refs)
	if err != nil {
		return nil, err
	}
	refs.collect(ledger)
	return append(findings, refs.findings(repo)...), nil
}

func lineageCapturePins(repo *repository, ledger lineageLedger, refs lineageReferences) ([]Finding, error) {
	var findings []Finding
	for _, source := range ledger.Sources {
		if source.Capture == nil {
			continue
		}
		capture := source.Capture
		refs.artifacts[capture.Artifact] = true
		resolved, exists := researchRegularPath(repo, capture.Artifact)
		if !exists {
			continue
		}
		data, err := researchBytes(repo, resolved)
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(data)
		if hex.EncodeToString(digest[:]) != capture.SHA256 {
			findings = append(findings, sdlLineageFinding("source-capture-digest", "source "+pythonRepr(source.ID)+" capture digest differs"))
		}
	}
	return findings, nil
}

func (refs lineageReferences) collect(ledger lineageLedger) {
	for _, citation := range ledger.Citations {
		refs.addReference(citation.Evidence, false)
	}
	for _, subject := range ledger.Subjects {
		refs.artifacts[subject.Authority.Artifact] = true
		for _, claim := range subject.Claims {
			refs.addBoundaries(claim.Boundaries)
			for _, reference := range claim.References {
				refs.addReference(reference, true)
			}
		}
	}
	for _, disposition := range ledger.ThirdParty {
		for _, reference := range disposition.Evidence {
			if !strings.HasPrefix(reference, "git:") {
				refs.addReference(reference, false)
			}
		}
		if disposition.Notice != "" {
			refs.artifacts[disposition.Notice] = true
		}
		refs.addBoundaries(disposition.Scope)
	}
}

func (refs lineageReferences) findings(repo *repository) []Finding {
	var findings []Finding
	for _, ref := range slices.Sorted(maps.Keys(refs.artifacts)) {
		if _, exists := researchRegularPath(repo, ref); !exists {
			findings = append(findings, sdlLineageFinding("internal-artifact-missing", "internal artifact "+pythonRepr(ref)+" is missing or unsafe"))
		}
	}
	boundaries := slices.SortedFunc(maps.Keys(refs.boundaries), func(a, b lineageBoundary) int {
		return cmp.Or(cmp.Compare(a.Artifact, b.Artifact), cmp.Compare(a.Pointer, b.Pointer))
	})
	for _, boundary := range boundaries {
		if !strings.HasPrefix(boundary.Pointer, "#/") {
			continue
		}
		_, value, err := readLineageJSON(repo, boundary.Artifact)
		if err != nil || !lineagePointer(value, boundary.Pointer) {
			message := fmt.Sprintf("claim pointer %s does not resolve in %s", pythonRepr(boundary.Pointer), boundary.Artifact)
			findings = append(findings, sdlLineageFinding("claim-pointer-missing", message))
		}
	}
	return findings
}

func lineageBibliography(citations []lineageCitation) ([]Finding, map[string]int) {
	type identity struct {
		title string
		year  int
	}
	fold := cases.Fold()
	identities := map[string]identity{}
	years := map[string]int{}
	var findings []Finding
	for _, citation := range citations {
		if citation.DOI == nil {
			continue
		}
		doi := fold.String(*citation.DOI)
		key := identity{title: fold.String(citation.Title), year: citation.Year}
		if previous, found := identities[doi]; !found {
			identities[doi] = key
		} else if previous != key {
			findings = append(findings, sdlLineageFinding("doi-identity-conflict", "DOI "+pythonRepr(doi)+" has conflicting title/year"))
		}
		if fold.String(citation.URL) != "https://doi.org/"+doi {
			findings = append(findings, sdlLineageFinding("doi-url-mismatch", citation.ID+": DOI URL does not match DOI"))
		}
		years[doi] = citation.Year
	}
	return findings, years
}

func lineageProse(repo *repository, years map[string]int) ([]Finding, error) {
	fold := cases.Fold()
	var findings []Finding
	for _, name := range lineageProsePaths() {
		resolved, exists := researchRegularPath(repo, name)
		if !exists {
			findings = append(findings, finding("lineage-prose-missing", "governed current prose "+pythonRepr(name)+" is missing", name))
			continue
		}
		prose, err := researchText(repo, resolved)
		if err != nil {
			return nil, err
		}
		folded := fold.String(prose)
		if strings.Contains(folded, "direct port") || strings.Contains(folded, "ported from") {
			findings = append(findings, finding("lineage-ambiguous-port-claim", "replace ambiguous port wording with revision-, plane-, boundary-, and compatibility-qualified terms", name))
		}
		for _, link := range lineageDOILink.FindAllStringSubmatch(prose, -1) {
			expected, known := years[fold.String(link[2])]
			labels := lineageYear.FindAllString(link[1], -1)
			if !known || len(labels) == 0 || slices.Contains(labels, strconv.Itoa(expected)) {
				continue
			}
			slices.Sort(labels)
			message := fmt.Sprintf("DOI %s is verified as %d, but its link label says [%s]", pythonRepr(link[2]), expected, strings.Join(slices.Compact(labels), ", "))
			findings = append(findings, finding("lineage-doi-label-year-mismatch", message, name))
		}
	}
	return findings, nil
}
