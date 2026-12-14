package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/concept"
	"github.com/OpenRAE/rae/implementations/go/contract/profile"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type claimWire struct {
	TaxonomyID         string `json:"taxonomy_id"`
	TaxonomyRevision   string `json:"taxonomy_revision"`
	RelationID         string `json:"relation_id"`
	LeftCarrier        string `json:"left_carrier_ref"`
	RightCarrier       string `json:"right_carrier_ref"`
	Projection         string `json:"observation_projection_ref"`
	ProjectionRevision string `json:"observation_projection_revision"`
	Profile            string `json:"relation_parameter_profile_ref"`
	ProfileRevision    string `json:"relation_parameter_profile_revision"`
	AssuranceAxis      string `json:"assurance_axis"`
	QuantifierScope    string `json:"quantifier_scope"`
	EvidenceScope      string `json:"evidence_scope"`
}

func (wire claimWire) claim() profile.BehavioralClaim {
	return profile.BehavioralClaim{
		TaxonomyID: wire.TaxonomyID, TaxonomyRevision: wire.TaxonomyRevision, RelationID: wire.RelationID,
		LeftCarrierRef: wire.LeftCarrier, RightCarrierRef: wire.RightCarrier,
		ObservationProjectionRef: wire.Projection, ObservationProjectionRevision: wire.ProjectionRevision,
		ProfileRef: wire.Profile, ProfileRevision: wire.ProfileRevision, AssuranceAxis: wire.AssuranceAxis,
	}
}

func observe(ctx context.Context, request observationInput) (observationOutput, error) {
	if err := ctx.Err(); err != nil {
		return observationOutput{}, err
	}
	switch request.operation {
	case referencePathsOp:
		return observeReferencePaths(ctx, request.referencePaths)
	case formalParticipantOp:
		return observeFormalParticipant(ctx, request.formalParticipant)
	case formalAnalysisOp:
		return observeFormalAnalysis(ctx, request.formalAnalysis)
	case familiesOp:
		return observationOutput{Version: 1, Operation: request.operation, Result: observeRuntimeFamilies()}, nil
	case portableSDLOp:
		return observePortableSDL(ctx, request)
	case coverageContractOp:
		return observeCoverageContract(ctx, request)
	case sdlExampleOp, expExampleOp:
		return observeExample(ctx, request)
	case catalogFactsOp, referenceFactsOp:
		return observeSDLCatalog(ctx, request.operation)
	default:
		return observeContract(ctx, request)
	}
}

func observeContract(ctx context.Context, request observationInput) (observationOutput, error) {
	schemas, err := validation.New(nil)
	if err != nil {
		return observationOutput{}, err
	}
	if request.operation == completenessOp {
		result, evaluationErr := observeCompleteness(schemas)
		if evaluationErr != nil {
			return observationOutput{}, evaluationErr
		}
		return observationOutput{Version: 1, Operation: request.operation, Result: result}, ctx.Err()
	}
	validator, err := admission.NewWithSchemas(schemas)
	if err != nil {
		return observationOutput{}, err
	}
	response := observationOutput{Version: 1, Operation: request.operation}
	limits := ingress.Limits{MaxBytes: envelopeBytes, MaxDepth: envelopeDepth}
	switch request.operation {
	case catalogOp:
		if _, err = validator.Validate("behavioral-relations-v1", request.data, limits, nil); err != nil {
			response.Refusal = modelRefusal(err, err.Error())
		}
	case claimOp:
		refusal, checkErr := observeClaim(validator, schemas, request.data, limits)
		if checkErr != nil {
			return observationOutput{}, checkErr
		}
		if refusal.Code != "" {
			response.Refusal = &refusal
		}
	case fixtureOp:
		response.Refusal = observeContractFixture(validator, request, limits)
	}
	if response.Refusal == nil {
		response.Result = struct{}{}
	}
	return response, ctx.Err()
}

func observeClaim(validator *admission.Validator, schemas *validation.Validator, data []byte, limits ingress.Limits) (observationRefusal, error) {
	var wire claimWire
	decodeErr := json.Unmarshal(data, &wire)
	if err := validator.CheckModelFragment("experiment-study-v1", "#/$defs/BehavioralClaimBindingModel", data, limits); err != nil {
		return *modelRefusal(err, claimModelMessage(wire, data, err)), nil
	}
	if decodeErr != nil {
		return observationRefusal{}, decodeErr
	}
	authority, err := concept.Load(schemas)
	if err != nil {
		return observationRefusal{}, err
	}
	profiles, err := profile.Load(schemas)
	if err != nil {
		return observationRefusal{}, err
	}
	claim := wire.claim()
	if err := profiles.CheckBehavioralClaim(authority, claim, nil); err != nil {
		return *modelRefusal(err, claimJoinMessage(authority, profiles, claim)), nil
	}
	return observationRefusal{}, nil
}

func modelRefusal(err error, message string) *observationRefusal {
	code := "invalid-input"
	if owner, ok := errors.AsType[interface {
		error
		Code() string
	}](err); ok {
		code = owner.Code()
	}
	pointers := validation.InstancePointers(err)
	diagnostics := make([]observationDiagnostic, 0, len(pointers))
	for _, pointer := range pointers {
		diagnostics = append(diagnostics, observationDiagnostic{Code: code, Pointer: pointer})
	}
	return &observationRefusal{Code: code, Message: message, Diagnostics: diagnostics}
}

func claimModelMessage(wire claimWire, data []byte, err error) string {
	switch wire.QuantifierScope {
	case "all-admitted-inputs", "all-traces", "all-strategies":
		if wire.EvidenceScope != "" && wire.EvidenceScope != "model-check" && wire.EvidenceScope != "proof" {
			return claimDiagnostic(data, "universal quantification requires model-check or proof evidence")
		}
	}
	return err.Error()
}

func claimJoinMessage(authority *concept.Authority, profiles *profile.Profiles, claim profile.BehavioralClaim) string {
	catalog, err := authority.RelationCatalog(claim.TaxonomyRevision)
	if err != nil {
		return "behavioral claim binding names an unsupported catalog revision"
	}
	if catalog.TaxonomyID != claim.TaxonomyID {
		return "behavioral claim binding taxonomy coordinates do not match the canonical catalog"
	}
	relation, exists := catalog.Relation(claim.RelationID)
	if !exists {
		return fmt.Sprintf("behavioral claim binding references unknown relation '%s'", claim.RelationID)
	}
	if relation.ProjectionRequired && claim.ObservationProjectionRef == "" {
		return fmt.Sprintf("relation '%s' requires an observation projection binding", claim.RelationID)
	}
	return claimProfileMessage(profiles, claim)
}

func claimProfileMessage(profiles *profile.Profiles, claim profile.BehavioralClaim) string {
	switch {
	case claim.ProfileRef == "":
		return fmt.Sprintf("relation '%s' requires a relation parameter profile binding", claim.RelationID)
	case claim.AssuranceAxis == "":
		return fmt.Sprintf("relation '%s' requires an assurance axis", claim.RelationID)
	}
	profileValue, err := profiles.RelationProfile(claim.ProfileRef, claim.ProfileRevision)
	if err != nil {
		return "behavioral claim binding names an unsupported profile revision"
	}
	return claimProfileMismatch(claim, profileValue)
}

func claimProfileMismatch(claim profile.BehavioralClaim, exact profile.RelationProfile) string {
	const mismatch = " does not match the resolved profile"
	crossing := exact.ParameterKind == profile.CrossingKind || exact.ParameterKind == profile.CrossingMultiKind
	if crossing && claim.RightCarrierRef != exact.RightCarrierRef {
		return "behavioral claim binding right carrier" + mismatch
	}
	for _, pair := range [][3]string{
		{exact.ID, claim.ProfileRef, "profile identity"},
		{exact.Revision, claim.ProfileRevision, "profile revision"},
		{exact.TaxonomyID, claim.TaxonomyID, "profile taxonomy id"},
		{exact.TaxonomyRevision, claim.TaxonomyRevision, "profile taxonomy revision"},
		{exact.RelationID, claim.RelationID, "profile relation"},
		{exact.LeftCarrierRef, claim.LeftCarrierRef, "profile carrier"},
		{exact.ObservationProjectionRef, claim.ObservationProjectionRef, "profile observation projection"},
		{exact.ObservationProjectionRevision, claim.ObservationProjectionRevision, "profile observation projection revision"},
	} {
		if pair[0] != pair[1] {
			return "behavioral claim binding " + pair[2] + mismatch
		}
	}
	return "behavioral claim binding does not match the resolved profile"
}
