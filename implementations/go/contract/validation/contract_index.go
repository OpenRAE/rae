package validation

import (
	"bytes"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

// HasContract reports membership in the compiled publication inventory.
// It grants no schema verdict or semantic admission.
func (v *Validator) HasContract(id string) bool { return v != nil && v.contracts[id].schema != nil }

// Schema returns a fresh JSON encoding of the published schema of a
// registered contract. Numbers keep their published form. An unknown
// contract is a NotFound fault.
func (v *Validator) Schema(id string) ([]byte, error) {
	if !v.HasContract(id) {
		return nil, failure(fault.NotFound, "contract-schema-unknown")
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v.contracts[id].raw); err != nil {
		return nil, failure(fault.Operational, codeContractCorpusInvalid)
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}
