package governance

import (
	"strconv"
	"strings"
)

func (r *formalRelease) validateFormalSourceIdentity(snapshot *mapping, site formalFindingSite) {
	r.findings = append(r.findings, researchSourceIdentityFindings(snapshot, site.path)...)
	baseline := object(snapshot.get("baseline"))
	if dslSame(baseline.get("release_revision"), r.manifest.get("revision")) {
		site.add("baseline-selection", "a capture cannot be its own baseline")
	}
}

func (r *formalRelease) validateRetainedCorpus(cases map[string]*mapping) {
	corpus, site := r.document(formalCorpusField)
	revision := scientificString(r.manifest, "revision")
	expected := "2.0.0"
	major, _, _ := strings.Cut(revision, ".")
	number, _ := strconv.Atoi(major)
	if researchCaptureRevision.MatchString(revision) || number >= 45 || major == "42" {
		expected = "4.0.0"
	} else if number >= 16 {
		expected = "3.0.0"
	}
	if corpus.get("revision") != expected {
		site = formalFindingSite{r, r.path}
		site.add("retest-revision", "the integrated retest must bind protocol revision 2.0.0 and corpus revision "+expected)
	}
	historical, err := readFormalBundleObject(r.repo, formalHistoricalCorpusPath)
	if err != nil {
		site.add("historical-retention", "could not load the immutable v1 corpus (OSError)")
		return
	}
	valid := len(dslRows(historical.get("cases"))) > 0
	for _, raw := range dslRows(historical.get("cases")) {
		old := object(raw)
		id := scientificString(old, "case_id")
		candidate := cases[id]
		retained := retainedFormalCase(old, corpus.get("revision") == "4.0.0")
		valid = valid && candidate != nil && dslSame(retained, candidate)
	}
	if !valid {
		site.add("historical-retention", "the v2 corpus must retain every v1 case semantically unchanged, allowing only governed wording and the explicit corpus-v4 participant-identity successors")
	}
}

const formalHistoricalCorpusPath = "docs/research/formal-semantic-validation/corpus/manifest-v1.json"

func retainedFormalCase(old *mapping, successors bool) *mapping {
	retained := newMapping()
	for _, field := range old.keys {
		retained.set(field, old.get(field))
	}
	fixture := scientificString(old, "fixture_path")
	if successors {
		for _, name := range []string{"semantic-valid", "semantic-invalid-dangling-ref"} {
			if fixture == "docs/research/formal-semantic-validation/corpus/"+name+".sdl.yaml" {
				retained.set("fixture_path", "docs/research/formal-semantic-validation/corpus/"+name+"-participant-identity-v2.sdl.yaml")
			}
		}
	}
	if old.get("limitation") == "A"+"CES has no governed whole-scenario constraint theory or solver entrypoint." {
		retained.set("limitation", "The issue-168 baseline has no governed whole-scenario constraint theory or solver entrypoint.")
	}
	return retained
}
