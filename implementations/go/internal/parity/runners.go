package parity

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"

	"math/big"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/internal/base/randstream"
)

// runners maps the key of each command that the Go implementation covers to
// its runner. Each Go port adds the commands that it implements.
func runners() map[string]Runner {
	registered := map[string]Runner{
		"cli-schema registry":                cliDescription,
		"mcp-schema registry":                mcpRegistry,
		"http-schema registry":               httpDescription,
		"http-trace participant episodes":    httpTrace,
		"http-trace operation provisioning":  httpTrace,
		"http-trace operation orchestration": httpTrace,
		"http-trace operation evaluation":    httpTrace,
		"cli runtime store backup":           storeRunner,
		"cli runtime store check":            storeRunner,
		"cli runtime store restore":          storeRunner,
		keySatisfiability:                    commandRunner(),
		"cli processor exploit-path":         commandRunner(),
		"cli processor manifest":             commandRunner(),
		"cli processor plan":                 commandRunner(),
		"cli processor reconcile":            commandRunner(),
		keyConformance:                       commandRunner(),
		"cli conformance backend":            commandRunner(),
		"cli sdl format":                     commandRunner(),
		keySDLResolve:                        commandRunner(),
		"cli sdl verify-imports":             commandRunner(),
		keySDLPublish:                        commandRunner(),
		"cli semantic parse":                 commandRunner(),
		"cli semantic validate":              commandRunner(),
		"cli semantic normalize":             commandRunner(),
		"cli semantic resolve":               commandRunner(),
		"cli semantic compile":               commandRunner(),
		"cli semantic transform":             commandRunner(),
		"cli semantic inspect":               commandRunner(),
		"cli semantic conformance":           commandRunner(),
		"schema validate":                    schemaRunner(),
		"shared timestamp":                   shared,
		"shared version":                     shared,
		"shared domain":                      shared,
		"shared graph":                       shared,
		"shared value":                       shared,
		"shared carrier":                     shared,
		"shared secret":                      shared,
		"shared digest":                      shared,
		"shared log":                         shared,
		"shared fault":                       shared,
		"shared clock":                       shared,
		"canonical encode":                   canonicalEncode,
		"randstream vector":                  randstreamVector,
		"primitive ingress":                  primitive,
		"primitive ingress-exception":        primitive,
		"primitive uri":                      primitive,
		"primitive pointer":                  primitive,
		"primitive tokens":                   primitive,
		"primitive address":                  primitive,
		"primitive render":                   primitive,
		"primitive plan-root":                primitive,
	}
	// A bare group, an unknown command and an unmatched route have no leaf key.
	for _, key := range commandGroupKeys {
		registered[key] = commandRunner()
	}
	for _, method := range []string{"GET", "HEAD", "POST"} {
		registered["http "+method+" unmatched"] = participantHTTPRunner(method)
	}
	for _, name := range mcpToolNames {
		registered["mcp "+name] = mcpRunner(name)
	}
	for _, pattern := range controlPlanePatterns {
		registered["http "+pattern] = participantHTTPRunner(pattern)
	}

	return registered
}

// canonicalEncode returns the digest of each canonical form of a JSON value,
// or null for a form that refuses the value (issue #1779).
func canonicalEncode(_ context.Context, c Case) (json.RawMessage, error) {
	value, ok := c.Files["value.json"]
	if !ok {
		return nil, errors.New("canonical encode: missing value.json")
	}
	forms := map[string]func([]byte) ([]byte, error){
		"jcs":            canonjson.JCS,
		"sorted_ascii":   func(data []byte) ([]byte, error) { return canonjson.Sorted(data, true) },
		"sorted_unicode": func(data []byte) ([]byte, error) { return canonjson.Sorted(data, false) },
	}
	result := make(map[string]*string, len(forms))
	for form, encode := range forms {
		result[form] = nil
		if encoded, err := encode(value); err == nil {
			rendered := digest.SHA256(encoded)
			result[form] = &rendered
		}
	}
	return json.Marshal(result)
}

// randstreamVector derives the stream key, the canonical address bytes, the
// raw block, and the bounded draw of a published random-stream vector
// (issue #1779).
func randstreamVector(_ context.Context, c Case) (json.RawMessage, error) {
	var vector struct {
		Profile string `json:"profile_id"`
		Seed    struct {
			Encoding string `json:"encoding"`
			Value    string `json:"value"`
		} `json:"root_entropy"`
		Address   json.RawMessage `json:"address"`
		Transform *struct {
			Minimum     *big.Int `json:"minimum"`
			Maximum     *big.Int `json:"maximum"`
			MaxAttempts int      `json:"max_rejection_attempts"`
		} `json:"transform"`
	}
	if err := json.Unmarshal(c.Files["vector.json"], &vector); err != nil {
		return nil, err
	}
	var position struct {
		Coordinate int64 `json:"local_coordinate"`
	}
	if err := json.Unmarshal(vector.Address, &position); err != nil {
		return nil, err
	}
	seed, err := randstream.PublicSeed(vector.Seed.Encoding, vector.Seed.Value)
	if err != nil {
		return nil, err
	}
	key, err := randstream.DeriveKey(vector.Profile, seed)
	if err != nil {
		return nil, err
	}
	address, err := canonicalStreamAddress(vector.Address)
	if err != nil {
		return nil, err
	}
	block, err := randstream.Block(key, address, position.Coordinate, 0, randstream.BlockBytes)
	if err != nil {
		return nil, err
	}
	result := map[string]any{
		"stream_key_hex":              hex.EncodeToString(key[:]),
		"address_canonical_bytes_hex": hex.EncodeToString(address),
		"raw_block_hex":               hex.EncodeToString(block),
	}
	if vector.Transform != nil {
		t := vector.Transform
		draw, err := randstream.BoundedInt(key, address, position.Coordinate, t.Minimum, t.Maximum, t.MaxAttempts)
		if err != nil {
			return nil, err
		}
		var value *string
		if !draw.Exhausted {
			text := draw.Value.String()
			value = &text
		}
		result["draw"] = map[string]any{valueField: value, "rejection_attempts": draw.Attempts, "rejection_exhausted": draw.Exhausted}
	}
	return json.Marshal(result)
}

// canonicalStreamAddress omits unset trial dimensions just as the Python
// address model does with exclude_none=True. Contract validation belongs to
// the contract layer; this runner consumes valid vector addresses.
func canonicalStreamAddress(address json.RawMessage) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(address, &fields); err != nil {
		return nil, err
	}
	if trial, ok := fields["trial_coordinate"]; ok {
		var dimensions map[string]json.RawMessage
		if err := json.Unmarshal(trial, &dimensions); err != nil {
			return nil, err
		}
		for name, value := range dimensions {
			if bytes.Equal(bytes.TrimSpace(value), []byte(termNull)) {
				delete(dimensions, name)
			}
		}
		encoded, err := json.Marshal(dimensions)
		if err != nil {
			return nil, err
		}
		fields["trial_coordinate"] = encoded
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return canonjson.JCS(encoded)
}
