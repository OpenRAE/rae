package governance

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestProseSelectionUsesProtectedCatalogsAndFrozenADRs(t *testing.T) {
	root := t.TempDir()
	testWrite(t, root, adrManifest, []byte("adrs: []\n"))
	testWrite(t, root, identityManifest, []byte(`{"schema_version":"historical-identity-records/v3","records":[],"operational_bindings":[],"generated_history_records":[]}`))
	paths := []string{"docs/new.md", "CHANGELOG.md", "docs/requirements/ABC-001/requirement.md", adrDirectory + "/adr-900-frozen.md"}
	for _, name := range paths {
		testWrite(t, root, name, []byte("# Reference\n\n## Status\n\nsuperseded by ADR-901\n"))
	}
	got, err := Check(t.Context(), Request{Tool: "prose-selection", Root: root, Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	var selected struct {
		Maintained []string `json:"maintained"`
		Protected  []string `json:"protected"`
	}
	if decodeErr := json.Unmarshal([]byte(got.Text), &selected); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if got.ExitCode != 0 || !slices.Equal(selected.Maintained, paths[:1]) || !slices.Equal(selected.Protected, paths[1:]) {
		t.Fatalf("protected prose selection changed: %+v %+v", got, selected)
	}
	testWrite(t, root, identityManifest, []byte("{}"))
	got, err = Check(t.Context(), Request{Tool: "prose-selection", Root: root, Paths: paths})
	if err == nil && got.ExitCode == 0 {
		t.Fatal("malformed protected catalog permitted linting")
	}
}
