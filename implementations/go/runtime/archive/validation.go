package archive

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const materializationArchiveContract = "materialization-archive-record-v1"

var liveSchemas = sync.OnceValues(func() (*validation.Validator, error) { return validation.New(nil) }) //nolint:gochecknoglobals // Immutable compiled data or a synchronized process-level cache.
var liveAdmission = sync.OnceValues(func() (*admission.Validator, error) {                              //nolint:gochecknoglobals // Immutable compiled data or a synchronized process-level cache.
	schemas, err := liveSchemas()
	if err != nil {
		return nil, err
	}
	return admission.NewWithSchemas(schemas)
})

func invalid() error                     { return fault.New(fault.InvalidInput, "runtime-archive-input-invalid", nil) }
func canceled(ctx context.Context) error { return ctx.Err() }
func admittedBytes(value any) ([]byte, error) {
	if err := admission.CheckTransportTree(value, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func document(input any) map[string]any {
	raw, err := admittedBytes(input)
	if err != nil {
		return nil
	}
	value, err := ingress.Parse(raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, ingress.Object)
	if err != nil {
		return nil
	}
	doc, _ := value.(map[string]any)
	return doc
}
func mapValue(m map[string]any, key string) map[string]any { v, _ := m[key].(map[string]any); return v }
func stringValue(m map[string]any, key string) string      { v, _ := m[key].(string); return v }
func stringNumber(v any) int64 {
	n, ok := v.(json.Number)
	if !ok {
		return 0
	}
	value, err := n.Int64()
	if err != nil {
		return 0
	}
	return value
}
func archiveNonce() string {
	raw := [16]byte{}
	_, _ = rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
}
