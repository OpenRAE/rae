package delivery

import "encoding/json"

const (
	reconciliationVersion = "raes-invocation-reconciliation/v1"
	resolutionDomain      = "raes.runtime.control-plane.indeterminate-resolution.request-commitment/v1"
)

// AbsenceResolutionCommitment returns the request commitment of an
// indeterminate resolution that cites one retained reconciliation. The
// response must answer the control. It must report scoped absence and
// established cessation. The commitment binds the control identity and the
// digest of the defaulted request, control and response.
func AbsenceResolutionCommitment(request, control, response any) (string, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return "", invalidReference()
	}
	requested, err := requestDocument(raw)
	if err != nil {
		return "", err
	}
	controlled, err := defaultedDocument("backend-operation-control-v1", control)
	if err != nil {
		return "", err
	}
	answered, err := defaultedDocument("backend-operation-response-v1", response)
	if err != nil {
		return "", err
	}
	id, _ := controlled["control_id"].(string)
	message, _ := answered["message"].(map[string]any)
	effects, _ := message["effects"].(map[string]any)
	if id == "" || message["kind"] != "reconciliation" || message["control_id"] != id ||
		effects["effect"] != "absent" || effects["cessation_established"] != true {
		return "", invalidReference()
	}
	evidence, err := CanonicalDigest(map[string]any{
		"schema_version": reconciliationVersion, "request": requested, "control": controlled, "response": answered,
	})
	if err != nil {
		return "", err
	}
	return CanonicalDigest(map[string]any{
		"domain": resolutionDomain, "request": map[string]any{"control_id": id, "evidence_digest": evidence}, "base_snapshot": nil,
	})
}
