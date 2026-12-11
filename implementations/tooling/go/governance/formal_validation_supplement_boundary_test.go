package governance

import "testing"

func TestFormalSatisfiabilitySupplementKeepsItsFiniteClaimBoundary(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, rule string
		edit       func(snapshot, analysis *mapping)
	}{
		{"retained", "", func(_, _ *mapping) {}},
		{"promoted-profile", "scope", func(_, a *mapping) { a.set("profile", "unbounded-proof") }},
		{"snapshot-execution", "snapshot-join", func(s, _ *mapping) { s.set("execution_id", "different") }},
		{"missing-limitations", "disclosure", func(_, a *mapping) { a.set("limitations", []any{}) }},
		{"missing-controls", "control-coverage", func(_, a *mapping) { a.set("cases", []any{}) }},
		{"duplicate-controls", "control-coverage", func(_, a *mapping) {
			first := dslRows(a.get("cases"))[0]
			a.set("cases", []any{first, first, first})
		}},
		{"missing-commands", "snapshot-commands", func(s, _ *mapping) { s.set("commands", nil) }},
		{"network-command", "snapshot-commands", func(s, _ *mapping) { object(dslRows(s.get("commands"))[0]).set("network", "enabled") }},
		{"missing-observations", "snapshot-coverage", func(s, _ *mapping) { s.set(researchObservationsField, nil) }},
		{"unreplayable-observation", "snapshot-disclosure", func(s, _ *mapping) { object(dslRows(s.get(researchObservationsField))[0]).set("replayable", false) }},
		{"control-outcome", "replay-drift", func(_, a *mapping) { object(dslRows(a.get("cases"))[0]).set("expected_outcome", "unregistered") }},
		{"unsafe-fixture", "case-path", func(_, a *mapping) { object(dslRows(a.get("cases"))[0]).set("fixture_path", "../outside.yaml") }},
		{"missing-case-limitation", "case-limit", func(_, a *mapping) { object(dslRows(a.get("cases"))[0]).set("limitation", "") }},
		{"model-digest", "snapshot-drift", func(_, a *mapping) {
			object(dslRows(a.get("cases"))[0]).set("expected_normalized_model_digest", "unpinned")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			release, snapshot, analysis := formalSupplementTestFixture(t)
			test.edit(snapshot, analysis)
			writeFormalSupplementTestDocuments(t, release, snapshot, analysis)
			release.validateScopeSupplement()
			if test.rule == "" {
				if len(release.findings) != 0 {
					t.Fatalf("retained supplement refused: %v", release.findings)
				}
				return
			}
			for _, finding := range release.findings {
				if finding.RuleID == "formal-satisfiability-"+test.rule {
					return
				}
			}
			t.Fatalf("missing %s refusal: %v", test.rule, release.findings)
		})
	}
}

func formalSupplementTestFixture(t *testing.T) (*formalRelease, *mapping, *mapping) {
	t.Helper()
	source, err := openRepository("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.root.Close() })
	release, err := loadFormalRelease(source, formalValidationTestDir+"bundles/satisfiability-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if !release.validatePins() || len(release.findings) != 0 {
		t.Fatal("retained supplement fixture has invalid pins")
	}
	snapshot, _ := release.supplementDocument(release.pins["satisfiability-snapshot"])
	analysis, _ := release.supplementDocument(release.pins["satisfiability-analysis"])
	root := t.TempDir()
	for _, row := range dslRows(analysis.get("cases")) {
		name := scientificString(object(row), "fixture_path")
		raw, readErr := readFormalBundleData(source, name)
		if readErr != nil {
			t.Fatal(readErr)
		}
		testWrite(t, root, name, raw)
	}
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.root.Close() })
	release.repo = repo
	return release, snapshot, analysis
}

func writeFormalSupplementTestDocuments(t *testing.T, release *formalRelease, snapshot, analysis *mapping) {
	t.Helper()
	for label, value := range map[string]*mapping{"satisfiability-snapshot": snapshot, "satisfiability-analysis": analysis} {
		raw, err := publicationJSON(value)
		if err != nil {
			t.Fatal(err)
		}
		pin := release.pins[label]
		testWrite(t, release.repo.dir, scientificString(pin, researchPathField), raw)
		pin.set("sha256", researchDigest(raw))
	}
}
