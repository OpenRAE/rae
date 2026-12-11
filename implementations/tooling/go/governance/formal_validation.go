package governance

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const formalValidationIndex = "docs/research/formal-semantic-validation/bundle-manifest.json"
const formalFileLimit = 512 << 10

type formalRelease struct {
	repo      *repository
	manifest  *mapping
	path      string
	documents map[string]researchBundleDocument
	pins      map[string]*mapping
	findings  []Finding
	observed  map[string]researchReplayCase
}

type formalFindingSite struct {
	release *formalRelease
	path    string
}

func checkFormalValidationBundle(ctx context.Context, repo *repository, manifestPath string) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	release, err := loadFormalRelease(repo, manifestPath)
	if err != nil {
		return finish([]Finding{finding("formal-validation-bundle-load", err.Error(), formalValidationIndex)}), nil
	}
	if release.validatePins() {
		release.validateProtocol()
		cases := release.validateCorpus()
		release.validateSnapshot(cases)
		release.validateAnalysis()
		release.validateScopeSupplement()
	}
	return finish(release.findings), ctx.Err()
}

func loadFormalRelease(repo *repository, path string) (*formalRelease, error) {
	manifest, err := readFormalBundleObject(repo, path)
	if err != nil {
		return nil, policyInputError("cannot load evidence record " + pythonRepr(path))
	}
	if err := researchRevision(manifest.get("revision")); err != nil {
		return nil, err
	}
	release := &formalRelease{repo: repo, manifest: manifest, path: path, documents: map[string]researchBundleDocument{}, pins: map[string]*mapping{}}
	for _, label := range []string{researchProtocolField, formalCorpusField, researchSnapshotField, researchAnalysisField} {
		field := scientificString(manifest, label+"_path")
		if _, exists := researchRegularPath(repo, field); !exists {
			return nil, policyInputError(fmt.Sprintf("%s contains unsafe or missing %s_path", pythonRepr(path), label))
		}
		raw, err := readFormalBundleData(repo, field)
		if err != nil {
			return nil, err
		}
		node, err := researchBundleValue(raw, field)
		if err != nil {
			return nil, err
		}
		release.documents[label] = researchBundleDocument{path: &field, raw: raw, value: node}
	}
	return release, nil
}

func readFormalBundleObject(repo *repository, name string) (*mapping, error) {
	raw, err := readFormalBundleData(repo, name)
	if err != nil {
		return nil, err
	}
	return researchBundleValue(raw, name)
}

func readFormalBundleData(repo *repository, name string) ([]byte, error) {
	raw, err := researchReadPinnedArtifact(repo, name, formalFileLimit)
	if errors.Is(err, errResearchInputLimit) {
		return nil, policyInputError(fmt.Sprintf("%s exceeds the %d-byte limit", pythonRepr(name), formalFileLimit))
	}
	return raw, err
}

func (r *formalRelease) document(key string) (*mapping, formalFindingSite) {
	doc := r.documents[key]
	return doc.value, formalFindingSite{r, *doc.path}
}

func (site formalFindingSite) add(rule, message string) {
	site.release.findings = append(site.release.findings, finding("formal-validation-"+rule, message, site.path))
}

func (site formalFindingSite) shape(raw any, fields, rule, label string) bool {
	return formalClosedRecord(raw, fields, label, func(message string) { site.add(rule, message) })
}

func formalClosedRecord(raw any, fields, label string, add func(string)) bool {
	row := object(raw)
	if row == nil {
		add(label + " must be an object")
		return false
	}
	if !researchFields(row, fields) {
		actual := sdlCatalogSet(sortedMappingKeys(row))
		expected := sdlCatalogSet(strings.Fields(fields))
		add(label + " must use the closed key set; missing=" + pythonRepr(sdlCatalogDifference(expected, actual)) +
			", unknown=" + pythonRepr(sdlCatalogDifference(actual, expected)))
		return false
	}
	return true
}

func (r *formalRelease) validatePins() bool {
	const rule = "release-digest"
	site := formalFindingSite{r, r.path}
	if !site.shape(r.manifest, formalReleaseManifestKeys, "release-shape", "release manifest") {
		return false
	}
	revision := scientificString(r.manifest, "revision")
	if researchCaptureRevision.MatchString(revision) {
		identity := newMapping()
		for _, field := range sortedMappingKeys(r.manifest) {
			if !slices.Contains([]string{"revision", "snapshot_path", "analysis_path"}, field) {
				identity.set(field, r.manifest.get(field))
			}
		}
		if "capture-"+researchValueDigest(identity) != revision {
			site.add(rule, "capture identity differs from its document pins")
		}
	}
	for _, label := range []string{researchProtocolField, formalCorpusField, researchSnapshotField, researchAnalysisField} {
		digest := scientificString(r.manifest, label+"_sha256")
		if !relatedWorkSHA.MatchString(digest) || researchDigest(r.documents[label].raw) != digest {
			site.add(rule, "release "+label+" path or SHA-256 pin is stale")
		}
	}
	site.artifactPins()
	return true
}

func (site formalFindingSite) artifactPins() {
	const rule = "release-artifacts"
	r := site.release
	artifacts, valid := r.manifest.get("artifacts").([]any)
	if !valid {
		site.add(rule, "release artifacts must be a bounded list")
	}
	_, unique := formalStableIDs(artifacts, "artifact_id")
	paths := map[string]bool{}
	for _, raw := range artifacts {
		if !site.shape(raw, formalReleaseArtifactPinKeys, "release-artifact-shape", "release artifact") {
			continue
		}
		row := object(raw)
		path, typed := row.get(researchPathField).(string)
		if typed {
			unique = unique && !paths[path]
			paths[path] = true
		}
		site.artifactPin(row)
	}
	if !unique {
		site.add(rule, "release artifact ids and paths must be unique")
	}
}

func (site formalFindingSite) artifactPin(row *mapping) {
	r := site.release
	path, typed := row.get(researchPathField).(string)
	digest := scientificString(row, "sha256")
	validPin := false
	if relatedWorkSHA.MatchString(digest) && typed {
		data, err := researchReadPinnedArtifact(r.repo, path, formalFileLimit)
		validPin = err == nil && researchDigest(data) == digest
	}
	if !validPin {
		site.add("release-digest", "release artifact "+pythonRepr(row.get("artifact_id"))+" path or SHA-256 pin is stale")
	}
	if kind, typed := row.get(researchKindField).(string); typed {
		r.pins[kind] = row
	}
}

func formalStableIDs(rows []any, key string) (map[string]bool, bool) {
	ids := map[string]bool{}
	for _, raw := range rows {
		id := scientificString(object(raw), key)
		if !researchHasID(id) || ids[id] {
			return ids, false
		}
		ids[id] = true
	}
	return ids, true
}

func formalStringList(value any) bool {
	items, ok := dslNonemptyStrings(value)
	return ok && !slices.ContainsFunc(items, func(text string) bool { return strings.TrimFunc(text, pythonWhitespace) == "" })
}
