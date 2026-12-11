package governance

import (
	"fmt"
	"testing"
)

func TestExampleLibraryRejectsMalformedObserverFacts(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, operation, method, reply string
		refused                        bool
		findings                       int
	}{
		{"scenario-shape", exampleSDLObserve, "scenario", `"result":{}`, true, 0},
		{"scenario-fields", exampleSDLObserve, "scenario", `"result":{"document":{},"authored_fields":[42],"diagnostics":[]}`, true, 0},
		{"scenario-diagnostics", exampleSDLObserve, "scenario", `"result":{"document":{},"authored_fields":[],"diagnostics":[42]}`, true, 0},
		{"scenario-advisory-shape", exampleSDLObserve, "scenario", `"result":{"document":{},"authored_fields":[],"diagnostics":[{"message":"review"}]}`, true, 0},
		{"scenario-advisory", exampleSDLObserve, "scenario", `"result":{"document":{},"authored_fields":[],"diagnostics":[{"code":"review","message":"review","path":"fixture.yaml"}]}`, false, 1},
		{"scenario-refusal", exampleSDLObserve, "scenario", `"refusal":{"code":"invalid","message":"refused","diagnostics":[]}`, false, 1},
		{"experiment-shape", exampleExperimentObserve, "experiment", `"result":{}`, true, 0},
		{"experiment-refusal", exampleExperimentObserve, "experiment", `"refusal":{"code":"invalid","message":"refused","diagnostics":[]}`, false, 1},
		{"catalog-shape", "catalog-facts", "catalog", `"result":{"fields":[]}`, true, 0},
		{"catalog-refusal", "catalog-facts", "catalog", `"refusal":{"code":"invalid","message":"refused","diagnostics":[]}`, true, 0},
		{"template-shape", exampleSDLObserve, "template", `"result":{}`, true, 0},
		{"imports-shape", exampleSDLObserve, "imports", `"result":{}`, true, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			envelope := fmt.Sprintf(`{"version":1,"operation":%q,%s}`, test.operation, test.reply)
			program, pin := claimTestObserver(t, "printf '%s\\n' '"+envelope+"'")
			observer, err := openResearchObserver(program, pin)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = observer.file.Close() })
			check := exampleLibraryCheck{observer: observer}
			count := 0
			switch test.method {
			case "scenario":
				var findings []Finding
				findings, err = check.scenario(t.Context(), exampleScenarioInput{name: "fixture.yaml", entryPath: "fixture.yaml", kind: "worked-example", subject: "fixture", entry: newMapping()})
				count = len(findings)
			case "experiment":
				var finding Finding
				finding, err = check.experiment(t.Context(), "fixture.yaml", nil)
				if finding.RuleID != "" {
					count = 1
				}
			case "catalog":
				err = check.loadSections(t.Context())
			case "template":
				_, _, err = check.readSDLTemplate(t.Context(), "fixture.yaml", nil)
			case "imports":
				_, err = check.exampleImportReferences(t.Context(), "fixture.yaml", nil)
			default:
				t.Fatal("unknown fixture method")
			}
			if (err != nil) != test.refused || count != test.findings {
				t.Fatalf("error = %v, findings = %d; want refusal %t and %d findings", err, count, test.refused, test.findings)
			}
		})
	}
}
