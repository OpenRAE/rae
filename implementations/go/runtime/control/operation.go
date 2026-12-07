package control

import (
	"crypto/rand"
	"encoding/json"
	"fmt"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type operationClaim struct {
	scope                    provider.OperationAdmissionContext
	domain, key, fingerprint string
}

type wireContext struct {
	ActorID            string   `json:"actor_id"`
	AuthorizationScope []string `json:"authorization_scope"`
	TargetScope        string   `json:"target_scope"`
	RunScope           string   `json:"run_scope"`
	Kind               string   `json:"operation_kind"`
	Commitment         string   `json:"request_commitment"`
	Parent             *string  `json:"parent_operation_id"`
}

func operationWireContext(scope provider.OperationAdmissionContext) wireContext {
	return wireContext{scope.ActorID, scope.AuthorizationScope, scope.TargetScope, scope.RunScope,
		scope.OperationKind, scope.RequestCommitment, scope.ParentOperationID}
}

type receiptWire struct {
	Version     string               `json:"schema_version"`
	ID          string               `json:"operation_id"`
	Domain      string               `json:"domain"`
	SubmittedAt string               `json:"submitted_at"`
	Accepted    bool                 `json:"accepted"`
	Context     wireContext          `json:"context"`
	Diagnostics []portableDiagnostic `json:"diagnostics"`
}

type statusWire struct {
	Version          string               `json:"schema_version"`
	ID               string               `json:"operation_id"`
	Domain           string               `json:"domain"`
	SubmittedAt      string               `json:"submitted_at"`
	UpdatedAt        string               `json:"updated_at"`
	State            string               `json:"state"`
	Context          wireContext          `json:"context"`
	Diagnostics      []portableDiagnostic `json:"diagnostics"`
	ChangedAddresses []string             `json:"changed_addresses"`
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func retainedOperationAt(records map[string]provider.OperationRecord, id string) provider.OperationRecord {
	record := records[id]
	if record == nil {
		return nil
	}
	actual, _ := record.Receipt().OperationId.Value()
	if actual != id {
		return nil
	}
	return record
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) newClaim(claim operationClaim, state string) (provider.OperationRecord, error) {
	return makeClaim(claim, operationID(), referenceTimestamp(clock.Read(p.clock)), state)
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func makeClaim(claim operationClaim, id, timestamp, state string) (provider.OperationRecord, error) {
	const version = "runtime-operation/v1"
	context := operationWireContext(claim.scope)
	receipt := receiptWire{version, id, claim.domain, timestamp, true, context, []portableDiagnostic{}}
	status := statusWire{version, id, claim.domain, timestamp, timestamp, state, context, []portableDiagnostic{}, []string{}}
	data := provider.OperationRecordData{IdempotencyKey: claim.key, RequestFingerprint: claim.fingerprint}
	if err := encodeTo(receipt, &data.Receipt); err != nil {
		return nil, err
	}
	if err := encodeTo(status, &data.Status); err != nil {
		return nil, err
	}
	return provider.NewOperationRecord(data)
}

func encodeTo(input, output any) error {
	raw, err := json.Marshal(input)
	if err != nil || json.Unmarshal(raw, output) != nil {
		return fault.New(fault.InvalidInput, "runtime-operation-carrier-invalid", nil)
	}
	return nil
}

func operationID() string {
	var id [16]byte
	_, _ = rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}
