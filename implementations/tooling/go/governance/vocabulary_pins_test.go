package governance

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

const atlasPinnedAsset = "https://github.com/mitre-atlas/atlas-data/releases/download/v2026.06/ATLAS-2026.06.yaml"

func TestVocabularySourceURLStaysOnItsOfficialHost(t *testing.T) {
	for _, test := range []struct {
		label, selected string
		admitted        bool
	}{
		{attackVocabulary, "https://raw.githubusercontent.com/owner/data.json", true},
		{attackVocabulary, "https://raw.githubusercontent.com.example.test/data.json", false},
		{attackVocabulary, "http://raw.githubusercontent.com/owner/data.json", false},
		{atlasVocabulary, atlasPinnedAsset, true},
		{atlasVocabulary, strings.Replace(atlasPinnedAsset, "v2026.06/", "latest/", 1), false},
		{nistVocabulary, "https://csrc.nist.gov/data.xml", true},
		{nistVocabulary, "https://user@example.test/csrc.nist.gov", false},
		{activityVocabulary, "https://WWW.W3.org/TR/activitystreams-vocabulary/", true},
		{activityVocabulary, "https://www.w3.org.example.test/", false},
		{fipaVocabulary, "https://www.fipa.org/specs/fipa00037/SC00037J.pdf", true},
		{fipaVocabulary, "https://fipa.org/specs/fipa00037/SC00037J.pdf", false},
	} {
		source := newMapping()
		source.set(sourceURLField, test.selected)
		source.set("source_artifact_url", test.selected)
		input := vocabularyInput{profile: vocabularyProfile{label: test.label, path: "snapshot.json"}, source: source, selection: sourceSelection{url: test.selected}}
		if message := vocabularyRemoteURL(input); (message == "") != test.admitted {
			t.Errorf("%s %s: message %q", test.label, test.selected, message)
		}
		input.selection.url += "x"
		if !strings.HasSuffix(vocabularyRemoteURL(input), "differs from the reviewed lock selection") {
			t.Errorf("%s: a URL outside the lock is admitted", test.label)
		}
	}
}

func TestActivityVocabularyComparesTheRetrievedTypes(t *testing.T) {
	var page strings.Builder
	page.WriteString(`<section id="activity-types"><ul>`)
	for _, name := range activityTypeNames() {
		page.WriteString(`<li><a data-link-type="dfn">` + name + `</a></li>`)
	}
	page.WriteString(`</ul></section>`)
	profile := vocabularyProfile{label: activityVocabulary, path: "snapshot.json"}
	for name, test := range map[string]struct {
		page     string
		findings int
		refused  bool
	}{
		"matching":     {page: page.String()},
		"reordered":    {page: strings.Replace(page.String(), "Accept", "Add", 1), findings: 1},
		"no section":   {page: "<ul></ul>", refused: true},
		"no list":      {page: `<section id="activity-types">`, refused: true},
		"no list end":  {page: `<section id="activity-types"><ul>`, refused: true},
		"invalid text": {page: "\xff", refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			source := newMapping()
			source.set(sourceDigestField, fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(test.page))))
			findings, err := compareVocabularyBytes(profile, source, []byte(test.page))
			if (err != nil) != test.refused || len(findings) != test.findings {
				t.Fatalf("findings %v, error %v", findings, err)
			}
		})
	}
}

func TestVocabularyDigestDifferenceNamesTheRetrievedSource(t *testing.T) {
	for label, want := range map[string]string{
		activityVocabulary: "retrieved Recommendation bytes differ from source_digest",
		fipaVocabulary:     "retrieved specification artifact bytes differ from source_digest",
		attackVocabulary:   "source_digest differs from the reviewed lock manifest",
	} {
		findings := vocabularyRawDigestFindings(vocabularyProfile{label: label, path: "snapshot.json"}, newMapping(), []byte("bytes"))
		if len(findings) != 1 || findings[0] != "snapshot.json: "+want {
			t.Errorf("%s: %v", label, findings)
		}
	}
}
