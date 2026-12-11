package governance

import (
	"maps"
	"strings"
)

const specificationHistoricalBaseline = "docs/research/specification-coverage/bundles/" +
	"a" + "ces-standardized-specification-coverage-9347f64-v1.json"

func (b *specificationBundle) validateSourceDeviations() {
	baseline := b.sourceBaselineSnapshot()
	old := specificationArtifactPins(baseline)
	current := specificationArtifactPins(b.snapshot)
	changed := specificationChangedArtifactPins(old, current)
	if changed == nil || !specificationDeviationsMatch(b.snapshot.get("deviations"), old, current, changed) {
		(specificationSite{b, b.snapshotPath}).add("baseline-drift", "current source deviations do not join the exact historical baseline")
	}
}

func (b *specificationBundle) sourceBaselineSnapshot() *mapping {
	baseline := object(b.snapshot.get("baseline"))
	if !researchFields(baseline, formalReleaseRevisionField+" "+formalReleaseSHAField) || baseline.get(formalReleaseRevisionField) != "1.1.0" {
		return nil
	}
	manifest := specificationPinnedObject(b.repo, specificationHistoricalBaseline, scientificString(baseline, formalReleaseSHAField))
	if manifest == nil {
		return nil
	}
	return specificationPinnedObject(b.repo, scientificString(manifest, "snapshot_path"), scientificString(manifest, "snapshot_sha256"))
}

func specificationPinnedObject(repo *repository, path, digest string) *mapping {
	if !relatedWorkSHA.MatchString(digest) {
		return nil
	}
	data, err := researchReadPinnedArtifact(repo, path, researchBundleMaxBytes)
	if err != nil || researchDigest(data) != digest {
		return nil
	}
	record, err := researchBundleValue(data, path)
	if err != nil {
		return nil
	}
	return record
}

func specificationArtifactPins(snapshot *mapping) map[string]*mapping {
	rows, typed := snapshot.get("artifacts").([]any)
	if !typed {
		return nil
	}
	pins := dslByID(rows, researchPathField)
	if len(pins) != len(rows) {
		return nil
	}
	for _, pin := range pins {
		if !pin.has(researchKindField) || !pin.has("sha256") {
			return nil
		}
	}
	return pins
}

func specificationChangedArtifactPins(old, current map[string]*mapping) map[string]bool {
	if old == nil || current == nil || !maps.Equal(sdlCatalogMapKeys(old), sdlCatalogMapKeys(current)) {
		return nil
	}
	changed := map[string]bool{}
	for path, previous := range old {
		next := current[path]
		if !dslSame(previous.get(researchKindField), next.get(researchKindField)) {
			return nil
		}
		if !dslSame(previous.get("sha256"), next.get("sha256")) {
			changed[path] = true
		}
	}
	return changed
}

func specificationDeviationsMatch(raw any, old, current map[string]*mapping, changed map[string]bool) bool {
	rows, typed := raw.([]any)
	if !typed || len(rows) != len(changed) {
		return false
	}
	seen := map[string]bool{}
	for _, raw := range rows {
		row := object(raw)
		path := scientificString(row, "artifact_path")
		if !researchFields(row, "artifact_path baseline_sha256 rationale retest_sha256") || !changed[path] || seen[path] ||
			!dslSame(row.get("baseline_sha256"), old[path].get("sha256")) ||
			!dslSame(row.get("retest_sha256"), current[path].get("sha256")) ||
			strings.TrimFunc(scientificString(row, "rationale"), pythonWhitespace) == "" {
			return false
		}
		seen[path] = true
	}
	return true
}
