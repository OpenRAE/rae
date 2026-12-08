package store

import (
	"bytes"
	"encoding/json"
	"maps"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func projectSnapshotCredentials(snapshot *binding.RuntimeSnapshotV1) (bool, error) {
	entries, _ := snapshot.Entries.Value()
	replacement := map[string]json.RawMessage(nil)
	for address, raw := range entries {
		projected, err := projectAccountEntry(raw)
		if err != nil {
			return false, err
		}
		if projected == nil {
			continue
		}
		if replacement == nil {
			replacement = maps.Clone(entries)
		}
		replacement[address] = projected
	}
	if replacement == nil {
		return false, nil
	}
	raw, err := json.Marshal(replacement)
	if err != nil || snapshot.Entries.UnmarshalJSON(raw) != nil {
		return false, errBadSnapshot
	}
	return true, nil
}

func projectAccountEntry(raw json.RawMessage) (json.RawMessage, error) {
	var header struct {
		ResourceType string `json:"resource_type"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, errBadSnapshot
	}
	if header.ResourceType != "account-placement" {
		return nil, nil
	}
	limits := ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}
	tree, err := ingress.Parse(raw, limits, ingress.Object)
	if err != nil {
		return nil, errBadSnapshot
	}
	entry, ok := tree.(map[string]any)
	if !ok {
		return nil, errBadSnapshot
	}
	payload, _ := entry["payload"].(map[string]any)
	spec, _ := payload["spec"].(map[string]any)
	if spec["credential_bindings"] == nil {
		return nil, nil
	}
	if _, ok := spec["credential_bindings"].([]any); !ok {
		return nil, errBadSnapshot
	}
	owner, err := snapshotValidator()
	if err != nil {
		return nil, errBadSnapshot
	}
	value, err := admission.AdmitFragment(owner, admission.RealizationValue, payload, limits)
	if err != nil {
		return nil, errBadSnapshot
	}
	projected, err := admission.ValueFreeAccountPlacement(value)
	if err != nil {
		return nil, errBadSnapshot
	}
	return replaceProtectedPayload(entry, payload, projected.Document())
}

func replaceProtectedPayload(entry map[string]any, old map[string]any, next any) (json.RawMessage, error) {
	original, err := json.Marshal(old)
	if err != nil {
		return nil, errBadSnapshot
	}
	replacement, err := json.Marshal(next)
	if err != nil {
		return nil, errBadSnapshot
	}
	if bytes.Equal(original, replacement) {
		return nil, nil
	}
	entry["payload"] = next
	data, err := json.Marshal(entry)
	if err != nil {
		return nil, errBadSnapshot
	}
	return data, nil
}
