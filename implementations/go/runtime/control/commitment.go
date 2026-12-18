package control

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// sameWire compares typed carriers without inspecting private binding fields.
func sameWire(left, right any) bool {
	if reflect.TypeOf(left) != reflect.TypeOf(right) {
		return false
	}
	a, leftErr := json.Marshal(left)
	b, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(a, b)
}

func commitmentOf(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", invalidCommand()
	}
	canonical, err := canonjson.JCS(raw)
	if err != nil {
		return "", invalidCommand()
	}
	return digest.SHA256(canonical), nil
}

func transportObject(input any) (map[string]any, error) {
	if admission.CheckTransportTree(input, snapshotLimits()) != nil {
		return nil, invalidCommand()
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, invalidCommand()
	}
	value, err := ingress.Parse(raw, snapshotLimits(), ingress.Object)
	if err != nil {
		return nil, invalidCommand()
	}
	document, ok := value.(map[string]any)
	if !ok {
		return nil, invalidCommand()
	}
	return document, nil
}

// closedRequestProjection gives the reference projection of a closed request
// model. The reference applies schema defaults and then excludes each null
// model field. The schema has no free-form members, so each null is a model field.
func closedRequestProjection(id string, request any) (map[string]any, error) {
	schemas, err := supervisionSchemas()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, invalidCommand()
	}
	defaulted, err := schemas.Defaulted(id, raw, snapshotLimits())
	if err != nil {
		return nil, invalidCommand()
	}
	document, ok := withoutNulls(defaulted).(map[string]any)
	if !ok {
		return nil, invalidCommand()
	}
	return document, nil
}

func withoutNulls(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			if item != nil {
				out[key] = withoutNulls(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = withoutNulls(item)
		}
		return out
	default:
		return value
	}
}

type requestCommitment struct {
	valueFree string
	exact     string
}

func (p *runtimeOwner) requestCommitment(kind string, request any, base *binding.RuntimeSnapshotV1) (requestCommitment, error) {
	source, err := transportObject(request)
	if err != nil {
		return requestCommitment{}, err
	}
	switch request.(type) {
	case binding.ProvisioningPlanV1, binding.OrchestrationPlanV1, binding.EvaluationPlanV1:
		if run, ok := source["run_id"].(string); ok && run != "" && "run:"+run != p.scope {
			return requestCommitment{}, provider.ErrConflict
		}
		// The reference plan projection excludes null model fields. Payload values remain exact.
		maps.DeleteFunc(source, func(_ string, value any) bool { return value == nil })
	case binding.InjectTriggerRequestV1:
		source, err = closedRequestProjection("inject-trigger-request-v1", request)
	case binding.ParticipantExecutionControlV1:
		source, err = closedRequestProjection("participant-execution-control-v1", request)
	}
	if err != nil {
		return requestCommitment{}, err
	}
	var baseline any
	if base != nil {
		baseline, err = transportObject(*base)
		if err != nil {
			return requestCommitment{}, err
		}
	}
	payload := map[string]any{keyDomain: "raes.runtime.control-plane." + kind + ".request-commitment/v1", keyRequest: source, keyBaseSnapshot: baseline}
	exact, err := commitmentOf(payload)
	if err != nil {
		return requestCommitment{}, err
	}
	changed, err := p.projectSafeRequest(kind, source, baseline)
	if err != nil {
		return requestCommitment{}, err
	}
	if !changed {
		return requestCommitment{valueFree: exact}, nil
	}
	safe, err := commitmentOf(payload)
	if err != nil {
		return requestCommitment{}, err
	}
	return requestCommitment{valueFree: safe, exact: exact}, nil
}

func (p *runtimeOwner) projectSafeRequest(kind string, request map[string]any, base any) (bool, error) {
	operations := []any{}
	if kind == provisioningDomain {
		operations, _ = request["operations"].([]any)
	}
	snapshot, _ := base.(map[string]any)
	entries, _ := snapshot["entries"].(map[string]any)
	for _, entry := range entries {
		operations = append(operations, entry)
	}
	changed := false
	for _, value := range operations {
		operation, _ := value.(map[string]any)
		payload, _ := operation[keyPayload].(map[string]any)
		spec, _ := payload["spec"].(map[string]any)
		if spec["credential_bindings"] == nil {
			continue
		}
		if _, ok := spec["credential_bindings"].([]any); !ok {
			return false, invalidCommand()
		}
		next, err := p.valueFreeAccountPayload(payload)
		if err != nil {
			return false, invalidCommand()
		}
		changed = changed || !sameWire(next, payload)
		operation[keyPayload] = next
	}
	return changed, nil
}

func (p *runtimeOwner) bindClaim(identity Identity, kind, key string, commitment requestCommitment) (operationClaim, error) {
	scope := provider.OperationAdmissionContext{
		ActorID: identity.ActorRef(), AuthorizationScope: identityScopes(identity),
		TargetScope: p.targetRef(), RunScope: p.scope, OperationKind: kind, RequestCommitment: commitment.valueFree,
	}
	if principal, ok := identity.(controlEffectIdentity); ok && principal.parent != "" {
		scope.ParentOperationID = new(principal.parent)
	}
	if _, err := provider.IdempotencyClaimIdentity(scope, key); err != nil {
		return operationClaim{}, err
	}
	return operationClaim{scope: scope, domain: kind, key: key, fingerprint: commitment.valueFree}, nil
}
