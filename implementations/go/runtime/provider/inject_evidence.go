package provider

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

var injectArtifactID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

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

func validateInjectEvidence(owner *admission.Validator, evidence RetainedInjectEvidence, response binding.BackendOperationResponseV1) error {
	body, err := json.Marshal(evidence.Manifest)
	if err != nil {
		return invalidRecord()
	}
	manifest, err := admission.LoadAssociatedManifest(owner, body, recordLimits())
	if err != nil {
		return invalidRecord()
	}
	actual, err := admission.AssociatedArtifactSetDigest(manifest)
	expected, _ := manifest.SetDigest.Value()
	if err != nil || actual != expected || !validArtifactContents(manifest, evidence.Contents) {
		return invalidRecord()
	}
	return validateInjectEvidenceReference(manifest, response)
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

func validateInjectEvidenceReference(manifest binding.AssociatedArtifactManifestV1, response binding.BackendOperationResponseV1) error {
	const contract = "associated-artifact-manifest-v1"
	raw, _ := response.Message.Value()
	var message struct {
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(raw, &message) != nil {
		return invalidRecord()
	}
	if len(message.Result) == 0 || string(message.Result) == "null" {
		return nil
	}
	var result struct {
		Contract string `json:"contract_id"`
		ID       string `json:"artifact_id"`
		Digest   string `json:"digest"`
	}
	if json.Unmarshal(message.Result, &result) != nil {
		return invalidRecord()
	}
	id, _ := manifest.ManifestId.Value()
	canonicalManifest, err := canonical(manifest)
	if err != nil || result.Contract != contract || result.ID != id || result.Digest != digest.SHA256(canonicalManifest) {
		return invalidRecord()
	}
	return nil
}
