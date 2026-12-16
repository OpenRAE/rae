package admission

import (
	"encoding/json"
	"maps"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

// BackendPreparationCommitments binds a portable provisioning plan and its
// exact native predecessor. It reuses the existing model factories and JCS
// projections. These commitments grant no execution or delivery authority.
func BackendPreparationCommitments(v *Validator, plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (string, string, error) {
	if v == nil || CheckPreparationOperations(plan) != nil || CheckPreparedSnapshot(snapshot) != nil {
		return "", "", invalid()
	}
	proposed, err := portableInventoryTransport(v, termProvisioningPlanV1, plan)
	if err != nil {
		return "", "", err
	}
	previous, err := portableInventoryTransport(v, termRuntimeSnapshotV1, snapshot)
	if err != nil {
		return "", "", err
	}
	if err = augmentationSnapshotFactories(previous, snapshot); err != nil {
		return "", "", err
	}
	delete(previous, termSchemaVersion)
	for _, key := range []string{"time_model_state", "realization_envelope"} {
		if _, ok := previous[key]; !ok {
			previous[key] = nil
		}
	}
	projected, err := nativePlanCommitmentProjection(v, termProvisioningPlanV1, proposed)
	if err != nil {
		return "", "", err
	}
	request, err := jsonDigest(map[string]any{fieldDomain: termProvisioning, "plan": projected})
	if err != nil {
		return "", "", err
	}
	predecessor, err := jsonDigest(previous)
	return request, predecessor, err
}

// materializationPredecessorProjection completes native snapshot dataclass
// factories without dropping arbitrary payload nulls or supplied evidence.
func materializationPredecessorProjection(previous any) (map[string]any, error) {
	var native binding.RuntimeSnapshotV1
	if err := json.Unmarshal(augmentationJSON(previous), &native); err != nil {
		return nil, invalid()
	}
	projected := maps.Clone(object(previous))
	if err := augmentationSnapshotFactories(projected, native); err != nil {
		return nil, err
	}
	for _, key := range []string{"time_model_state", "realization_envelope"} {
		if _, present := projected[key]; !present {
			projected[key] = nil
		}
	}
	return projected, nil
}
