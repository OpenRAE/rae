package governance

import (
	"maps"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestExampleImportNamesOnlyALocalFile(t *testing.T) {
	for _, test := range []struct{ source, file, want string }{
		{"local:shared/module.yaml", "", "examples/library/shared/module.yaml"},
		{"", "sibling.yaml", "examples/library/sibling.yaml"},
		{"local:../outside.yaml", "", ""},
		{"local:/etc/passwd", "", ""},
		{"", "nested/../../outside.yaml", ""},
		{"https://example.test/module.yaml", "sibling.yaml", ""},
		{"", "", ""},
	} {
		row := newMapping()
		row.set("source", test.source)
		row.set(researchPathField, test.file)
		if got := exampleLocalImport("examples/library/entry.yaml", row); got != test.want {
			t.Errorf("source %q path %q: got %q, want %q", test.source, test.file, got, test.want)
		}
	}
}

func TestExampleImportsReadEachContainedModuleOnce(t *testing.T) {
	root := t.TempDir()
	testWrite(t, root, "examples/library/module.yaml", []byte("module"))
	testWrite(t, root, "outside.yaml", []byte("outside"))
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.root.Close() })
	// The observer reports the same imports for the entry and for its module.
	reply := `{"version":1,"operation":"` + exampleSDLObserve + `","result":{"document":{"imports":[{"source":"local:module.yaml"},{"source":"local:missing.yaml"},{"source":"local:../../outside.yaml"}]},"authored_fields":[],"diagnostics":[]}}`
	program, pin := claimTestObserver(t, "printf '%s\\n' '"+reply+"'")
	observer, err := openResearchObserver(program, pin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = observer.file.Close() })
	check := exampleLibraryCheck{repo: repo, observer: observer}
	sources := map[string][]byte{"examples/library/entry.yaml": []byte("entry")}
	if err := check.exampleImports(t.Context(), "examples/library/entry.yaml", sources); err != nil {
		t.Fatal(err)
	}
	want := []string{"examples/library/entry.yaml", "examples/library/module.yaml"}
	if diff := cmp.Diff(want, slices.Sorted(maps.Keys(sources))); diff != "" {
		t.Fatalf("admitted sources (-want +got):\n%s", diff)
	}
}
