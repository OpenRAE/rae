package provider

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

var injectArtifactID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

const associatedManifestContract = "associated-artifact-manifest-v1"

func boundedInjectContents(contents map[string][]byte) bool {
	if len(contents) < 1 || len(contents) > 32 {
		return false
	}
	for id, content := range contents {
		if !injectArtifactID.MatchString(id) || len(content) > 65_536 || content == nil {
			return false
		}
	}
	return true
}

func validateInjectEvidence(owner *admission.Validator, evidence RetainedInjectEvidence, occurrence binding.InjectOccurrenceV1,
	outcome binding.InjectOccurrenceOutcomeV1, state string) error {
	body, err := json.Marshal(evidence.Manifest)
	if err != nil || owner.CheckPortable(associatedManifestContract, body, recordLimits()) != nil {
		return invalidRecord()
	}
	manifest, err := admission.LoadAssociatedManifest(owner, body, recordLimits())
	if err != nil {
		return invalidRecord()
	}
	scope, _ := manifest.Scope.Value()
	parent, _ := manifest.ParentRef.Value()
	kind, _ := parent.RefKind.Value()
	parentID, _ := parent.RefId.Value()
	scenario, _ := occurrence.Scenario.Value()
	scenarioID, _ := scenario.ArtifactId.Value()
	if scope != "scenario" || kind != "scenario" || parentID != scenarioID {
		return invalidRecord()
	}
	actual, err := admission.AssociatedArtifactSetDigest(manifest)
	expected, _ := manifest.SetDigest.Value()
	if err != nil || actual != expected || !validArtifactContents(manifest, evidence.Contents) {
		return invalidRecord()
	}
	return validateInjectEvidenceReferences(manifest, outcome, state)
}

func validArtifactContents(manifest binding.AssociatedArtifactManifestV1, contents map[string][]byte) bool {
	artifacts, _ := manifest.Artifacts.Value()
	if len(artifacts) != len(contents) {
		return false
	}
	for key, artifact := range artifacts {
		id, _ := artifact.ArtifactId.Value()
		bytes, found := contents[id]
		size, _ := artifact.SizeBytes.Value()
		declaredSize, sizeErr := size.Int64()
		visibility, _ := artifact.Sensitivity.Value()
		checksum, _ := artifact.Checksum.Value()
		hash, _ := checksum.Value.Value()
		if key != id || !found || sizeErr != nil || declaredSize != int64(len(bytes)) || visibility != "public" && visibility != "internal" ||
			!strings.EqualFold(strings.TrimPrefix(digest.SHA256(bytes), "sha256:"), hash) {
			return false
		}
	}
	return true
}

type injectEvidenceReference struct {
	Contract string `json:"contract_id"`
	ID       string `json:"artifact_id"`
	Digest   string `json:"digest"`
}

func validateInjectEvidenceReferences(manifest binding.AssociatedArtifactManifestV1, outcome binding.InjectOccurrenceOutcomeV1, state string) error {
	canonicalManifest, err := canonical(manifest)
	if err != nil {
		return err
	}
	id, _ := manifest.ManifestId.Value()
	expected := injectEvidenceReference{associatedManifestContract, id, digest.SHA256(canonicalManifest)}
	response, _ := outcome.Response.Value()
	raw, _ := response.Message.Value()
	var message struct {
		ProposedState string                   `json:"proposed_state"`
		Result        *injectEvidenceReference `json:"result"`
		Effects       struct {
			References []injectEvidenceReference `json:"evidence_refs"`
		} `json:"effects"`
	}
	if json.Unmarshal(raw, &message) != nil {
		return invalidRecord()
	}
	if message.ProposedState == "" {
		message.ProposedState = stateFailed
	}
	if state != message.ProposedState || message.Result != nil && *message.Result != expected ||
		slices.ContainsFunc(message.Effects.References, func(ref injectEvidenceReference) bool { return ref != expected }) {
		return invalidRecord()
	}
	perBinding, err := checkInjectBindingEvidence(outcome, expected)
	if err != nil || !perBinding && message.Result == nil && len(message.Effects.References) == 0 {
		return invalidRecord()
	}
	return nil
}

func checkInjectBindingEvidence(outcome binding.InjectOccurrenceOutcomeV1, expected injectEvidenceReference) (bool, error) {
	bindings, _ := outcome.Bindings.Value()
	found := false
	for _, row := range bindings {
		effects, _ := row.Effects.Value()
		refs, _ := effects.EvidenceRefs.Value()
		for _, ref := range refs {
			contract, _ := ref.ContractId.Value()
			id, _ := ref.ArtifactId.Value()
			checksum, _ := ref.Digest.Value()
			if (injectEvidenceReference{contract, id, checksum}) != expected {
				return false, invalidRecord()
			}
			found = true
		}
		if readback, present := row.Readback.Value(); present && len(readback) != 0 && string(readback) != "null" {
			var ref injectEvidenceReference
			if json.Unmarshal(readback, &ref) != nil || ref != expected {
				return false, invalidRecord()
			}
			found = true
		}
	}
	return found, nil
}
