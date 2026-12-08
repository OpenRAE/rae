package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

func (p *runtimeOwner) evaluateControlProvidersV1(ctx context.Context, installed ControlInstallation, request admission.Fragment,
	document map[string]any) ([]map[string]any, error) {
	selection, _ := document["selection"].(map[string]any)
	bindings, _ := selection["bindings"].([]any)
	slots, _ := selection["slots"].([]any)
	contextDigest, err := commitmentOf(document[keyContext])
	if err != nil {
		return nil, err
	}
	slotsByInstance := make(map[string][]string, len(bindings))
	for _, value := range slots {
		slot, _ := value.(map[string]any)
		instance, _ := slot[keyInstanceID].(string)
		id, _ := slot[keySlotID].(string)
		slotsByInstance[instance] = append(slotsByInstance[instance], id)
	}
	results := make([]map[string]any, 0, len(slots))
	for _, value := range bindings {
		binding, _ := value.(map[string]any)
		instance, _ := binding[keyInstanceID].(string)
		owned := slotsByInstance[instance]
		provider := installed.Providers[instance]
		rows, err := p.evaluateControlProviderV1(ctx, provider, request, controlProviderSlots{contextDigest, instance, owned, binding})
		if err != nil {
			return nil, err
		}
		results = append(results, rows...)
	}
	return results, nil
}

type controlProviderSlots struct {
	contextDigest, instance string
	ids                     []string
	binding                 map[string]any
}

func (p *runtimeOwner) evaluateControlProviderV1(ctx context.Context, provider backend.ParticipantControlProvider,
	request admission.Fragment, slots controlProviderSlots) ([]map[string]any, error) {
	returned, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) ([]admission.Fragment, error) {
		return provider.Resolve(ctx, request)
	})
	var resolved map[string]map[string]any
	if err == nil {
		resolved = controlProviderRows(slots.ids, returned)
	}
	missing := controlMissing
	if resolved == nil {
		missing = stateFailed
	}
	bindingDigest, err := commitmentOf(slots.binding)
	if err != nil {
		return nil, err
	}
	evidence, _ := slots.binding["evidence"].([]any)
	if len(evidence) == 0 {
		return nil, invalidCommand()
	}
	rows := make([]map[string]any, 0, len(slots.ids))
	for _, id := range slots.ids {
		row := resolved[id]
		if row == nil {
			row = map[string]any{keyResultID: "unresolved." + id, keySlotID: id, keyInstanceID: slots.instance,
				keyBindingDigest: bindingDigest, keyContextDigest: slots.contextDigest, keyStatus: missing, keyPayload: nil,
				"evidence": []any{evidence[0]}, "next_provider_state": nil}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func controlProviderRows(owned []string, returned []admission.Fragment) map[string]map[string]any {
	if len(returned) > len(owned) || admission.CheckFragmentBudget(returned, maxControlEvaluationBytes) != nil {
		return nil
	}
	remaining := make(map[string]bool, len(owned))
	for _, id := range owned {
		remaining[id] = true
	}
	rows := make(map[string]map[string]any, len(returned))
	for _, value := range returned {
		if admission.CheckFragment(value, admission.ParticipantControlResult) != nil {
			return nil
		}
		row, _ := value.Document().(map[string]any)
		id, _ := row[keySlotID].(string)
		if !remaining[id] || row["next_provider_state"] != nil {
			return nil
		}
		delete(remaining, id)
		rows[id] = row
	}
	return rows
}
