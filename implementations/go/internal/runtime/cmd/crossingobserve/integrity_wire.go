package main

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

// Validate original snapshot bytes before generated transport decoding can
// discard an unknown member. Shape failures remain invalid evidence findings.
func crossingWireShape(raw []byte) (map[string]bool, error) {
	validator, err := admission.New()
	if err != nil {
		return nil, err
	}
	var input struct {
		Cases map[string]json.RawMessage `json:"cases"`
	}
	if err = observerStrictDecode(raw, &input); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for name, rawCase := range input.Cases {
		var observation struct {
			Before struct {
				Snapshot json.RawMessage `json:"Snapshot"`
			} `json:"Before"`
			After struct {
				Snapshot json.RawMessage `json:"Snapshot"`
			} `json:"After"`
			Commits []struct {
				Before struct {
					Snapshot json.RawMessage `json:"Snapshot"`
				} `json:"Before"`
				After struct {
					Snapshot json.RawMessage `json:"Snapshot"`
				} `json:"After"`
				ExpectedSnapshot json.RawMessage `json:"ExpectedSnapshot"`
			} `json:"Commits"`
		}
		if err = json.Unmarshal(rawCase, &observation); err != nil {
			return nil, err
		}
		snapshots := []json.RawMessage{observation.Before.Snapshot, observation.After.Snapshot}
		for _, commit := range observation.Commits {
			snapshots = append(snapshots, commit.Before.Snapshot, commit.After.Snapshot, commit.ExpectedSnapshot)
		}
		for _, snapshot := range snapshots {
			if validator.CheckPortable("runtime-snapshot-v1", snapshot, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}) != nil {
				out[name] = true
			}
		}
	}
	return out, nil
}
