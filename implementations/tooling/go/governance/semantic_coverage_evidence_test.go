package governance

import (
	"fmt"
	"strings"
	"testing"
)

const (
	semanticFixtureWidget = "| Widget | ABC-001 | validation | `" + semanticFixtureCore + "`, `" + semanticFixtureTest + "` | active |"
	semanticFixtureImport = "from widget.core import VALUE\n"
	semanticFixtureAssert = "\ndef test_widget():\n    assert VALUE == 1\n"
)

func semanticEvidenceRepo(t *testing.T, rows, init, test string) string {
	t.Helper()
	root := semanticFixtureRepo(t, semanticFixtureTable(rows))
	testWrite(t, root, semanticFixtureCore, []byte("VALUE = 1\n"))
	testWrite(t, root, semanticFixtureInit, []byte(init))
	testWrite(t, root, semanticFixtureTest, []byte(test))
	return root
}

func semanticIntegrationFinding(family string) Finding {
	return semanticFixtureFinding("coverage-test-integration", semanticFixtureNote,
		family+": status 'active' requires at least one named test to import a realizing module (widget.core); the named tests import none of them — existence without integration")
}

func semanticStubFinding(path, function string, line int) Finding {
	return semanticFixtureFinding("coverage-stub-test", path,
		fmt.Sprintf("test function '%s' (line %d) has no assertion (no assert / pytest.raises / assert*); a zero-assertion test is not coverage", function, line))
}

func TestSemanticCoveragePythonEvidenceReference(t *testing.T) {
	missingImport := semanticIntegrationFinding("row 'Widget' (line 12)")
	for _, tc := range []struct {
		name, init, test string
		want             []Finding
	}{
		{"missing-module-import", "", "def test_widget():\n    assert True\n", []Finding{missingImport}},
		{"direct-import", "", semanticFixtureImport + semanticFixtureAssert, nil},
		{"direct-dotted-import-alias", "", "import widget.core as target\n\ndef test_widget():\n    assert target.VALUE == 1\n", nil},
		{"absolute-package-reexport", semanticFixtureImport, "from widget import VALUE\n" + semanticFixtureAssert, nil},
		{"relative-package-reexport", "from .core import VALUE\n", "from widget import VALUE\n" + semanticFixtureAssert, nil},
		{"relative-submodule-reexport", "from . import core\n", "from widget import core\n\ndef test_widget():\n    assert core.VALUE == 1\n", nil},
		{"bare-package-is-not-module-evidence", semanticFixtureImport, "import widget\n\ndef test_widget():\n    assert widget.VALUE == 1\n", []Finding{missingImport}},
		{"only-abstract-model-import", "", "from abstract_model import VALUE\n" + semanticFixtureAssert, []Finding{missingImport}},
		{"assertion-helper-with-independent-evidence-import", "", semanticFixtureImport + "from abstract_model import assert_expected\n\ndef test_widget():\n    assert_expected(VALUE)\n", nil},
		{"stub-function", "", semanticFixtureImport + "\ndef test_widget():\n    VALUE\n", []Finding{
			semanticStubFinding(semanticFixtureTest, "test_widget", 3),
		}},
		{"pytest-raises", "", semanticFixtureImport + "import pytest\n\ndef test_widget():\n    with pytest.raises(ValueError):\n        raise ValueError\n", nil},
		{"async-and-test-class", "", semanticFixtureImport + `
async def test_async():
    pytest.warns(UserWarning)

class TestWidget:
    def test_value(self):
        self.assertEqual(VALUE, 1)

class WidgetHelper:
    def test_ignored(self):
        pass

def helper():
    def test_nested():
        pass
`, nil},
		{"assertion-looking-text-is-inert", "", semanticFixtureImport + `
class TestWidget:
    async def test_stub(self):
        "assert VALUE"
        # pytest.raises(ValueError)
`, []Finding{semanticStubFinding(semanticFixtureTest, "test_stub", 4)}},
		{"syntax-error-cannot-supply-import", "", semanticFixtureImport + "def test_invalid(:\n", []Finding{missingImport}},
		{"invalid-utf8-cannot-supply-import", "", semanticFixtureImport + "# \xff\n", []Finding{missingImport}},
		{"comment-and-string-cannot-supply-import", "", "# from widget.core import VALUE\n'from widget.core import VALUE'\n\ndef test_widget():\n    assert True\n", []Finding{missingImport}},
		{"source-is-parsed-without-execution", "raise RuntimeError('package must not run')\n" + semanticFixtureImport,
			"raise RuntimeError('test module must not run')\nfrom widget import VALUE\n" + semanticFixtureAssert, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkSemanticFixture(t, semanticEvidenceRepo(t, semanticFixtureWidget, tc.init, tc.test), tc.want...)
		})
	}
}

func TestSemanticCoverageEvidenceOrder(t *testing.T) {
	secondTest := "implementations/python/tests/test_another.py"
	artifacts := "`" + semanticFixtureCore + "`, `" + semanticFixtureTest + "`, `" + secondTest + "`"
	first := "| Widget | broken | validation | " + artifacts + " | active |"
	second := "| Other | ABC-001 | validation | " + artifacts + " | active |"
	root := semanticEvidenceRepo(t, first+"\n"+second, "", "def test_z():\n    pass\n")
	testWrite(t, root, secondTest, []byte("def test_a():\n    pass\n\ndef test_b():\n    pass\n"))
	testWrite(t, root, semanticFixtureADR, []byte("ADR without a full link.\n"))
	checkSemanticFixture(t, root,
		semanticFixtureFinding("coverage-adr-unlinked", semanticFixtureADR,
			semanticFixtureADR+" no longer references the coverage note by path ("+semanticFixtureNote+" or "+semanticFixtureLink+")"),
		semanticFixtureFinding("coverage-owner", semanticFixtureNote, "row 'Widget' (line 12): invalid requirement UID 'broken'"),
		semanticIntegrationFinding("row 'Widget' (line 12)"),
		semanticIntegrationFinding("row 'Other' (line 13)"),
		semanticStubFinding(secondTest, "test_a", 1),
		semanticStubFinding(secondTest, "test_b", 4),
		semanticStubFinding(semanticFixtureTest, "test_z", 1),
	)
}

func TestSemanticCoverageReportReference(t *testing.T) {
	thin := strings.ReplaceAll(semanticFixtureWidget, semanticFixtureTest, "implementations/python/tests/test_missing.py")
	thin = strings.ReplaceAll(thin, "Widget", "alpha")
	partial := "| Evidence | ABC-003 | observation | `" + semanticFixtureSpec + "` | partial |"
	unknown := "| Invisible | ABC-004 | n/a | n/a | unknown |"
	rows := strings.Join([]string{semanticFixtureWidget, thin, semanticFixturePlanned, partial, unknown}, "\n")
	root := semanticEvidenceRepo(t, rows, "", semanticFixtureImport+semanticFixtureAssert)
	alt := "docs/alternate.md"
	testWrite(t, root, alt, []byte(semanticFixtureTable(rows)))
	// The report does not inspect ADR linkage, apply waivers, or gate thin rows.
	testWrite(t, root, semanticFixtureADR, []byte("Unlinked ADR.\n"))
	testWrite(t, root, "tools/policy/exceptions.yaml", []byte("not: [valid"))
	want := `Semantic coverage report (SEM-200, ADR-016)

## active (2)
  - alpha [ABC-001]: 1 test(s), 1 phase(s), modules 0/1 imported  THIN
  - Widget [ABC-001]: 1 test(s), 1 phase(s), modules 1/1 imported

## partial (1)
  - Evidence [ABC-003]: 0 test(s), 1 phase(s), no importable modules

## planned (1)
  - Assessment semantics [SEM-206, DSL-110]: 0 test(s), 0 phase(s), no importable modules
`
	for _, tc := range []struct{ name, note, text string }{
		{"default", "", want},
		{"override", alt, want},
		{"missing", "docs/absent.md", "coverage note not found: docs/absent.md"},
		{"unparseable", semanticFixtureSpec, "coverage note unparseable: coverage note is missing the '## Coverage Model' section"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := CheckResearch(t.Context(), ResearchRequest{Tool: "semantic-coverage", Root: root, Mode: "report", NotePath: tc.note})
			if err != nil || report.ExitCode != 0 || len(report.Findings) != 0 || report.Text != tc.text {
				t.Errorf("report = %+v, error %v, want exit 0 with no findings and text %q", report, err, tc.text)
			}
		})
	}
}
