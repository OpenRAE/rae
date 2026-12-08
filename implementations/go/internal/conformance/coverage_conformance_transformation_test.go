package conformance

import (
	"testing"
)

func TestTransformationSuiteRejectsUnavailableOrUnadmittedSDLSource(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	const descriptor = `{
	  "case_id": "rename-renameable-node", "operation": "rename-sdl-declaration/v1",
	  "source_contract": "sdl-authoring-input/v1", "source_path": "artifact-transformations-v1/cases/node.source",
	  "request": {"target_address":"nodes.host","new_local_name":"worker"},
	  "policy": {"allowed_loss_kinds":[]},
	  "expected": {"status":"success","identity_map":[{"before":"nodes.host","after":"nodes.worker"}]}
	}`
	for _, test := range []struct {
		name, source string
		wantPassed   bool
	}{
		{"missing source", "", false},
		{"invalid source", "name: [", false},
		{"unadmitted reference", "name: example\nnodes: {host: {type: compute}}\nrelationships: {link: {type: connects_to, source: host, target: missing}}\n", false},
		{"admitted source", "name: example\nnodes: {host: {type: compute}}\n", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := map[string]string{"node.json": descriptor}
			if test.source != "" {
				files["node.source"] = test.source
			}
			report, err := checker.CheckTransformations(t.Context(), transformationFixtures(t, files))
			if err != nil || len(report.Cases) != 1 || report.Passed != test.wantPassed {
				t.Fatalf("unexpected suite outcome %+v, error %v", report, err)
			}
			row := report.Cases[0]
			if row.Passed != test.wantPassed || (row.ReportDigest != "") != test.wantPassed {
				t.Fatalf("unexpected SDL transformation result: %+v", row)
			}
		})
	}
}
