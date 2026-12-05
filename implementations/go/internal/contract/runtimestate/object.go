package runtimestate

import (
	"bytes"
	"encoding/json"
	"errors"
)

// object is a JSON object that keeps the order of its members. Diagnostic
// order follows member order.
type object[T any] struct {
	keys   []string
	values map[string]T
}

var errNotObject = errors.New("runtimestate: not a JSON object")

func (o *object[T]) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') {
		return errNotObject
	}
	o.keys, o.values = nil, map[string]T{}
	for decoder.More() {
		token, err = decoder.Token()
		if err != nil {
			return err
		}
		key, _ := token.(string)
		var value T
		if err = decoder.Decode(&value); err != nil {
			return err
		}
		if _, present := o.values[key]; !present {
			o.keys = append(o.keys, key)
		}
		o.values[key] = value
	}
	_, err = decoder.Token()
	return err
}

// decode reads a JSON document with exact numbers.
func decode(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(target)
}
