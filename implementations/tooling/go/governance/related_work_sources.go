package governance

import (
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/cases"
)

var (
	relatedWorkGitRevision = regexp.MustCompile(`^[0-9a-f]{40}$`)
	relatedWorkSHA         = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func (b *relatedWorkBundle) validateSources(rows []any) {
	b.sourceByID = map[string]*mapping{}
	for i, raw := range rows {
		label := relatedWorkIndex(researchSourcesField, i)
		if !b.shape(raw, "source_id system_id kind title locator version revision retrieved_at content_sha256 artifact_path primary evidence_class license_note", relatedWorkSnapshot, "source-shape", label) {
			continue
		}
		source := object(raw)
		id := scientificString(source, "source_id")
		if !researchHasID(id) {
			b.add(relatedWorkSnapshot, "source-id", "invalid source id "+pythonRepr(source.get("source_id")))
			continue
		}
		if b.sourceByID[id] != nil {
			b.add(relatedWorkSnapshot, "source-id", "duplicate source id "+pythonRepr(id))
			continue
		}
		b.sourceByID[id] = source
		b.validateSource(id, source)
	}
}

func (b *relatedWorkBundle) validateSource(id string, source *mapping) {
	prefix := id + ": "
	kind := scientificString(source, researchKindField)
	if !b.systems[scientificString(source, "system_id")] {
		b.add(relatedWorkSnapshot, "source-system", prefix+"unknown system "+pythonRepr(source.get("system_id")))
	}
	if !slices.Contains([]string{researchRepositorySource, researchSourceGit, "standard", relatedWorkPublicationField, "official-doc"}, kind) {
		b.add(relatedWorkSnapshot, "source-kind", prefix+"invalid source kind")
	}
	if !slices.Contains([]string{"executable", "normative", "documentation", relatedWorkPublicationField, "source-code"}, scientificString(source, "evidence_class")) {
		b.add(relatedWorkSnapshot, "source-kind", prefix+"invalid evidence class")
	}
	if source.get("primary") != true {
		b.add(relatedWorkSnapshot, "source-primary", prefix+"comparison evidence must be primary")
	}
	b.validateSourceLocator(prefix, source.get("locator"))
	b.validateSourcePin(prefix, kind, source)
	b.validateSourcePath(prefix, kind, source.get("artifact_path"))
}

func (b *relatedWorkBundle) validateSourceLocator(prefix string, value any) {
	locator, valid := value.(string)
	if !valid {
		b.add(relatedWorkSnapshot, "source-locator", prefix+"locator must be a string")
		return
	}
	parsed, err := url.Parse(locator)
	if err != nil || parsed.Scheme != researchHTTPS || parsed.Host == "" {
		b.add(relatedWorkSnapshot, "source-locator", prefix+"locator must be an absolute HTTPS URL")
	}
	if parsed == nil {
		return
	}
	if parsed.User != nil {
		b.add(relatedWorkSnapshot, "source-locator-secret", prefix+"locator must not contain URI userinfo")
	}
	excluded := strings.Fields("access_token api_key apikey auth authorization client_secret key password secret sig signature token")
	sensitive := map[string]bool{}
	for name := range parsed.Query() {
		key := cases.Fold().String(name)
		if slices.Contains(excluded, key) {
			sensitive[key] = true
		}
	}
	if len(sensitive) > 0 {
		b.add(relatedWorkSnapshot, "source-locator-secret", prefix+"locator contains secret-bearing query keys "+pythonRepr(slices.Sorted(maps.Keys(sensitive))))
	}
}

func (b *relatedWorkBundle) validateSourcePin(prefix, kind string, source *mapping) {
	revision := scientificString(source, "revision")
	switch kind {
	case researchSourceGit, researchRepositorySource:
		if !relatedWorkGitRevision.MatchString(revision) {
			b.add(relatedWorkSnapshot, researchSourcePinRule, prefix+"Git evidence requires a full 40-hex commit")
		}
	case "standard", relatedWorkPublicationField:
		if strings.TrimFunc(revision, pythonWhitespace) == "" || slices.Contains([]string{"current", "head", "latest", pythonMainBranch, "master"}, cases.Fold().String(revision)) {
			b.add(relatedWorkSnapshot, researchSourcePinRule, prefix+"standard/publication evidence requires an exact immutable revision")
		}
	}
	digest := source.get("content_sha256")
	if digest != nil && !relatedWorkSHA.MatchString(scientificString(source, "content_sha256")) {
		b.add(relatedWorkSnapshot, researchSourcePinRule, prefix+"invalid SHA-256 digest")
	}
	if _, dated := source.get("retrieved_at").(string); kind == "official-doc" && (!dated || digest == nil) {
		b.add(relatedWorkSnapshot, researchSourcePinRule, prefix+"mutable official documentation requires retrieval date and digest")
	}
}

func (b *relatedWorkBundle) validateSourcePath(prefix, kind string, raw any) {
	if kind != researchSourceGit && kind != researchRepositorySource {
		if raw != nil {
			b.add(relatedWorkSnapshot, researchSourcePathRule, prefix+"non-Git source must not claim a repository artifact path")
		}
		return
	}
	name, valid := raw.(string)
	if !valid || name == "" || path.IsAbs(name) || slices.Contains(strings.Split(name, "/"), "..") {
		b.add(relatedWorkSnapshot, researchSourcePathRule, prefix+"Git artifact path is missing or unsafe")
		return
	}
	if kind == researchRepositorySource && !b.artifactExists(name) {
		b.add(name, researchSourcePathRule, prefix+"internal artifact path does not exist")
	}
}

func (b *relatedWorkBundle) artifactExists(name string) bool {
	const history = "implementations/python/packages/" + "a" + "ces_sdl"
	current := name
	if name == history || strings.HasPrefix(name, history+"/") {
		current = "implementations/python/packages/raes" + strings.TrimPrefix(name, history)
	}
	if slices.Contains(strings.Split(current, "/"), "..") {
		return false
	}
	if _, retired := retiredFile(current); retired || retiredDirectory(current) {
		return true
	}
	resolved, err := researchPath(b.repo, current)
	if err != nil {
		return false
	}
	_, err = b.repo.root.Stat(resolved)
	return err == nil
}
