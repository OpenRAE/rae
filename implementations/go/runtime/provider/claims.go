package provider

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const (
	stateAccepted           = "accepted"
	stateRunning            = "running"
	stateIndeterminate      = "indeterminate"
	stateSucceeded          = "succeeded"
	indeterminateResolution = "indeterminate-resolution"
	participantActionKind   = "participant-action"
)

var (
	// ErrConflict reports a changed authoritative predecessor.
	ErrConflict = fault.New(fault.Conflict, "runtime-store-conflict", nil)
	// ErrAdmissionStopped reports that the store cannot admit an effect.
	ErrAdmissionStopped = fault.New(fault.Conflict, "runtime-admission-stopped", nil)
	// ErrIdempotencyConflict reports different intent under a retained claim.
	ErrIdempotencyConflict = fault.New(fault.Conflict, "runtime-idempotency-conflict", nil)
	// ErrIndeterminateBlocked reports an unresolved competing effect.
	ErrIndeterminateBlocked = fault.New(fault.Conflict, "runtime-indeterminate-blocked", nil)
	// ErrStaleBaseSnapshot reports a mismatch with the authoritative snapshot.
	ErrStaleBaseSnapshot = fault.New(fault.Conflict, "runtime-stale-base-snapshot", nil)
)

func validText(text string, limit int) bool {
	return text != "" && len(text) <= limit*utf8.UTFMax && utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit
}

func validDigest(value string) bool {
	return strings.HasPrefix(value, digest.Prefix) && strings.ToLower(value) == value && digest.Valid(value)
}

func validScopes(scopes []string) bool {
	if len(scopes) == 0 || len(scopes) > 64 {
		return false
	}
	seen := make(map[string]bool, len(scopes))
	for _, scope := range scopes {
		if !validText(scope, 256) || seen[scope] {
			return false
		}
		seen[scope] = true
	}
	return true
}

func validOperationKind(kind string) bool {
	switch kind {
	case "provisioning", orchestrationDomain, "evaluation", workflowCancellationKind,
		"workflow-timeout-reconciliation", participantActionKind, participantControlKind,
		"participant-crossing", "composition-phase", indeterminateResolution:
		return true
	default:
		return false
	}
}

func validAdmission(c OperationAdmissionContext) bool {
	return validText(c.ActorID, 256) && validText(c.TargetScope, 256) && validText(c.RunScope, 256) &&
		validScopes(c.AuthorizationScope) && validOperationKind(c.OperationKind) && validDigest(c.RequestCommitment) &&
		(c.ParentOperationID == nil || validText(*c.ParentOperationID, 256))
}

func validIdempotencyKey(key string) bool {
	if len(key) > 256 {
		return false
	}
	for i := range len(key) {
		if key[i] < '!' || key[i] > '~' {
			return false
		}
	}
	return true
}

// IdempotencyClaimIdentity forms a key within one admitted target/run store.
func IdempotencyClaimIdentity(context OperationAdmissionContext, key string) (ClaimIdentity, error) {
	if !validAdmission(context) || !validIdempotencyKey(key) {
		return ClaimIdentity{}, fault.New(fault.InvalidInput, "runtime-claim-invalid", nil)
	}
	return ClaimIdentity{ActorID: context.ActorID, OperationKind: context.OperationKind, IdempotencyKey: key}, nil
}

func sameOptional(left, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func sameAuthority(left, right OperationAdmissionContext) bool {
	return left.ActorID == right.ActorID && left.TargetScope == right.TargetScope &&
		left.RunScope == right.RunScope && left.OperationKind == right.OperationKind &&
		slices.Equal(left.AuthorizationScope, right.AuthorizationScope) &&
		sameOptional(left.ParentOperationID, right.ParentOperationID)
}

// ValidateIdempotencyReplay admits a retained receipt only for the original intent.
func ValidateIdempotencyReplay(existing, candidate OperationRecord, legacyFingerprint string) error {
	if existing == nil || candidate == nil || candidate.ClaimIdentity().IdempotencyKey == "" || existing.ClaimIdentity() != candidate.ClaimIdentity() {
		return ErrIdempotencyConflict
	}
	original, current := existing.AdmissionContext(), candidate.AdmissionContext()
	fingerprintMatches := existing.RequestFingerprint() == candidate.RequestFingerprint() &&
		original.RequestCommitment == current.RequestCommitment
	if existing.LegacyRequestCommitment() && legacyFingerprint != "" {
		fingerprintMatches = existing.RequestFingerprint() == legacyFingerprint
	}
	heads := candidate.DecisionHistoryHeads()
	if !sameAuthority(original, current) || !fingerprintMatches ||
		!maps.EqualFunc(heads, existing.DecisionHistoryHeads(), sameOptional) && !maps.EqualFunc(heads, existing.ResultHistoryHeads(), sameOptional) {
		return ErrIdempotencyConflict
	}
	return nil
}

// ValidateNewClaim checks admission under the same transaction as claim lookup.
// A matching replay is resolved by the store before calling this function.
func ValidateNewClaim(candidate OperationRecord, state ClaimState, options ClaimOptions) error {
	if candidate == nil || state.Snapshot.Revision < 0 {
		return ErrConflict
	}
	status, _ := candidate.Status().State.Value()
	if status != stateAccepted && status != stateRunning {
		return ErrConflict
	}
	if err := claimBlockError(options.NewClaimBlocked); err != nil {
		return err
	}
	if candidate.AdmissionContext().OperationKind == indeterminateResolution {
		return nil
	}
	if state.EffectAdmissionStopped {
		return ErrAdmissionStopped
	}
	return validateRetainedClaims(candidate, state.Records, state.Snapshot.Revision)
}

func claimBlockError(block NewClaimBlock) error {
	switch block {
	case ClaimAllowed:
		return nil
	case BlockStaleBaseSnapshot:
		return ErrStaleBaseSnapshot
	case BlockIndeterminate:
		return ErrIndeterminateBlocked
	case BlockCurrentState:
		return ErrAdmissionStopped
	default:
		return ErrConflict
	}
}

func validateRetainedClaims(candidate OperationRecord, records []OperationRecord, revision int64) error {
	candidateID, _ := candidate.Receipt().OperationId.Value()
	scope := candidate.AdmissionContext()
	data := OperationData(candidate)
	cancellation := claimCancellationLink(scope, data)
	workflowCancellation := scope.OperationKind == workflowCancellationKind && data.Invocation == nil
	inject := data.Inject
	if inject != nil {
		retainedRevision, _ := inject.StoreRevision.Value()
		if retainedRevision != strconv.FormatInt(revision, 10) {
			return ErrStaleBaseSnapshot
		}
	}
	var occurrences [][]byte
	for _, existing := range records {
		if err := checkRetainedClaim(candidateID, scope, existing, records, cancellation, workflowCancellation); err != nil {
			return err
		}
		if inject != nil {
			var err error
			occurrences, err = appendRetainedInject(occurrences, existing)
			if err != nil {
				return err
			}
		}
	}
	if inject == nil {
		return nil
	}
	return validateInjectClaim(inject, occurrences)
}

func checkRetainedClaim(candidateID string, scope OperationAdmissionContext, existing OperationRecord, records []OperationRecord,
	cancellation *participantCancellationLink, workflowCancellation bool) error {
	if existing == nil {
		return ErrConflict
	}
	existingID, _ := existing.Receipt().OperationId.Value()
	if candidateID == existingID {
		return ErrConflict
	}
	status, _ := existing.Status().State.Value()
	if status == stateIndeterminate && !resolvedBy(existing, records) {
		return ErrIndeterminateBlocked
	}
	if status == stateAccepted || status == stateRunning {
		prior := OperationData(existing)
		if prior.Invocation != nil && prior.Invocation.Reserved &&
			!cancelsWorkflowStep(scope, existing, prior.Invocation, workflowCancellation) &&
			!cancelsUnconsumedInvocation(scope, existing, prior.Invocation, cancellation) {
			return ErrConflict
		}
		if activeWorkflowBlocksClaim(prior.Workflow, scope) {
			return ErrAdmissionStopped
		}
	}
	return nil
}

func activeWorkflowBlocksClaim(workflow *WorkflowState, scope OperationAdmissionContext) bool {
	return workflow != nil && workflow.Kind == "root" && scope.OperationKind != workflowCancellationKind &&
		(scope.ParentOperationID == nil || *scope.ParentOperationID != workflow.RootOperationID)
}

func cancelsWorkflowStep(scope OperationAdmissionContext, existing OperationRecord, invocation *InvocationState, workflowCancellation bool) bool {
	if !workflowCancellation || !invocation.Request.WorkflowStep.Present() {
		return false
	}
	parent := existing.AdmissionContext()
	return parent.ParentOperationID != nil && parent.RunScope == scope.RunScope && parent.TargetScope == scope.TargetScope
}

func claimCancellationLink(scope OperationAdmissionContext, data OperationRecordData) *participantCancellationLink {
	if scope.OperationKind != participantControlKind || data.ParticipantResult == nil || data.Invocation != nil || data.Workflow != nil {
		return nil
	}
	var projection struct {
		Contract string                      `json:"contract_id"`
		Payload  participantCancellationLink `json:"payload"`
	}
	if decodeDecisionFields(data.ParticipantResult, &projection) != nil || projection.Contract != participantCancellationContract ||
		!hasCancellationParticipant(scope, projection.Payload.Participant) {
		return nil
	}
	return &projection.Payload
}

func cancelsUnconsumedInvocation(scope OperationAdmissionContext, existing OperationRecord,
	invocation *InvocationState, link *participantCancellationLink) bool {
	if link == nil || invocation.Consumed {
		return false
	}
	parent := existing.AdmissionContext()
	id, _ := existing.Receipt().OperationId.Value()
	if link.TargetOperation == nil || *link.TargetOperation != id || link.BindingDigest == nil ||
		parent.OperationKind != participantActionKind || parent.RunScope != scope.RunScope || parent.TargetScope != scope.TargetScope ||
		!hasCancellationParticipant(parent, link.Participant) {
		return false
	}
	binding, _ := invocation.Request.Binding.Value()
	body, err := canonical(binding)
	return err == nil && digest.SHA256(body) == *link.BindingDigest
}

func hasCancellationParticipant(scope OperationAdmissionContext, participant string) bool {
	prefix := "participant-control:" + participant + ":"
	return slices.ContainsFunc(scope.AuthorizationScope, func(value string) bool {
		return strings.HasPrefix(value, prefix) && len(value) > len(prefix)
	})
}

func appendRetainedInject(occurrences [][]byte, existing OperationRecord) ([][]byte, error) {
	prior, ok := existing.(operationRecord)
	if !ok {
		return nil, ErrConflict
	}
	if prior.data.Inject == nil {
		return occurrences, nil
	}
	if len(occurrences) >= 1023 {
		return nil, ErrConflict
	}
	raw, err := json.Marshal(prior.data.Inject)
	if err != nil {
		return nil, ErrConflict
	}
	return append(occurrences, raw), nil
}

func validateInjectClaim(inject *binding.InjectOccurrenceV1, occurrences [][]byte) error {
	owner, err := recordValidator()
	raw, marshalErr := json.Marshal(inject)
	if err != nil || marshalErr != nil {
		return ErrConflict
	}
	claims := injectClaimSet(append(occurrences, raw))
	if _, validateErr := owner.Validate("inject-occurrence-v1", raw, recordLimits(), claims); validateErr != nil {
		return ErrConflict
	}
	return nil
}

type injectClaimSet [][]byte

func (set injectClaimSet) InjectClaims() [][]byte { return set }

func resolvedBy(parent OperationRecord, records []OperationRecord) bool {
	parentData := OperationData(parent)
	if parentData.Invocation != nil && parentData.Invocation.Reserved || hasMixedHistory(parentData.DecisionHistoryHeads) {
		return false
	}
	bound, err := canonical(map[string]any{
		"domain":  "raes.runtime.control-plane.indeterminate-resolution.request-commitment/v1",
		"request": map[string]any{"disposition": "accept-current-snapshot"}, "base_snapshot": nil,
	})
	if err != nil {
		return false
	}
	expected := digest.SHA256(bound)
	id, _ := parent.Receipt().OperationId.Value()
	scope := parent.AdmissionContext()
	for _, record := range records {
		if record == nil {
			continue
		}
		c := record.AdmissionContext()
		status, _ := record.Status().State.Value()
		key := record.ClaimIdentity().IdempotencyKey
		if c.OperationKind == indeterminateResolution && status == stateSucceeded && c.ParentOperationID != nil && *c.ParentOperationID == id &&
			c.TargetScope == scope.TargetScope && c.RunScope == scope.RunScope && key != "" && key != parent.ClaimIdentity().IdempotencyKey &&
			c.RequestCommitment == expected && slices.Contains(c.AuthorizationScope, "role:operator") {
			return true
		}
	}
	return false
}

func hasMixedHistory(heads map[string]*string) bool {
	for key := range heads {
		if strings.HasPrefix(key, "mixed_composition_history:") {
			return true
		}
	}
	return false
}
