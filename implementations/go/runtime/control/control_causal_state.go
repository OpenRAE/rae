package control

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

type controlCausalKey struct{ rule, revision string }

type controlCausalFold struct {
	claims     map[string]map[string]any
	firings    map[controlCausalKey]map[string]bool
	admitted   map[string]bool
	watermarks []controlCausalWatermark
	attempt    int64
}

type controlCausalWatermark struct {
	included map[string]bool
	consumed int64
}

func liveControlAttemptAvailable(baseline binding.RuntimeSnapshotV1, participant string, current map[string]any, shared bool) bool {
	histories, _ := baseline.ParticipantControlEvaluationHistory.Value()
	if len(histories[participant]) >= 4096 || controlAttempt(current) <= 0 {
		return false
	}
	if !shared {
		shared = controlRootShared(histories, current)
	}
	fold := controlCausalFold{claims: map[string]map[string]any{}, firings: map[controlCausalKey]map[string]bool{}, admitted: map[string]bool{}}
	for address, history := range histories {
		if (shared || address == participant) && !fold.foldHistory(history, current) {
			return false
		}
	}
	return fold.declaredBy(current)
}

func controlRootShared(histories map[string][]map[string]json.RawMessage, current map[string]any) bool {
	for _, history := range histories {
		for _, row := range history {
			if string(row[keySchemaVersion]) != `"`+controlEvaluationV2Wire+`"` {
				continue
			}
			request, err := transportObject(row[keyRequest])
			if err != nil || sameControlRoot(controlChild(request, keyContext), current) {
				return true
			}
		}
	}
	return false
}

func (f *controlCausalFold) foldHistory(history []map[string]json.RawMessage, current map[string]any) bool {
	for _, row := range history {
		request, err := transportObject(row[keyRequest])
		if err != nil {
			return false
		}
		context := controlChild(request, keyContext)
		if sameControlRoot(context, current) && !f.foldEvaluation(row, context) {
			return false
		}
	}
	return true
}

func sameControlRoot(retained, current map[string]any) bool {
	return retained["trigger_root"] == current["trigger_root"] && controlChild(retained, "run")[keyReference] == controlChild(current, "run")[keyReference]
}

func (f *controlCausalFold) foldEvaluation(row map[string]json.RawMessage, context map[string]any) bool {
	declared := controlList(context["prior_effect_claims"])
	watermark := controlCausalWatermark{included: make(map[string]bool, len(declared)), consumed: controlInteger(context["effects_consumed"])}
	for _, entry := range declared {
		claim, _ := entry.(map[string]any)
		key, err := commitmentOf(claim["key"])
		if err != nil || !f.recordClaim(key, claim) {
			return false
		}
		watermark.included[key] = true
	}
	f.watermarks = append(f.watermarks, watermark)
	f.attempt = max(f.attempt, controlAttempt(context))
	mergeControlFirings(f.firings, context)
	encoded, err := json.Marshal(row)
	var evaluation controlEvaluation
	if err != nil || json.Unmarshal(encoded, &evaluation) != nil {
		return false
	}
	for _, raw := range controlEvaluationRequests(evaluation) {
		if !f.recordEffect(raw, watermark.included) {
			return false
		}
	}
	return true
}

func (f *controlCausalFold) recordEffect(raw json.RawMessage, known map[string]bool) bool {
	effect, err := transportObject(raw)
	if err != nil {
		return false
	}
	keyBody := controlChild(effect, "key")
	key, err := commitmentOf(keyBody)
	if err != nil {
		return false
	}
	fingerprint, err := controlEffectContentDigest(effect)
	if err != nil || !f.recordClaim(key, map[string]any{keyEffectID: effect[keyEffectID], "key": keyBody, "content_digest": fingerprint}) {
		return false
	}
	if !known[key] {
		f.admitted[key] = true
	}
	rule := controlCausalKey{controlText(keyBody, "rule_id"), controlText(keyBody, "rule_revision")}
	if f.firings[rule] == nil {
		f.firings[rule] = map[string]bool{}
	}
	f.firings[rule][controlText(keyBody, "firing_epoch")] = true
	return true
}

func controlEffectContentDigest(effect map[string]any) (string, error) {
	return commitmentOf(controlEffectSerialization(effect))
}

func controlEffectSerialization(effect map[string]any) map[string]any {
	target := controlChild(effect, "target")
	if target[keyKind] == string(InjectEffect) && target["world_request"] == nil {
		target = maps.Clone(target)
		delete(target, "world_request")
		effect = maps.Clone(effect)
		effect["target"] = target
	}
	return effect
}

func controlEffectPlanDigest(plan map[string]any, effects []map[string]any) (string, error) {
	canonical := make([]map[string]any, 0, len(effects))
	for _, effect := range effects {
		canonical = append(canonical, controlEffectSerialization(effect))
	}
	copyPlan := maps.Clone(plan)
	copyPlan[keyEffects] = canonical
	return commitmentOf(copyPlan)
}

func (f *controlCausalFold) recordClaim(key string, claim map[string]any) bool {
	if prior := f.claims[key]; prior != nil {
		return sameWire(prior, claim)
	}
	f.claims[key] = claim
	return true
}

func mergeControlFirings(output map[controlCausalKey]map[string]bool, context map[string]any) {
	for _, entry := range controlList(context["rule_firings"]) {
		row, _ := entry.(map[string]any)
		rule := controlCausalKey{controlText(row, "rule_id"), controlText(row, "rule_revision")}
		if output[rule] == nil {
			output[rule] = map[string]bool{}
		}
		for _, value := range controlList(row["firing_epochs"]) {
			if ref, ok := value.(string); ok {
				output[rule][ref] = true
			}
		}
	}
}

func (f *controlCausalFold) declaredBy(current map[string]any) bool {
	if controlAttempt(current) <= f.attempt || controlInteger(current["effects_consumed"]) < f.consumed() {
		return false
	}
	claims := map[string]map[string]any{}
	for _, row := range controlList(current["prior_effect_claims"]) {
		claim, _ := row.(map[string]any)
		key, err := commitmentOf(claim["key"])
		if err != nil {
			return false
		}
		claims[key] = claim
	}
	for key, old := range f.claims {
		if !sameWire(old, claims[key]) {
			return false
		}
	}
	return f.firingsDeclared(current)
}

func (f *controlCausalFold) consumed() int64 {
	result := int64(len(f.claims))
	for _, watermark := range f.watermarks {
		additional := len(f.admitted)
		for key := range watermark.included {
			if f.admitted[key] {
				additional--
			}
		}
		result = max(result, watermark.consumed+int64(additional))
	}
	return result
}

func (f *controlCausalFold) firingsDeclared(current map[string]any) bool {
	firings := map[controlCausalKey]map[string]bool{}
	mergeControlFirings(firings, current)
	for rule, previous := range f.firings {
		if slices.ContainsFunc(slices.Collect(maps.Keys(previous)), func(epoch string) bool { return !firings[rule][epoch] }) {
			return false
		}
	}
	return true
}

func controlChild(document map[string]any, field string) map[string]any {
	value, _ := document[field].(map[string]any)
	return value
}
func controlText(document map[string]any, field string) string {
	value, _ := document[field].(string)
	return value
}
func controlList(value any) []any    { list, _ := value.([]any); return list }
func controlInteger(value any) int64 { number, _ := value.(json.Number); return decisionNumber(number) }
