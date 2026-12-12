package control

import (
	"encoding/json"
	"maps"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func (p *runtimeOwner) projectAccountResult(plan any, previous binding.RuntimeSnapshotV1, proposal *runtimecontract.ApplyResult) error {
	provisioning, ok := plan.(binding.ProvisioningPlanV1)
	if !ok {
		return nil
	}
	accounts, err := credentialAccountPayloads(provisioning)
	if err != nil || len(accounts) == 0 {
		return err
	}
	if len(proposal.Details) != 0 || admission.CheckPreparedSnapshot(proposal.Snapshot) != nil {
		return invalidCommand()
	}
	entries, _ := proposal.Snapshot.Entries.Value()
	before, _ := previous.Entries.Value()
	entries = maps.Clone(entries)
	changed := false
	for address, planned := range accounts {
		current := entries[address]
		if current == nil || sameWire(current, before[address]) {
			continue
		}
		projected, projectionErr := p.projectAccountEntry(current, planned)
		if projectionErr != nil {
			return projectionErr
		}
		entries[address] = projected
		changed = true
	}
	if !changed {
		return nil
	}
	return setField(&proposal.Snapshot.Entries, entries)
}

func (p *runtimeOwner) projectAccountEntry(raw json.RawMessage, planned map[string]any) (json.RawMessage, error) {
	entry, err := transportObject(raw)
	if err != nil {
		return nil, err
	}
	projected, err := p.valueFreeAccountPayload(planned)
	if err != nil || !sameWire(entry[keyPayload], planned) && !sameWire(entry[keyPayload], projected) {
		return nil, invalidCommand()
	}
	entry[keyPayload] = projected
	var safe json.RawMessage
	err = encodeTo(entry, &safe)
	return safe, err
}

func credentialAccountPayloads(plan binding.ProvisioningPlanV1) (map[string]map[string]any, error) {
	accounts := map[string]map[string]any{}
	operations, _ := plan.Operations.Value()
	for _, operation := range operations {
		kind, _ := operation.ResourceType.Value()
		if kind != "account-placement" {
			continue
		}
		value, _ := operation.Payload.Value()
		if len(value) == 0 {
			continue
		}
		payload, err := transportObject(value)
		if err != nil {
			return nil, err
		}
		spec, _ := payload["spec"].(map[string]any)
		if spec["credential_bindings"] != nil {
			address, _ := operation.Address.Value()
			accounts[address] = payload
		}
	}
	return accounts, nil
}

func (p *runtimeOwner) valueFreeAccountPayload(payload map[string]any) (any, error) {
	fragment, err := admission.AdmitFragment(p.validator, admission.RealizationValue, payload, snapshotLimits())
	if err != nil {
		return nil, err
	}
	projected, err := admission.ValueFreeAccountPlacement(fragment)
	if err != nil {
		return nil, err
	}
	return projected.Document(), nil
}

func (p *runtimeOwner) snapshotCredentialsProtected(snapshot binding.RuntimeSnapshotV1) bool {
	document, err := transportObject(snapshot)
	if err != nil {
		return false
	}
	changed, err := p.projectSafeRequest("", nil, document)
	return err == nil && !changed
}
