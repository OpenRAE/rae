package governance

import (
	"fmt"
	"strings"
	"testing"
)

const (
	semanticFixtureWidget = "| Widget | ABC-001 | validation | `" + semanticFixtureCore + "`, `" + semanticFixtureTest + "` | active |"
	semanticFixtureImport = "package check\n\nimport (\n\t\"testing\"\n\n\t\"example.test/product/widget/core\"\n)\n"
	semanticFixtureAssert = "\nfunc TestWidget(t *testing.T) {\n\tif core.Value != 1 {\n\t\tt.Fatal(core.Value)\n\t}\n}\n"
	semanticFixtureBare   = "package check\n\nimport \"testing\"\n"
	semanticFixtureHelper = "implementations/go/widget/check/helpers_test.go"
)

func semanticEvidenceRepo(t *testing.T, rows, helper, test string) string {
	t.Helper()
	root := semanticFixtureRepo(t, semanticFixtureTable(rows))
	testWrite(t, root, semanticFixtureCore, []byte("package core\n\nconst Value = 1\n"))
	if helper != "" {
		testWrite(t, root, semanticFixtureHelper, []byte(helper))
	}
	testWrite(t, root, semanticFixtureTest, []byte(test))
	return root
}

func semanticIntegrationFinding(family string) Finding {
	return semanticFixtureFinding("coverage-test-integration", semanticFixtureNote,
		family+": status 'active' requires at least one named test to be in or import a realizing package (implementations/go/widget/core); the named tests reach none of them — existence without integration")
}

func semanticStubFinding(path, function string, line int) Finding {
	return semanticFixtureFinding("coverage-stub-test", path,
		fmt.Sprintf("test function '%s' (line %d) cannot report a failure; a zero-assertion test is not coverage", function, line))
}

func TestSemanticCoverageGoEvidence(t *testing.T) {
	missingImport := semanticIntegrationFinding("row 'Widget' (line 12)")
	stub := func(name string, line int) []Finding {
		return []Finding{semanticStubFinding(semanticFixtureTest, name, line)}
	}
	for _, tc := range []struct {
		name, helper, test string
		want               []Finding
	}{
		{"missing-package-import", "", semanticFixtureBare + "\nfunc TestWidget(t *testing.T) { t.Error() }\n", []Finding{missingImport}},
		{"direct-import", "", semanticFixtureImport + semanticFixtureAssert, nil},
		{"import-alias", "", strings.Replace(semanticFixtureImport, "\t\"example", "\ttarget \"example", 1) + "\nfunc TestWidget(t *testing.T) { t.Error(target.Value) }\n", nil},
		{"parent-package-is-not-package-evidence", "", strings.Replace(semanticFixtureImport, "/core", "", 1) + "\nfunc TestWidget(t *testing.T) { t.Error() }\n", []Finding{missingImport}},
		{"other-module-with-the-same-suffix", "", strings.Replace(semanticFixtureImport, "example.test/product", "example.test/other", 1) + semanticFixtureAssert, []Finding{missingImport}},
		{"stub-function", "", semanticFixtureImport + "\nfunc TestWidget(t *testing.T) { _ = core.Value }\n", stub("TestWidget", 9)},
		{"stub-fuzz-function", "", semanticFixtureImport + "\nfunc FuzzWidget(f *testing.F) { f.Add(core.Value) }\n", stub("FuzzWidget", 9)},
		{"assertion-in-package-helper", "package check\n\nimport \"testing\"\n\nfunc check(t *testing.T) { report(t) }\n\nfunc report(t *testing.T) { t.FailNow() }\n",
			semanticFixtureImport + "\nfunc TestWidget(t *testing.T) { check(t) }\n", nil},
		{"helper-without-assertion", "package check\n\nimport \"testing\"\n\nfunc check(t *testing.T) { t.Helper(); again(t) }\n\nfunc again(t *testing.T) { check(t) }\n",
			semanticFixtureImport + "\nfunc TestWidget(t *testing.T) { check(t) }\n", stub("TestWidget", 9)},
		{"assertion-in-subtest", "", semanticFixtureImport + "\nfunc TestWidget(t *testing.T) {\n\tt.Run(\"case\", func(t *testing.T) { t.Errorf(\"%d\", core.Value) })\n}\n", nil},
		{"non-tests-are-ignored", "", semanticFixtureImport + semanticFixtureAssert + "\nfunc TestMain(m *testing.M) { m.Run() }\n\nfunc helper() {}\n\ntype suite struct{}\n\nfunc (suite) TestIgnored() {}\n", nil},
		{"assertion-looking-text-is-inert", "", semanticFixtureImport + "\nfunc TestStub(t *testing.T) {\n\t// t.Fatal(core.Value)\n\t_ = \"t.Fatal(core.Value)\"\n}\n", stub("TestStub", 9)},
		{"syntax-error-cannot-supply-import", "", semanticFixtureImport + "func TestInvalid(\n", []Finding{missingImport}},
		{"invalid-utf8-cannot-supply-import", "", semanticFixtureImport + "// \xff\n", []Finding{missingImport}},
		{"comment-and-string-cannot-supply-import", "", semanticFixtureBare + "\n// import \"example.test/product/widget/core\"\nfunc TestWidget(t *testing.T) { t.Error(`import \"example.test/product/widget/core\"`) }\n", []Finding{missingImport}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkSemanticFixture(t, semanticEvidenceRepo(t, semanticFixtureWidget, tc.helper, tc.test), tc.want...)
		})
	}
}

func TestSemanticCoverageSamePackageEvidence(t *testing.T) {
	name := "implementations/go/widget/core/core_test.go"
	row := strings.ReplaceAll(semanticFixtureWidget, semanticFixtureTest, name)
	const body = "\n\nimport \"testing\"\n\nfunc TestValue(t *testing.T) { t.Error() }\n"
	root := semanticEvidenceRepo(t, row, "", "")
	testWrite(t, root, name, []byte("package core"+body))
	checkSemanticFixture(t, root)
	testWrite(t, root, name, []byte("package core_test"+body))
	checkSemanticFixture(t, root, semanticIntegrationFinding("row 'Widget' (line 12)"))
}

func TestSemanticCoverageEvidenceOrder(t *testing.T) {
	secondTest := "implementations/go/widget/check/another_test.go"
	artifacts := "`" + semanticFixtureCore + "`, `" + semanticFixtureTest + "`, `" + secondTest + "`"
	first := "| Widget | broken | validation | " + artifacts + " | active |"
	second := "| Other | ABC-001 | validation | " + artifacts + " | active |"
	root := semanticEvidenceRepo(t, first+"\n"+second, "", semanticFixtureBare+"\nfunc TestZ(t *testing.T) {}\n")
	testWrite(t, root, secondTest, []byte(semanticFixtureBare+"\nfunc TestA(t *testing.T) {}\n\nfunc TestB(t *testing.T) {}\n"))
	testWrite(t, root, semanticFixtureADR, []byte("ADR without a full link.\n"))
	checkSemanticFixture(t, root,
		semanticFixtureFinding("coverage-adr-unlinked", semanticFixtureADR,
			semanticFixtureADR+" no longer references the coverage note by path ("+semanticFixtureNote+" or "+semanticFixtureLink+")"),
		semanticFixtureFinding("coverage-owner", semanticFixtureNote, "row 'Widget' (line 12): invalid requirement UID 'broken'"),
		semanticIntegrationFinding("row 'Widget' (line 12)"),
		semanticIntegrationFinding("row 'Other' (line 13)"),
		semanticStubFinding(secondTest, "TestA", 5),
		semanticStubFinding(secondTest, "TestB", 7),
		semanticStubFinding(semanticFixtureTest, "TestZ", 5),
	)
}

func TestSemanticCoverageReportReference(t *testing.T) {
	thin := strings.ReplaceAll(semanticFixtureWidget, semanticFixtureTest, "implementations/go/widget/check/missing_test.go")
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
  - alpha [ABC-001]: 1 test(s), 1 phase(s), packages 0/1 tested  THIN
  - Widget [ABC-001]: 1 test(s), 1 phase(s), packages 1/1 tested

## partial (1)
  - Evidence [ABC-003]: 0 test(s), 1 phase(s), no Go packages

## planned (1)
  - Assessment semantics [SEM-206, DSL-110]: 0 test(s), 0 phase(s), no Go packages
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
