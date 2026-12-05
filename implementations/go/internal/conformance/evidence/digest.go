package evidence

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

// sortedDigest returns the digest of sorted compact ASCII JSON.
func sortedDigest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	canonical, err := canonjson.Sorted(raw, true)
	if err != nil {
		return "", err
	}
	return digest.SHA256(canonical), nil
}

// jcsDigest returns the digest of the RFC 8785 form.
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
