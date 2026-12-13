package control

import (
	"bytes"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type controlProviderStateKey struct{ run, participant, episode, scope string }
type controlProviderChains map[controlProviderStateKey]map[string]string

func checkRetainedControlStates(snapshot binding.RuntimeSnapshotV1, request map[string]any) error {
	chains, err := retainedControlProviderChains(snapshot)
	if err != nil {
		return err
	}
	context := controlChild(request, keyContext)
	states := controlIndexedRows(context["provider_states"], keyInstanceID)
	for _, row := range controlList(controlChild(request, "selection")["bindings"]) {
		binding, _ := row.(map[string]any)
		state := states[controlText(binding, keyInstanceID)]
		if state == nil {
			continue
		}
		key, err := controlProviderScopeKey(context, controlChild(binding, "state_scope"))
		if err != nil {
			return err
		}
		chain := chains[key]
		if len(chain) == 0 {
			continue
		}
		observed, err := commitmentOf(state["state"])
		if err != nil || providerStateTip(chain) != observed {
			return provider.ErrConflict
		}
	}
	return nil
}

func checkControlStateExtension(snapshot binding.RuntimeSnapshotV1, request map[string]any, built controlV2Record) error {
	proposals := controlList(built.document["state_proposals"])
	if len(proposals) == 0 {
		return nil
	}
	chains, err := retainedControlProviderChains(snapshot)
	if err != nil {
		return err
	}
	if err := chains.add(controlChild(request, keyContext), proposals); err != nil {
		return err
	}
	return chains.check()
}

func retainedControlProviderChains(snapshot binding.RuntimeSnapshotV1) (controlProviderChains, error) {
	chains := controlProviderChains{}
	history, _ := snapshot.ParticipantControlEvaluationHistory.Value()
	for _, rows := range history {
		if err := chains.addHistory(rows); err != nil {
			return nil, err
		}
	}
	return chains, chains.check()
}

func (c controlProviderChains) addHistory(rows []map[string]json.RawMessage) error {
	for _, row := range rows {
		if string(row[keySchemaVersion]) != `"`+controlEvaluationV2Wire+`"` {
			continue
		}
		request, err := transportObject(row[keyRequest])
		if err != nil {
			return err
		}
		var proposals []any
		if err := decodeExactControlJSON(row["state_proposals"], &proposals); err != nil {
			return err
		}
		if err := c.add(controlChild(request, keyContext), proposals); err != nil {
			return err
		}
	}
	return nil
}

func (c controlProviderChains) add(context map[string]any, proposals []any) error {
	for _, value := range proposals {
		proposal, _ := value.(map[string]any)
		key, err := controlProviderScopeKey(context, controlChild(proposal, keyScope))
		if err != nil {
			return err
		}
		before, err := commitmentOf(proposal["before"])
		if err != nil {
			return err
		}
		after, err := commitmentOf(proposal["after"])
		if err != nil {
			return err
		}
		chain := c[key]
		if chain == nil {
			chain = map[string]string{}
			c[key] = chain
		}
		if old := chain[before]; old != "" && old != after {
			return provider.ErrConflict
		}
		chain[before] = after
	}
	return nil
}

func (c controlProviderChains) check() error {
	for _, chain := range c {
		if providerStateTip(chain) == "" {
			return provider.ErrConflict
		}
	}
	return nil
}

func providerStateTip(chain map[string]string) string {
	parents := make(map[string]bool, len(chain))
	for _, after := range chain {
		if parents[after] {
			return ""
		}
		parents[after] = true
	}
	root := ""
	for before := range chain {
		if parents[before] {
			continue
		}
		if root != "" {
			return ""
		}
		root = before
	}
	for range len(chain) {
		if root == "" {
			return ""
		}
		root = chain[root]
	}
	if chain[root] != "" {
		return ""
	}
	return root
}

func controlProviderScopeKey(context, scope map[string]any) (controlProviderStateKey, error) {
	digest, err := commitmentOf(scope)
	if err != nil {
		return controlProviderStateKey{}, err
	}
	key := controlProviderStateKey{run: controlText(controlChild(context, "run"), keyReference), scope: digest}
	switch scope["sharing"] {
	case "episode":
		key.episode = controlText(context, keyEpisodeID)
		fallthrough
	case participantDomain:
		key.participant = controlText(context, keyParticipantAddress)
	case "run":
	default:
		return controlProviderStateKey{}, invalidCommand()
	}
	return key, nil
}

func decodeExactControlJSON(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(target)
}
