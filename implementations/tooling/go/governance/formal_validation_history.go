package governance

import (
	"maps"
	"slices"
)

const formalHistoryRoot = "docs/research/formal-semantic-validation/historical-artifacts/"
const formalBaselineSelection = "baseline-selection"
const formalBaselineDrift = "baseline-drift"
const formalReleasePathField = "release_path"
const formalReleaseSHAField = "release_sha256"
const formalReleaseRevisionField = "release_revision"

func formalPinnedObject(repo *repository, path, digest string) *mapping {
	if !relatedWorkSHA.MatchString(digest) {
		return nil
	}
	raw, err := readFormalBundleData(repo, path)
	if err != nil || researchDigest(raw) != digest {
		return nil
	}
	document, err := researchBundleValue(raw, path)
	if err != nil {
		return nil
	}
	return document
}

func formalHistoricalObject(repo *repository, path, digest string) *mapping {
	if _, err := researchPath(repo, path); err != nil {
		return nil
	}
	if current := formalPinnedObject(repo, path, digest); current != nil {
		return current
	}
	for i, pin := range []struct{ path, digest string }{
		{formalHistoryRoot + "pins-v1.json", "bcb61fa1f0bce5411eb4d3f9583b51df47798ac955d85b6dd3eadf50c14599f2"},
		{formalHistoryRoot + "pins-v2.json", "04b4a1cdfa8c76ccbc536e87365e9343bec4fb8dcde712c15a6535c6e927352a"},
		{"docs/research/inject-readback-first-sync-evidence/records.json", "229a8b72f9ec97c277350e6f9dfda18bb1e06d49d80068ca1aad36e8b7713f3e"},
	} {
		archive := formalPinnedObject(repo, pin.path, pin.digest)
		if archived := formalArchivePath(archive, i == 2, path, digest); archived != "" {
			if found := formalPinnedObject(repo, archived, digest); found != nil {
				return found
			}
		}
	}
	return nil
}

func formalArchivePath(archive *mapping, sync bool, path, digest string) string {
	if sync {
		entry := dslByID(dslRows(archive.get("records")), "original_path")[path]
		if dslMatches(entry.get("sha256"), digest) {
			return scientificString(entry, "archive_path")
		}
		return ""
	}
	for _, raw := range dslRows(archive.get("releases")) {
		row := object(raw)
		for _, prefix := range []string{"release", researchSnapshotField} {
			if dslMatches(row.get(prefix+"_path"), path) && dslMatches(row.get(prefix+"_sha256"), digest) {
				return formalHistoryRoot + digest + ".json"
			}
		}
	}
	return ""
}

func (site formalFindingSite) retestBaseline(snapshot *mapping, cases map[string]*mapping, sourceBound bool) {
	baseline := object(snapshot.get("baseline"))
	if !site.shape(snapshot.get("baseline"), formalBaselineKeys, formalBaselineSelection, "retest baseline") {
		return
	}
	digest := scientificString(baseline, formalReleaseSHAField)
	if !relatedWorkSHA.MatchString(digest) ||
		!formalStringList([]any{baseline.get(formalReleasePathField), baseline.get(formalReleaseRevisionField), baseline.get("execution_id")}) {
		site.add(formalBaselineSelection, "retest baseline must pin a release path, digest, revision, and execution")
		return
	}
	repo := site.release.repo
	manifest := formalHistoricalObject(repo, scientificString(baseline, formalReleasePathField), digest)
	if manifest == nil || !dslSame(manifest.get("revision"), baseline.get(formalReleaseRevisionField)) ||
		!researchFields(manifest, formalReleaseManifestKeys) {
		site.add(formalBaselineSelection, "retest baseline must select one indexed historical release with an exact digest and revision")
		return
	}
	site.retestBaselineSnapshot(snapshot, baseline, manifest, cases, sourceBound)
}

func (site formalFindingSite) retestBaselineSnapshot(snapshot, baseline, manifest *mapping, cases map[string]*mapping, sourceBound bool) {
	repo := site.release.repo
	previous := formalHistoricalObject(repo, scientificString(manifest, "snapshot_path"), scientificString(manifest, "snapshot_sha256"))
	if previous == nil {
		site.add(formalBaselineSelection, "selected baseline release has a stale execution-snapshot pin")
		return
	}
	if !dslSame(previous.get("execution_id"), baseline.get("execution_id")) {
		site.add(formalBaselineSelection, "selected baseline execution id does not match its pinned snapshot")
		return
	}
	if sourceBound {
		site.retestDrift(previous, snapshot, sdlCatalogMapKeys(cases))
		return
	}
	// The integration retest retains the cases registered in the first corpus.
	const historicalCorpus = "docs/research/formal-semantic-validation/corpus/manifest-v1.json"
	history, err := readFormalBundleObject(repo, historicalCorpus)
	if err != nil {
		site.add(formalBaselineDrift, "every retained case must join uniquely to baseline and retest observations")
		return
	}
	retained, unique := formalStableIDs(dslRows(history.get("cases")), "case_id")
	if !unique || len(retained) == 0 {
		site.add(formalBaselineDrift, "every retained case must join uniquely to baseline and retest observations")
		return
	}
	site.retestDrift(previous, snapshot, retained)
}

func (site formalFindingSite) retestDrift(previous, snapshot *mapping, retained map[string]bool) {
	before := formalRetainedObservations(previous, retained)
	after := formalRetainedObservations(snapshot, retained)
	if before == nil || after == nil {
		site.add(formalBaselineDrift, "every retained case must join uniquely to baseline and retest observations")
		return
	}
	rows, typed := snapshot.get("deviations").([]any)
	ids, unique := formalStableIDs(rows, "case_id")
	if !typed || !unique {
		site.add(formalBaselineDrift, "baseline deviations must be a unique bounded list")
		rows = nil
	}
	deviations := dslByID(rows, "case_id")
	changed := map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(retained)) {
		if site.retestDeviation(id, before[id], after[id], deviations[id]) {
			changed[id] = true
		}
	}
	if !maps.Equal(ids, changed) {
		site.add(formalBaselineDrift, "deviations must cover exactly the retained cases whose governed observations changed")
	}
}

func formalRetainedObservations(snapshot *mapping, retained map[string]bool) map[string]*mapping {
	rows, typed := snapshot.get(researchObservationsField).([]any)
	ids, unique := formalStableIDs(rows, "case_id")
	if !typed || !unique {
		return nil
	}
	for id := range retained {
		if !ids[id] {
			return nil
		}
	}
	return dslByID(rows, "case_id")
}

func (site formalFindingSite) retestDeviation(id string, before, after, deviation *mapping) bool {
	beforeValues, afterValues := newMapping(), newMapping()
	var fields []string
	for _, key := range []string{formalOutcomeField, formalDiagnosticField, formalResultDigestField} {
		left, right := before.get(key), after.get(key)
		beforeValues.set(key, left)
		afterValues.set(key, right)
		if !dslSame(left, right) {
			fields = append(fields, key)
		}
	}
	if len(fields) == 0 {
		return false
	}
	label := "baseline deviation " + pythonRepr(id)
	if site.shape(deviation, formalDeviationKeys, formalBaselineDrift, label) &&
		(!dslMatches(deviation.get("changed_fields"), fields) || !dslSame(deviation.get("baseline"), beforeValues) ||
			!dslSame(deviation.get("retest"), afterValues) || deviation.get("disposition") != formalAccepted ||
			!formalStringList([]any{deviation.get("category"), deviation.get("rationale")})) {
		site.add(formalBaselineDrift, "retained case "+pythonRepr(id)+" needs an exact accepted drift disposition")
	}
	return true
}
