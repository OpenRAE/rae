package authoring

import (
	"context"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

const trialSource = `name: trial
nodes:
  web:
    type: compute
    os: linux
    resources: {ram: 1 GiB, cpu: 1}
  db:
    type: compute
    os: linux
    resources: {ram: 1 GiB, cpu: 1}
relationships:
  link:
    type: connects_to
    source: web
    target: db
`

func trialEditor(t *testing.T) *Editor {
	t.Helper()
	parser, err := New(source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	editor, err := parser.Editor(context.Background(), Request{Source: []byte(trialSource), Name: "main.yaml"})
	if err != nil || !editor.Valid() {
		t.Fatalf("Editor() valid = %v, error = %v", err == nil && editor.Valid(), err)
	}
	return editor
}

// TestRelationshipTrialChecksOnlyTheEditedRelationship checks that a trial
// admits a relationship that constructs and refuses one that does not, and
// that a baseline that does not construct admits no trial.
func TestRelationshipTrialChecksOnlyTheEditedRelationship(t *testing.T) {
	editor := trialEditor(t)
	if editor.trialBaseline().normalized == nil {
		t.Fatal("the valid trial data has no baseline")
	}
	edited := editor.Data()
	object(object(edited[relationshipsField])["link"])[sourceField] = "db"
	if _, ok := editor.candidateFindings(edited, "link"); !ok {
		t.Error("candidateFindings() refused a relationship that constructs")
	}
	broken := editor.Data()
	object(broken[relationshipsField])["link"] = "not a mapping"
	if _, ok := editor.candidateFindings(broken, "link"); ok {
		t.Error("candidateFindings() admitted a relationship that does not construct")
	}
	unknown := editor.Data()
	if _, ok := editor.candidateFindings(unknown, "missing"); ok {
		t.Error("candidateFindings() admitted a relationship that the baseline does not hold")
	}
	invalid := trialEditor(t)
	invalid.trial = map[string]any{nameField: 1}
	if _, ok := invalid.candidateFindings(edited, "link"); ok {
		t.Error("candidateFindings() admitted a trial over a baseline that does not construct")
	}
}

// TestSpliceRelationshipKeepsTheBaseline checks that a splice copies the
// root and refuses a root or entry that it cannot find.
func TestSpliceRelationshipKeepsTheBaseline(t *testing.T) {
	baseline := ordered{{name: nameField, value: "trial"}, {name: relationshipsField, value: ordered{{name: "link", value: "old"}}}}
	spliced, ok := spliceRelationship(baseline, field{name: "link", value: "new"})
	if !ok {
		t.Fatal("spliceRelationship() refused a present relationship")
	}
	if got, _ := fieldNamed(spliced[1].value, "link"); got.value != "new" {
		t.Errorf("spliced relationship = %v, want new", got.value)
	}
	if got, _ := fieldNamed(baseline[1].value, "link"); got.value != "old" {
		t.Errorf("baseline relationship = %v after the splice, want old", got.value)
	}
	for name, root := range map[string]ordered{
		"no section":    {{name: nameField, value: "trial"}},
		"plain section": {{name: relationshipsField, value: map[string]any{}}},
		"no entry":      {{name: relationshipsField, value: ordered{{name: "other"}}}},
	} {
		if _, ok := spliceRelationship(root, field{name: "link"}); ok {
			t.Errorf("spliceRelationship(%s) = true, want false", name)
		}
	}
	if _, ok := fieldNamed("not a mapping", "link"); ok {
		t.Error("fieldNamed() found a field in a scalar")
	}
}
