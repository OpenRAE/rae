package governance

import (
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

const artifactLockPath = "implementations/tooling/artifacts.lock.json"
const artifactProfilesPath = "implementations/tooling/profiles/development-profiles.json"
const artifactAdmissionPath = "implementations/tooling/admission-policy.json"
const toolingAuthorityLimit = 2 * 1024 * 1024

type artifactPolicyError string

func (e artifactPolicyError) Error() string          { return string(e) }
func (artifactPolicyError) Category() fault.Category { return fault.Operational }

const errArtifactSelection = artifactPolicyError("development artifact policy failed before acquisition: selection rejected")

func nonlocalToolingReference(value any) bool {
	pending := []any{value}
	for len(pending) > 0 {
		value := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		switch value := value.(type) {
		case *mapping:
			for _, key := range value.keys {
				child := value.get(key)
				if ref, text := child.(string); key == "$ref" && (!text || !strings.HasPrefix(ref, "#")) {
					return true
				}
				pending = append(pending, child)
			}
		case []any:
			pending = append(pending, value...)
		}
	}
	return false
}

func mappingCopy(value *mapping) *mapping {
	result := newMapping()
	for _, key := range value.keys {
		result.set(key, value.get(key))
	}
	return result
}
func stringSet(value any) []string {
	entries, _ := value.([]any)
	seen := map[string]bool{}
	result := []string{}
	for _, entry := range entries {
		if text, ok := entry.(string); ok && !seen[text] {
			seen[text] = true
			result = append(result, text)
		}
	}
	slices.Sort(result)
	return result
}

func stringsAsValues(values []string) []any {
	result := make([]any, len(values))
	for i, value := range values {
		result[i] = value
	}
	return result
}
func mappingItems(value any) []*mapping {
	entries, _ := value.([]any)
	result := []*mapping{}
	for _, entry := range entries {
		if item := object(entry); item != nil {
			result = append(result, item)
		}
	}
	return result
}
