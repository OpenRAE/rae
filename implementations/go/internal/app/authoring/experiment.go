package authoring

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

// experimentExamples maps each example name to its allowlisted file.
var experimentExamples = map[string]string{ //nolint:gochecknoglobals // A fixed allowlist.
	"sweep":     "techvault-red-tactic-sweep.exp.yaml",
	"smoke":     "techvault-smoke-run.exp.yaml",
	"variation": "techvault-variation-selection.exp.yaml",
}

// ExperimentValidate validates an experiment specification. The admission
// owner enforces the 64 KiB experiment limit before decoding.
func (s *Service) ExperimentValidate(content string) (string, error) {
	if utf8Size(content) > maxInputBytes {
		return tooLarge, nil
	}
	spec, err := admission.ParseExperiment([]byte(content), nil)
	if err != nil {
		if category, known := fault.CategoryOf(err); !known || category != fault.InvalidInput {
			return "", err
		}
		return "VALIDATION ERROR — the experiment spec is invalid.\n\nDetails:\n" + refusalCode(err), nil
	}
	return experimentSummary(spec.JSON())
}

// refusalCode names the refusal without quoting the specification.
func refusalCode(err error) string {
	if classified, ok := errors.AsType[*fault.Error](err); ok {
		return classified.Code()
	}
	return "experiment-spec-invalid"
}

func experimentSummary(raw []byte) (string, error) {
	var spec struct {
		SpecID      string `json:"spec_id"`
		SpecVersion string `json:"spec_version"`
		TaskRef     struct {
			RefID string `json:"ref_id"`
		} `json:"task_ref"`
		Factors         map[string]any `json:"factors"`
		CaptureSpecRefs []any          `json:"capture_spec_refs"`
		RunPlan         struct {
			Allocation *struct {
				Compared []any `json:"compared_conditions"`
			} `json:"allocation"`
			TargetRunCount any            `json:"target_run_count"`
			Stochastic     []any          `json:"stochastic_controls"`
			Selection      map[string]any `json:"selection_policies"`
			RedVariants    map[string]any `json:"red_variant_selections"`
		} `json:"run_plan"`
	}
	if err := unmarshal(raw, &spec); err != nil {
		return "", err
	}
	source, count := "target_run_count", "  target run count: "+pyText(spec.RunPlan.TargetRunCount)
	if spec.RunPlan.Allocation != nil {
		source, count = "allocation", "  compared conditions: "+strconv.Itoa(len(spec.RunPlan.Allocation.Compared))
	}
	return strings.Join([]string{
		"VALID — experiment spec '" + spec.SpecID + "' (v" + spec.SpecVersion + ") parsed successfully.",
		"  task_ref: " + spec.TaskRef.RefID,
		"  run-count source: " + source,
		"  stochastic controls: " + strconv.Itoa(len(spec.RunPlan.Stochastic)),
		"  selection policies: " + strconv.Itoa(len(spec.RunPlan.Selection)),
		"  red-variant selections: " + strconv.Itoa(len(spec.RunPlan.RedVariants)),
		"  factors: " + strconv.Itoa(len(spec.Factors)),
		"  capture-spec refs: " + strconv.Itoa(len(spec.CaptureSpecRefs)),
		count,
	}, "\n"), nil
}

// ExperimentScaffold returns a starter experiment specification.
func (s *Service) ExperimentScaffold(complexity, specID, taskRefID string) string {
	templates := map[string]string{termMinimal: experimentMinimal, "sweep": experimentSweep, "variation": experimentVariation}
	template, ok := templates[strings.ToLower(strings.TrimSpace(complexity))]
	if !ok {
		return "Invalid complexity. Choose: 'minimal', 'sweep', or 'variation'."
	}
	return strings.ReplaceAll(strings.ReplaceAll(template, "{spec_id}", specID), "{task_ref_id}", taskRefID)
}

// ExperimentExample returns one allowlisted experiment example.
func (s *Service) ExperimentExample(name string) (string, error) {
	file, ok := experimentExamples[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		names := make([]string, 0, len(experimentExamples))
		for key := range experimentExamples {
			names = append(names, key)
		}
		slices.Sort(names)
		return "Unknown example '" + name + "'. Available: " + strings.Join(names, ", "), nil
	}
	return s.resource("examples/experiments/"+file, "Example file not found: "+file), nil
}
