package value

import (
	"bytes"
	"encoding/json"
)

// exactNumbers decodes one JSON value and keeps each untyped number as text.
type exactNumbers struct{ target any }

// UnmarshalJSON decodes the one value that json.Unmarshal delimited.
func (e *exactNumbers) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(e.target)
}

// DecodeExact decodes data into target. It refuses text after the value. An
// untyped number becomes a json.Number, so its digits do not change.
func DecodeExact(data []byte, target any) error {
	return json.Unmarshal(data, &exactNumbers{target: target})
}
