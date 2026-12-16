package conformance

import (
	"slices"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func (r *Runner) featureCases(target Target, profile string) ([]portable.Case, error) {
	manifestDigest, err := r.checker.ManifestDigest(target.Manifest)
	if err != nil {
		return nil, err
	}
	validator, err := liveAdmission()
	if err != nil {
		return nil, err
	}
	rows := declaredFeatures(target, func(feature string) bool {
		return policyFeature(feature) || slices.Contains([]string{"tool_affordances", "scoped_tool_affordances"}, feature)
	})
	results := make([]portable.Case, 0, len(rows))
	for _, row := range rows {
		feature := stringValue(row, "feature")
		level := stringValue(row, "support_level")
		result := portable.Case{Name: "participant-feature-support-" + feature, Contract: manifestContract, Valid: true, Passed: true, Feature: feature, Declared: level, Effective: level, FiniteScope: "Static manifest declaration for target " + targetName(target) + " under profile " + profile + "; no unexecuted participant behavior is quantified.", EvidenceRefs: stringsOf(listValue(row, keyEvidenceRefs)), Limitations: append(stringsOf(listValue(row, "limitation_refs")), "Manifest validity and finite conformance do not establish runtime realization."), ExplicitNonClaims: []string{"Does not establish native participant-policy enforcement.", "Does not establish noninterference, trace equivalence, or bisimulation.", "Does not establish behavior outside the named target, profile, corpus, and cases."}}
		if level != supportUnsupported {
			gaps, checkErr := admission.ParticipantFeatureSupportGaps(validator, target.Manifest, []string{feature}, level)
			if checkErr != nil || len(gaps) > 0 {
				result.Effective = ""
				appendFailure(&result, "conformance.participant-feature-support-invalid", feature)
			}
		}
		if feature == "tool_affordances" || feature == "scoped_tool_affordances" {
			result.ManifestDigest = manifestDigest
			result.Effective = ""
		}
		results = append(results, result)
	}
	return results, nil
}
