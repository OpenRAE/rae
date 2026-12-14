package main

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/profile"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type observedCompleteness struct {
	AssessmentRevision string                        `json:"assessment_revision"`
	Taxonomy           json.RawMessage               `json:"taxonomy"`
	Assessment         json.RawMessage               `json:"assessment"`
	Profiles           []observedCompletenessProfile `json:"profiles"`
}

type observedCompletenessProfile struct {
	ProfileID        string   `json:"profile_id"`
	Complete         bool     `json:"complete"`
	BlockingConcerns []string `json:"blocking_concerns"`
}

func observeCompleteness(schemas *validation.Validator) (observedCompleteness, error) {
	owner, err := profile.Load(schemas)
	if err != nil {
		return observedCompleteness{}, err
	}
	assessment, err := owner.CompletenessAssessment(profile.CurrentAssessmentRevision)
	if err != nil {
		return observedCompleteness{}, err
	}
	outcomes, err := profile.EvaluateCompleteness(owner.CompletenessTaxonomy(), assessment)
	if err != nil {
		return observedCompleteness{}, err
	}
	result := observedCompleteness{AssessmentRevision: assessment.Revision, Profiles: make([]observedCompletenessProfile, 0, len(outcomes))}
	for _, row := range outcomes {
		result.Profiles = append(result.Profiles, observedCompletenessProfile(row))
	}
	for _, document := range owner.Documents() {
		switch document.ContractID {
		case "scientific-completeness-taxonomy-v1":
			result.Taxonomy = document.JSON
		case "scientific-completeness-assessment-v1":
			if strings.HasSuffix(document.Path, "/delivery-assessment-"+assessment.Revision+".json") {
				result.Assessment = document.JSON
			}
		}
	}
	if len(result.Taxonomy) == 0 || len(result.Assessment) == 0 {
		return observedCompleteness{}, errors.New("packaged completeness documents are missing")
	}
	return result, nil
}

func observeContractFixture(validator *admission.Validator, request observationInput, limits ingress.Limits) *observationRefusal {
	sealed, err := admission.SealFixture(validator, request.contract, request.kind, request.data, limits)
	if err != nil {
		return modelRefusal(err, witnessDiagnostic(request.contract, request.data, err))
	}
	if err := validator.CheckPortable(request.contract, sealed, limits); err != nil {
		return modelRefusal(err, witnessDiagnostic(request.contract, sealed, err))
	}
	return nil
}
