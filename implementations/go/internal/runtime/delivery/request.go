// Package delivery owns the private reference formats shared by the runtime and Temporal.
package delivery

import (
	"encoding/json"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const requestContract = "backend-operation-request-v1"

func operationLimits() ingress.Limits { return ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64} }

var requestSchemas = sync.OnceValues(func() (*validation.Validator, error) { return validation.New(nil) }) //nolint:gochecknoglobals // Compiled schemas are immutable.

// ValidOperationQueue checks the queue name stored in an operation delivery.
func ValidOperationQueue(queue string) bool {
	return queue != "" && len(queue) <= 128*utf8.UTFMax && utf8.ValidString(queue) &&
		utf8.RuneCountInString(queue) <= 128 && !strings.ContainsAny(queue, " \t\r\n")
}

// Projection supplies the defaulted binding and the commitment to the whole request.
type Projection struct {
	Binding map[string]any
	Digest  string
}

// ProjectRequest applies the backend request model's defaults before hashing the request.
func ProjectRequest(raw []byte) (Projection, error) {
	document, err := requestDocument(raw)
	if err != nil {
		return Projection{}, err
	}
	binding, _ := document["binding"].(map[string]any)
	commitment, err := CanonicalDigest(document)
	return Projection{Binding: binding, Digest: commitment}, err
}

// requestDocument gives the defaulted request. An absent workflow step has no field.
func requestDocument(raw []byte) (map[string]any, error) {
	document, err := defaultedDocument(requestContract, json.RawMessage(raw))
	if err != nil {
		return nil, err
	}
	if document["workflow_step"] == nil {
		delete(document, "workflow_step")
	}
	return document, nil
}

// BindingDigest treats omitted and explicit operation binding defaults alike.
func BindingDigest(binding any) (string, error) {
	schemas, err := requestSchemas()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(binding)
	if err != nil {
		return "", invalidReference()
	}
	normalized, err := schemas.DefaultedObjectFragment(requestContract, "#/$defs/BackendOperationBindingModel", raw, operationLimits())
	if err != nil {
		return "", err
	}
	applyBindingDefaults(normalized)
	return CanonicalDigest(normalized)
}

// ControlDigest returns the complete, defaulted control commitment.
func ControlDigest(control any) (string, error) {
	document, err := defaultedDocument("backend-operation-control-v1", control)
	if err != nil {
		return "", err
	}
	return CanonicalDigest(document)
}

// defaultedDocument applies the model defaults of one operation carrier and
// of its operation binding.
func defaultedDocument(contract string, carrier any) (map[string]any, error) {
	schemas, err := requestSchemas()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(carrier)
	if err != nil {
		return nil, invalidReference()
	}
	document, err := schemas.Defaulted(contract, raw, operationLimits())
	if err != nil {
		return nil, err
	}
	value, ok := document.(map[string]any)
	if !ok {
		return nil, invalidReference()
	}
	binding, ok := value["binding"].(map[string]any)
	if !ok {
		return nil, invalidReference()
	}
	applyBindingDefaults(binding)
	return value, nil
}

func applyBindingDefaults(binding map[string]any) {
	if binding["effect_scope"] == nil {
		binding["effect_scope"] = map[string]any{"kind": "target-run", "addresses": []any{}, "independence": nil}
	}
}

// CanonicalDigest hashes a JSON value using the runtime's JCS representation.
func CanonicalDigest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", invalidReference()
	}
	canonical, err := canonjson.JCS(raw)
	if err != nil {
		return "", invalidReference()
	}
	return digest.SHA256(canonical), nil
}

func invalidReference() error {
	return fault.New(fault.InvalidInput, "runtime-delivery-reference-invalid", nil)
}
