package conformance

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

// jcsDigest returns the SHA-256 digest of the RFC 8785 form of a value.
func jcsDigest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	canonical, err := canonjson.JCS(raw)
	if err != nil {
		return "", err
	}
	return digest.SHA256(canonical), nil
}

// sortedDigest returns the SHA-256 digest of sorted compact UTF-8 JSON, the
// schema-publication encoding.
func sortedDigest(data []byte) (string, error) {
	canonical, err := canonjson.Sorted(data, false)
	if err != nil {
		return "", err
	}
	return digest.SHA256(canonical), nil
}

// defaultedDigest returns the JCS digest of a contract document with its
// published defaults. Use it only for a contract whose reference model
// omits no member when it serializes.
func (c *Checker) defaultedDigest(id string, data []byte) (string, error) {
	defaulted, err := c.schemas.Defaulted(id, data, payloadLimits())
	if err != nil {
		return "", err
	}
	return jcsDigest(defaulted)
}

// RunDigest returns the identity digest of an experiment run: the JCS digest
// of its model projection, which applies the model defaults and serializer
// omissions.
func (c *Checker) RunDigest(run validation.Value) (string, error) {
	projected, err := admission.ExperimentProjection(c.admission, run)
	if err != nil {
		return "", err
	}
	canonical, err := canonjson.JCS(projected)
	if err != nil {
		return "", err
	}
	return digest.SHA256(canonical), nil
}

// ValidateExperimentRun checks a run against its task protocol and the
// evidence inputs that the task requires.
func (c *Checker) ValidateExperimentRun(task, run validation.Value, inputs *admission.ExperimentEvidenceInputs) error {
	return admission.ValidateExperimentRun(c.admission, task, run, inputs)
}
