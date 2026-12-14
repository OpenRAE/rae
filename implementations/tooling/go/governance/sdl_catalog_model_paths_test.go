package governance

import "testing"

func TestRegisteredReferenceStillRequiresNativeModelMembership(t *testing.T) {
	repo, err := openRepository("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.root.Close() })
	text, err := researchText(repo, sdlCatalogReferences)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := sdlCatalogTable(text, sdlCatalogReferenceHeading, "reference edge", 5)
	if err != nil {
		t.Fatal(err)
	}
	const source = "nodes.*.features[]"
	for _, row := range rows {
		if sdlCatalogUnquote(row.cells[0]) != source {
			continue
		}
		facts := sdlCatalogReferencesFacts{edges: map[string]sdlCatalogEdge{source: {target: "features"}}}
		references := []sdlCatalogReference{{source: source, owner: row.cells[4]}}
		if findings := facts.checkReferenceRows(repo, references, map[string]bool{source: true}); len(findings) != 0 {
			t.Fatalf("current native path refused: %v", findings)
		}
		findings := facts.checkReferenceRows(repo, references, map[string]bool{source: false})
		if len(findings) != 1 || findings[0].RuleID != "sdl-catalog-reference-path" {
			t.Fatalf("retained registry and prose hid a missing native field: %v", findings)
		}
		return
	}
	t.Fatal("the regression reference disappeared from the retained prose")
}

func TestNativeModelPathObservationRequiresEveryRequestedBoolean(t *testing.T) {
	for _, raw := range []string{`{}`, `{"source":null}`, `{"source":1}`, `{"other":true}`, `{"source":true,"extra":false}`} {
		if _, err := admitSDLCatalogModelPaths(object(researchEqualityValue(t, []byte(raw))), []string{"source"}); err == nil {
			t.Fatalf("invalid model membership accepted: %s", raw)
		}
	}
}
