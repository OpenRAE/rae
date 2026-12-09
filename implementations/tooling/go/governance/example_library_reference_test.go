package governance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

const exampleLibraryTestCatalog = "examples/library/catalog.yaml"

func TestExampleLibraryMissingCatalog(t *testing.T) {
	checkExampleLibraryMissingCatalog(t, t.TempDir())
}

func TestExampleLibraryAppliesMatchingPolicyException(t *testing.T) {
	root := t.TempDir()
	testWrite(t, root, "tools/policy/exceptions.yaml", []byte(`exceptions:
  - rule_id: example-library-missing
    paths:
      - examples/library/catalog.yaml
`))
	checkClaimTestReport(t, ResearchRequest{Tool: "example-library", Root: root})
}

func TestExampleLibraryCatalogFindingsInReferenceOrder(t *testing.T) {
	root := t.TempDir()
	testWrite(t, root, exampleLibraryTestCatalog, []byte(`library: wrong-library
version: 0
requirement_refs: [OTHER-001]
surfaces: []
`))
	request := ResearchRequest{Tool: "example-library", Root: root}
	finding := func(rule, message string) Finding {
		return claimTestFinding(exampleLibraryTestCatalog, "example-library-"+rule, message)
	}
	checkClaimTestReport(t, request,
		finding("field", "missing required top-level field: source_refs"),
		finding("name", "library must be 'raes-example-pattern-library'; got 'wrong-library'"),
		finding("version", "version must be a positive integer"),
		finding("requirement-ref", "requirement_refs must include AUT-806"),
		finding("field-type", "surfaces must be a mapping"),
	)
}

func TestExampleLibraryCatalogFileAdmission(t *testing.T) {
	for _, test := range []struct{ name, contents, rule, message string }{
		{"not-a-mapping", "[]\n", "shape", exampleLibraryTestCatalog + " must be a YAML mapping at the top level"},
		{"invalid-utf8", "library: \xff\n", "parse", "failed to parse " + exampleLibraryTestCatalog},
		{"invalid-date", "library: 2026-02-30\n", "parse", "failed to parse " + exampleLibraryTestCatalog},
		{"overlarge-integer", "version: " + strings.Repeat("1", 4301) + "\n", "parse", "failed to parse " + exampleLibraryTestCatalog},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			testWrite(t, root, exampleLibraryTestCatalog, []byte(test.contents))
			request := ResearchRequest{Tool: "example-library", Root: root}
			checkClaimTestReport(t, request, claimTestFinding(exampleLibraryTestCatalog, "example-library-"+test.rule, test.message))
		})
	}
}

func TestExampleLibraryDoesNotReadUncontainedOrSpecialCatalog(t *testing.T) {
	t.Run("escaping-link", func(t *testing.T) {
		root, catalog := exampleLibraryCatalogLocation(t)
		outside := t.TempDir()
		testWrite(t, outside, "catalog.yaml", []byte("[]\n"))
		if err := os.Symlink(filepath.Join(outside, "catalog.yaml"), catalog); err != nil {
			t.Fatal(err)
		}
		checkExampleLibraryMissingCatalog(t, root)
	})
	t.Run("fifo", func(t *testing.T) {
		root, catalog := exampleLibraryCatalogLocation(t)
		if err := unix.Mkfifo(catalog, 0o600); err != nil {
			t.Fatal(err)
		}
		checkExampleLibraryMissingCatalog(t, root)
	})
}

func exampleLibraryCatalogLocation(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	catalog := filepath.Join(root, exampleLibraryTestCatalog)
	if err := os.MkdirAll(filepath.Dir(catalog), 0o700); err != nil {
		t.Fatal(err)
	}
	return root, catalog
}

func checkExampleLibraryMissingCatalog(t *testing.T, root string) {
	t.Helper()
	request := ResearchRequest{Tool: "example-library", Root: root}
	checkClaimTestReport(t, request, claimTestFinding(exampleLibraryTestCatalog, "example-library-missing", "missing "+exampleLibraryTestCatalog))
}
