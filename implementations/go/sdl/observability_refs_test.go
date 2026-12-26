package sdl_test

import (
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const listenerRef = "nodes.siem.runtime.service_listeners.siem-http"

// checkObservabilityEdit parses the accepted scenario after one edit. An empty
// finding requires acceptance.
func checkObservabilityEdit(t *testing.T, old, replacement, finding string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/observability-refs.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	if !strings.Contains(source, old) {
		t.Fatal("the edit does not match the scenario")
	}
	_, err = sdl.ParseWithContext(t.Context(), []byte(strings.Replace(source, old, replacement, 1)), sdl.DefaultParseOptions())
	if finding == "" {
		if err != nil {
			t.Fatalf("ParseWithContext() refused the scenario: %v\n%s", err, boundaryFindings(err))
		}
		return
	}
	if found := boundaryFindings(err); !strings.Contains(found, finding) {
		t.Errorf("ParseWithContext() findings = %s; want a refusal that contains %q", found, finding)
	}
}

func TestObservabilityTargetsNeedTheQualifiedRuntimeName(t *testing.T) {
	checkObservabilityEdit(t, "name: observability-refs", "name: observability-refs", "")
	for name, edit := range map[string][3]string{
		"objective":    {"targets: [" + listenerRef + "]", "targets: [siem-http]", "Objective 'inspect-observability' target 'siem-http' does not reference any defined"},
		"interaction":  {"target: " + listenerRef + "\n        rationale", "target: siem-http\n        rationale", "Action contract 'inspect-dashboard' interaction[0] target 'siem-http' does not reference"},
		"relationship": {"target: " + listenerRef + "\naction_contracts", "target: siem-http\naction_contracts", "siem-http"},
	} {
		t.Run(name, func(t *testing.T) { checkObservabilityEdit(t, edit[0], edit[1], edit[2]) })
	}
}

func TestAuthoredEvidenceRequirementsStaySeparateFromObjectives(t *testing.T) {
	const objectives = `objectives:
  inspect-observability:
    owner: blue
    actions: [inspect-dashboard]
    targets: [` + listenerRef + `]
    success:
      assertions: [observability-inspected]
`
	const refused = "sdl.model.invalid /evidence_requirements/inspection-record"
	const source = "source_refs: [" + listenerRef + "]"
	for name, edit := range map[string][3]string{
		"without an objective":  {objectives, "", ""},
		"missing source":        {source, "source_refs: [nodes.missing]", "source_ref 'nodes.missing' does not reference any defined targetable element"},
		"bare source":           {source, "source_refs: [siem-http]", "source_ref 'siem-http' does not reference any defined targetable element"},
		"objective target":      {"targets: [" + listenerRef + "]", "targets: [evidence_requirements.inspection-record]", "target 'evidence_requirements.inspection-record' does not reference any defined"},
		"no collection bound":   {"    trigger_ref: conditions.observability-ready\n", "", refused},
		"unprovable media type": {"application/json", "application/vnd.tcpdump.pcap", refused},
	} {
		t.Run(name, func(t *testing.T) { checkObservabilityEdit(t, edit[0], edit[1], edit[2]) })
	}
}
