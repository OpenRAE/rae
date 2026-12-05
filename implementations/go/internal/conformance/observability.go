package conformance

import (
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// observabilityDiagnostics ties the run carriers together: an augmentation
// disclosure names its portable affected carriers and keeps its evidence, and
// a run-scoped capture refinement keeps the authored requirement and its
// evidence. The contract check has already checked the run.
func observabilityDiagnostics(data []byte) []diagnostic.Diagnostic {
	var run struct {
		Augmentations []augmentationDisclosure `json:"augmentation_disclosures"`
		Refinements   []struct {
			Kind     string            `json:"concern_kind"`
			ID       string            `json:"concern_id"`
			Authored json.RawMessage   `json:"authored_ref"`
			Evidence []json.RawMessage `json:"evidence_refs"`
		} `json:"realized_form_disclosures"`
	}
	if json.Unmarshal(data, &run) != nil {
		return []diagnostic.Diagnostic{newDiagnostic(CodeSchemaInvalid, contractExperimentRun, "The run could not be read.")}
	}
	diagnostics := []diagnostic.Diagnostic{}
	for _, item := range run.Augmentations {
		diagnostics = append(diagnostics, item.diagnostics()...)
	}
	for _, item := range run.Refinements {
		if item.Kind != "capture-window" && item.Kind != "measurement-channel" {
			continue
		}
		address := "experiment-run-v1.realized_form_disclosures." + item.ID
		if len(item.Authored) == 0 || string(item.Authored) == "null" {
			diagnostics = append(diagnostics, newDiagnostic(CodeObservabilityInvalid, address+".authored_ref", "Run-level requirement refinements must keep the authored reference."))
		}
		if len(item.Evidence) == 0 {
			diagnostics = append(diagnostics, newDiagnostic(CodeObservabilityInvalid, address+".evidence_refs", "Run-level requirement refinements must keep their supporting evidence references."))
		}
	}
	return diagnostics
}

// augmentationDisclosure is one run augmentation disclosure.
type augmentationDisclosure struct {
	ID       string            `json:"augmentation_id"`
	Affected []json.RawMessage `json:"affected_refs"`
	Carriers []struct {
		Kind string `json:"ref_kind"`
	} `json:"carrier_refs"`
	Purpose  string            `json:"purpose"`
	Evidence []json.RawMessage `json:"evidence_refs"`
}

// diagnostics requires affected references, a portable carrier and, for an
// evidence-bearing purpose, supporting evidence references.
func (d augmentationDisclosure) diagnostics() []diagnostic.Diagnostic {
	portable := []string{"apparatus-context", "capture-spec", "derived-measure", "evidence-record", "manifest", "measurement-channel", "profile", "run", "scenario-snapshot"}
	address := "experiment-run-v1.augmentation_disclosures." + d.ID
	diagnostics := []diagnostic.Diagnostic{}
	if len(d.Affected) == 0 {
		diagnostics = append(diagnostics, newDiagnostic(CodeObservabilityInvalid, address+".affected_refs", "Augmentation disclosures must name their affected references."))
	}
	carried := false
	for _, carrier := range d.Carriers {
		carried = carried || slices.Contains(portable, carrier.Kind)
	}
	if !carried {
		diagnostics = append(diagnostics, newDiagnostic(CodeObservabilityInvalid, address+".carrier_refs", "Augmentation disclosures must cite at least one portable carrier reference."))
	}
	if (d.Purpose == "evidence" || d.Purpose == "evaluation" || d.Purpose == "comparability") && len(d.Evidence) == 0 {
		diagnostics = append(diagnostics, newDiagnostic(CodeObservabilityInvalid, address+".evidence_refs", "This augmentation purpose must keep its supporting evidence references."))
	}
	return diagnostics
}
