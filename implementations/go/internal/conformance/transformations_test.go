package conformance

import (
	"encoding/json"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"
)

// The reference recorded the suite result; see
// testdata/reference_transformations.py.
func TestTransformationsMatchReferenceSuite(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("testdata/transformation-report.json")
	if err != nil {
		t.Fatal(err)
	}
	var want struct {
		Profile string `json:"profile"`
		Passed  bool   `json:"passed"`
		Cases   []struct {
			ID     string  `json:"case_id"`
			Passed bool    `json:"passed"`
			Status *string `json:"status"`
			Digest *string `json:"report_digest"`
		} `json:"cases"`
	}
	if err = json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	report, err := checker.CheckTransformations(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		ID, Status, Digest string
		Passed             bool
	}
	expected, got := []row{}, []row{}
	for _, item := range want.Cases {
		expected = append(expected, row{item.ID, deref(item.Status), deref(item.Digest), item.Passed})
	}
	for _, item := range report.Cases {
		got = append(got, row{item.ID, item.Status, item.ReportDigest, item.Passed})
	}
	if diff := cmp.Diff(expected, got); diff != "" {
		t.Errorf("CheckTransformations() mismatch (-want +got):\n%s", diff)
	}
	if report.Profile != want.Profile || report.Passed != want.Passed {
		t.Errorf("CheckTransformations() = (%q, %v), want (%q, %v)", report.Profile, report.Passed, want.Profile, want.Passed)
	}
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// overlay serves the packaged fixtures with a replaced case directory.
type overlay struct {
	base  fs.FS
	cases fstest.MapFS
}

func (o overlay) Open(name string) (fs.File, error) {
	if name == transformationCases || strings.HasPrefix(name, transformationCases+"/") {
		return o.cases.Open(name)
	}
	return o.base.Open(name)
}

func transformationFixtures(t *testing.T, cases map[string]string) fs.FS {
	t.Helper()
	base, _, err := fixtureTrees(Fixtures{})
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{transformationCases: &fstest.MapFile{Mode: fs.ModeDir}}
	for name, content := range cases {
		files[transformationCases+"/"+name] = &fstest.MapFile{Data: []byte(content)}
	}
	return overlay{base: base, cases: files}
}

// padded returns the packaged concept bindings, padded with trailing spaces
// to the given size.
func padded(t *testing.T, size int) string {
	t.Helper()
	_, raw := corpusDocument(t, "fixtures/concept-authority/external-concept-bindings-v1/valid/attack-enterprise.json")
	return string(raw) + strings.Repeat(" ", size-len(raw))
}

const canonicalCase = `{"case_id": "canonicalize-portable-contract", "operation": "canonicalize-portable-contract/v1",
 "source_contract": "external-concept-bindings/v1", "source_path": "concept-authority/external-concept-bindings-v1/valid/attack-enterprise.json",
 "request": {}, "policy": {"allowed_loss_kinds": []}, "expected": {"status": "success", "identity_map": []}}`

// A failed case fails alone and keeps a fixed failure description. Source:
// the artifact-transformation suite rules in the reference suite module.
func TestTransformationCaseFailuresStayLocal(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"a-valid.json":           canonicalCase,
		"b-oversize.json":        `{"case_id": "x", "padding": "` + strings.Repeat("a", caseByteLimit) + `"}`,
		"c-unknown-field.json":   strings.Replace(canonicalCase, `"request": {}`, `"request": {}, "extra": 1`, 1),
		"d-traversal.json":       strings.Replace(canonicalCase, "concept-authority/", "../concept-authority/", 1),
		"e-missing-source.json":  strings.Replace(canonicalCase, "attack-enterprise.json", "absent.json", 1),
		"f-wrong-status.json":    strings.Replace(canonicalCase, `"status": "success"`, `"status": "refused"`, 1),
		"g-bad-operation.json":   strings.Replace(canonicalCase, `"canonicalize-portable-contract/v1"`, `"rename-sdl-declaration/v1"`, 1),
		"h-not-json.json":        "{",
		"i-unknown-loss.json":    strings.Replace(canonicalCase, `"allowed_loss_kinds": []`, `"allowed_loss_kinds": ["other"]`, 1),
		"j-long-target.json":     strings.Replace(canonicalCase, `"request": {}`, `"request": {"target_address": "`+strings.Repeat("a", 4097)+`"}`, 1),
		"k-oversize-source.json": strings.Replace(canonicalCase, "concept-authority/external-concept-bindings-v1/valid/attack-enterprise.json", transformationCases+"/oversize.source", 1),
		"l-limit-source.json":    strings.Replace(strings.Replace(canonicalCase, "concept-authority/external-concept-bindings-v1/valid/attack-enterprise.json", transformationCases+"/limit.source", 1), `"canonicalize-portable-contract"`, `"limit-source"`, 1),
		"limit.source":           padded(t, portableByteLimit),
		"oversize.source":        padded(t, portableByteLimit+1),
		"ignored-not-a-case.txt": canonicalCase,
	}
	report, err := checker.CheckTransformations(t.Context(), transformationFixtures(t, cases))
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || len(report.Cases) != 12 {
		t.Fatalf("report passed = %v with %d cases, want a failed report with 12 cases", report.Passed, len(report.Cases))
	}
	for index, item := range report.Cases {
		want := index == 0 || index == len(report.Cases)-1
		if item.Passed != want || !want && item.Failure == "" {
			t.Errorf("case %q passed = %v, failure = %q; want passed = %v", item.ID, item.Passed, item.Failure, want)
		}
	}
	empty, err := checker.CheckTransformations(t.Context(), transformationFixtures(t, nil))
	if err != nil || empty.Passed {
		t.Errorf("an empty suite passed = %v, error = %v", empty.Passed, err)
	}
}

func TestCanonicalTransformationRefusesInvalidSourceBeforeReportingSuccess(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	const source = "concept-authority/external-concept-bindings-v1/valid/attack-enterprise.json"
	descriptor := strings.Replace(canonicalCase, source, transformationCases+"/candidate.source", 1)
	for _, row := range []struct{ name, source string }{
		{"unclosed object", `{`},
		{"duplicate object member", `{"profile":"one","profile":"two"}`},
		{"nonobject", `[]`},
		{"wrong portable contract", `{"schema_version":"runtime-snapshot/v1","entries":{}}`},
	} {
		t.Run(row.name, func(t *testing.T) {
			fixtures := transformationFixtures(t, map[string]string{"case.json": descriptor, "candidate.source": row.source})
			report, err := checker.CheckTransformations(t.Context(), fixtures)
			if err != nil || report.Passed || len(report.Cases) != 1 {
				t.Fatalf("malformed source yielded %+v, %v", report, err)
			}
			item := report.Cases[0]
			if item.Passed || item.ReportDigest != "" || item.Failure != "The transformation case could not run." {
				t.Fatalf("unadmitted source produced a derivation: %+v", item)
			}
		})
	}
}
