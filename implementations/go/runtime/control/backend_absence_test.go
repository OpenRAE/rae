package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
)

// testdata/mixed-absence.json comes from the Python reference case
// test_mixed_absence_uses_the_original_installation_and_permits_a_new_handoff.
// The generator is gen/absence.py in the session scratchpad.
const mixedAbsenceFixture = "testdata/mixed-absence.json"

type mixedAbsenceReference struct {
	ActivationID string          `json:"activation_id"`
	OperationID  string          `json:"operation_id"`
	After        json.RawMessage `json:"after"`
	Parent       struct {
		State           string           `json:"state"`
		Reserved        bool             `json:"reserved"`
		Released        bool             `json:"released"`
		Messages        []map[string]any `json:"messages"`
		DiagnosticCodes []string         `json:"diagnostic_codes"`
	} `json:"parent"`
	Child struct {
		State                 string         `json:"state"`
		OperationKind         string         `json:"operation_kind"`
		AuthorizationScope    []string       `json:"authorization_scope"`
		RequestCommitment     string         `json:"request_commitment"`
		EvidenceDigest        string         `json:"evidence_digest"`
		ParentReserved        bool           `json:"parent_reserved"`
		ParentUnchanged       bool           `json:"parent_unchanged"`
		Valid                 bool           `json:"valid"`
		ReconciliationMessage map[string]any `json:"reconciliation_message"`
		Evidence              struct {
			Request  map[string]any `json:"request"`
			Control  map[string]any `json:"control"`
			Response map[string]any `json:"response"`
		} `json:"evidence"`
	} `json:"child"`
	Resumed struct {
		OperationID   string `json:"operation_id"`
		State         string `json:"state"`
		Starts        int    `json:"starts"`
		PhaseRevision int    `json:"phase_revision"`
	} `json:"resumed"`
}

// objectAt gives the object member of a JSON document.
func objectAt(t *testing.T, document map[string]any, key string) map[string]any {
	t.Helper()
	member, valid := document[key].(map[string]any)
	if !valid {
		t.Fatalf("member %s is not an object", key)
	}
	return member
}

func readMixedAbsence(t *testing.T) mixedAbsenceReference {
	t.Helper()
	raw, err := os.ReadFile(mixedAbsenceFixture)
	if err != nil {
		t.Fatal(err)
	}
	var reference mixedAbsenceReference
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	return reference
}

// TestBackendAbsenceCommitmentMatchesTheReference recomputes the request
// commitment of the Python absence child. The carriers omit their model
// defaults, which the commitment restores.
func TestBackendAbsenceCommitmentMatchesTheReference(t *testing.T) {
	reference := readMixedAbsence(t).Child
	evidence := reference.Evidence
	for _, carrier := range []map[string]any{evidence.Request, evidence.Control, evidence.Response} {
		delete(objectAt(t, carrier, "binding"), "effect_scope")
	}
	delete(evidence.Request, "requirement_refs")
	effects := objectAt(t, objectAt(t, evidence.Response, "message"), "effects")
	delete(effects, "external_fence")
	delete(effects, "residual_state")
	commitment, err := delivery.AbsenceResolutionCommitment(evidence.Request, evidence.Control, evidence.Response)
	if err != nil || commitment != reference.RequestCommitment {
		t.Fatalf("commitment = %s, %v, want %s", commitment, err, reference.RequestCommitment)
	}
	for name, edit := range map[string]func(map[string]any){
		"unknown effect":     func(effects map[string]any) { effects["effect"] = "unknown" },
		"cessation unproven": func(effects map[string]any) { effects["cessation_established"] = false },
	} {
		t.Run(name, func(t *testing.T) {
			response := cloneDocument(t, evidence.Response)
			edit(objectAt(t, objectAt(t, response, "message"), "effects"))
			if _, err := delivery.AbsenceResolutionCommitment(evidence.Request, evidence.Control, response); err == nil {
				t.Fatal("the commitment admitted a reconciliation without scoped absence")
			}
		})
	}
	t.Run("foreign control", func(t *testing.T) {
		control := cloneDocument(t, evidence.Control)
		control["control_id"] = "other"
		if _, err := delivery.AbsenceResolutionCommitment(evidence.Request, control, evidence.Response); err == nil {
			t.Fatal("the commitment admitted a response to another control")
		}
	})
}

func cloneDocument(t *testing.T, document map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err = json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// absenceBackend answers reconciliation with the configured effect report.
type absenceBackend struct {
	*providerExecutionTestBackend

	effect    string
	cessation bool
}

func (b *absenceBackend) ReconcileOperation(_ context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	bound, _ := control.Binding.Value()
	id, _ := bound.OperationId.Value()
	current := provider.OperationData(b.record(id)).Invocation
	controlDigest, err := commitmentOf(control)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	controlID, _ := control.ControlId.Value()
	return makeProviderResponse(current.Request, len(current.Responses)+1, map[string]any{
		"kind": "reconciliation", "control_id": controlID, "control_digest": controlDigest,
		"effects": map[string]any{"effect": b.effect, "cessation_established": b.cessation, "residual_scope": []string{},
			"evidence_refs": []map[string]string{{"contract_id": "runtime-snapshot-v1",
				"artifact_id": "scoped-witness", "digest": digest.SHA256([]byte("scoped witness"))}}},
	})
}

// absenceEvidenceOwner records each verification and returns the configured verdict.
type absenceEvidenceOwner struct {
	providerExecutionEvidence

	verdict func(binding.BackendOperationRequestV1, binding.BackendOperationResponseV1) (bool, error)
}

func (e absenceEvidenceOwner) ValidateEffects(_ context.Context, request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1) (bool, error) {
	return e.verdict(request, response)
}

type absenceCase struct {
	owner   *runtimeOwner
	store   *startupStore
	backend *absenceBackend
	parent  string
	actor   Identity
	effect  effectRequest
}

// newAbsenceCase leaves one provider effect indeterminate and reserved. The
// provider reports a result that the committed snapshot does not hold.
func newAbsenceCase(t *testing.T) absenceCase {
	t.Helper()
	owner, store := emptyOwner(t)
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	native := installProviderResultBackend(t, owner, store, false)
	component := &absenceBackend{providerExecutionTestBackend: native, effect: "absent", cessation: true}
	owner.target.components.Operations = component
	effect := effectRequest{
		kind: provisioningDomain, key: "parent",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("absence parent"))},
		plan:       map[string]any{"purpose": "execution", "operations": []any{}},
	}
	actor := startupIdentity("operator")
	receipt, err := owner.submitProviderEffect(t.Context(), actor, effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	data := provider.OperationData(store.records[id])
	if state, _ := data.Status.State.Value(); state != stateIndeterminate || !data.Invocation.Reserved {
		t.Fatalf("parent state = %s, reserved %v", state, data.Invocation.Reserved)
	}
	return absenceCase{owner: owner, store: store, backend: component, parent: id, actor: actor, effect: effect}
}

func (c absenceCase) reconcile(t *testing.T, controlID string) {
	t.Helper()
	request := SupervisionRequest{OperationID: c.parent, ControlID: controlID, Action: Reconcile}
	if _, err := c.owner.SuperviseOperation(t.Context(), c.actor, request); err != nil {
		t.Fatal(err)
	}
}

// admits submits another provider effect and reports whether the store admitted it.
func (c absenceCase) admits(t *testing.T, key string) bool {
	t.Helper()
	effect := c.effect
	effect.key = key
	c.backend.resultDigest, _ = commitmentOf(c.store.snapshot.Snapshot)
	receipt, err := c.owner.submitProviderEffect(t.Context(), c.actor, effect)
	if errors.Is(err, provider.ErrIndeterminateBlocked) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	accepted, _ := receipt.Accepted.Value()
	return accepted
}

func requireFault(t *testing.T, err error, want fault.Category) {
	t.Helper()
	if category, _ := fault.CategoryOf(err); err == nil || category != want {
		t.Fatalf("error = %v, want %s", err, want)
	}
}

// TestOnlyVerifiedLinkedAbsenceReleasesExclusionWithoutRewritingParent ports the reference test
// test_only_verified_linked_absence_releases_exclusion_without_rewriting_parent (memory store).
func TestOnlyVerifiedLinkedAbsenceReleasesExclusionWithoutRewritingParent(t *testing.T) {
	c := newAbsenceCase(t)
	// The Go runtime refuses an administrative snapshot choice for a reserved
	// invocation. The reference retains the choice but it releases nothing.
	_, err := c.owner.ResolveIndeterminateOperation(t.Context(), c.actor, ResolutionRequest{
		OperationID: c.parent, Disposition: AcceptCurrentSnapshot, IdempotencyKey: "snapshot-choice"})
	if !errors.Is(err, provider.ErrConflict) || c.admits(t, "blocked-after-choice") {
		t.Fatalf("snapshot choice = %v, or it released the reservation", err)
	}
	// Unknown effect reports remain insufficient even with operator intent.
	c.backend.effect = "unknown"
	c.reconcile(t, "unknown")
	_, err = c.owner.ResolveBackendAbsence(t.Context(), c.actor, c.parent, "unknown", "unknown-proof")
	requireFault(t, err, fault.EvidenceIntegrity)
	c.backend.effect = "absent"
	c.reconcile(t, "absent")
	before := c.store.records[c.parent]
	child, err := c.owner.ResolveBackendAbsence(t.Context(), c.actor, c.parent, "absent", "verified-proof")
	if err != nil {
		t.Fatal(err)
	}
	childID, _ := child.OperationId.Value()
	status, err := c.owner.Operation(t.Context(), c.actor, childID)
	if state, _ := status.State.Value(); err != nil || state != stateSucceeded {
		t.Fatalf("child state = %s, %v", state, err)
	}
	if !provider.RecordsEqual(before, c.store.records[c.parent]) || !absenceResolved(before, c.store.records) {
		t.Fatal("the resolution rewrote its parent or did not link to it")
	}
	if !c.admits(t, "after-absence") {
		t.Fatal("verified absence did not release the reservation")
	}
}

// TestVerifiedAbsenceSurvivesSQLiteReopen ports the reference test
// test_only_verified_linked_absence_releases_exclusion_without_rewriting_parent (durable store).
func TestVerifiedAbsenceSurvivesSQLiteReopen(t *testing.T) {
	directory := t.TempDir()
	owner := openAbsenceLedger(t, directory)
	durableAbsenceBackend(t, owner)
	actor := startupIdentity("operator")
	effect := effectRequest{
		kind: provisioningDomain, key: "parent",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("absence parent"))},
		plan:       map[string]any{"purpose": "execution", "operations": []any{}},
	}
	receipt, err := owner.submitProviderEffect(t.Context(), actor, effect)
	if err != nil {
		t.Fatal(err)
	}
	parent, _ := receipt.OperationId.Value()
	request := SupervisionRequest{OperationID: parent, ControlID: "absent", Action: Reconcile}
	if _, err = owner.SuperviseOperation(t.Context(), actor, request); err != nil {
		t.Fatal(err)
	}
	child, err := owner.ResolveBackendAbsence(t.Context(), actor, parent, "absent", "verified-proof")
	if err != nil {
		t.Fatal(err)
	}
	childID, _ := child.OperationId.Value()
	before, err := owner.store.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = owner.Close(); err != nil {
		t.Fatal(err)
	}
	owner = openAbsenceLedger(t, directory)
	component := durableAbsenceBackend(t, owner)
	after, err := owner.store.LoadRecords(t.Context())
	if err != nil || !provider.RecordsEqual(before[parent], after[parent]) || !provider.RecordsEqual(before[childID], after[childID]) ||
		!absenceResolved(after[parent], after) {
		t.Fatalf("reopen lost the parent or its absence child: %v", err)
	}
	snapshot, err := owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	component.resultDigest, _ = commitmentOf(snapshot.Snapshot)
	effect.key = "after-reopen"
	next, err := owner.submitProviderEffect(t.Context(), actor, effect)
	if accepted, _ := next.Accepted.Value(); err != nil || !accepted {
		t.Fatalf("admission after reopen = %v, %v", accepted, err)
	}
}

func openAbsenceLedger(t *testing.T, directory string) *runtimeOwner {
	t.Helper()
	ledger, err := runtimestore.NewSQLite(directory)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := ledger.Acquire(t.Context(), "target:stub")
	if err != nil {
		t.Fatal(errors.Join(err, ledger.Close()))
	}
	owner := openProductionControl(t, ledger, lease)
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	return owner
}

// durableAbsenceBackend installs the absence provider over the owner's ledger.
func durableAbsenceBackend(t *testing.T, owner *runtimeOwner) *absenceBackend {
	t.Helper()
	native := installProviderResultBackend(t, owner, pendingStore(t, stateRunning), false)
	native.store, native.records = nil, func(id string) provider.OperationRecord {
		records, err := owner.store.LoadRecords(context.Background())
		if err != nil {
			return nil
		}
		return records[id]
	}
	component := &absenceBackend{providerExecutionTestBackend: native, effect: "absent", cessation: true}
	owner.target.components.Operations = component
	return component
}

// TestBackendAbsenceRefusals covers each input, authority, evidence and cut
// rule of ResolveBackendAbsence.
func TestBackendAbsenceRefusals(t *testing.T) {
	long := strings.Repeat("x", 257)
	for _, row := range []struct {
		name  string
		setup func(*testing.T, *absenceCase) (Identity, string, string, string)
		want  fault.Category
	}{
		{"empty operation", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			return c.actor, "", "absent", "key"
		}, fault.InvalidInput},
		{"oversized control", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			return c.actor, c.parent, long, "key"
		}, fault.InvalidInput},
		{"oversized key", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			return c.actor, c.parent, "absent", long
		}, fault.InvalidInput},
		{"not an operator", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			return admissionBoundaryIdentity{startupIdentity: "operator", scopes: []string{auditorScope}}, c.parent, "absent", "key"
		}, fault.Authorization},
		{"no fresh identity", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			return c.actor, c.parent, "absent", ""
		}, fault.Authorization},
		{"unknown parent", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			return c.actor, "missing", "absent", "key"
		}, fault.NotFound},
		{"parent without invocation", func(t *testing.T, c *absenceCase) (Identity, string, string, string) {
			t.Helper()
			plain := pendingStore(t, stateRunning).records[interruptedID]
			c.store.records[interruptedID] = plain
			return c.actor, interruptedID, "absent", "key"
		}, fault.NotFound},
		{"participant scope not held", func(t *testing.T, c *absenceCase) (Identity, string, string, string) {
			t.Helper()
			scoped := admissionBoundaryIdentity{startupIdentity: "operator", scopes: []string{operatorScope, "participant-control:participants.red:teacher"}}
			c.parent = scopedAbsenceParent(t, c, scoped)
			return c.actor, c.parent, "absent", "key"
		}, fault.Authorization},
		{"unknown control", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			return c.actor, c.parent, "never-issued", "key"
		}, fault.Authorization},
		{"control of another operator", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			return startupIdentity("other-operator"), c.parent, "absent", "key"
		}, fault.Authorization},
		{"reconciliation not yet answered", func(t *testing.T, c *absenceCase) (Identity, string, string, string) {
			t.Helper()
			c.backend.effect = "pending"
			c.owner.target.components.Operations = silentReconciler{c.backend}
			c.reconcile(t, "silent")
			return c.actor, c.parent, "silent", "key"
		}, fault.Authorization},
		{"cessation not established", func(t *testing.T, c *absenceCase) (Identity, string, string, string) {
			t.Helper()
			c.backend.cessation = false
			c.reconcile(t, "uncertain")
			return c.actor, c.parent, "uncertain", "key"
		}, fault.EvidenceIntegrity},
		{"no evidence owner", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			c.owner.evidence = nil
			return c.actor, c.parent, "absent", "key"
		}, fault.Conflict},
		{"evidence refused", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			c.owner.evidence = absenceEvidenceOwner{verdict: func(binding.BackendOperationRequestV1, binding.BackendOperationResponseV1) (bool, error) {
				return false, nil
			}}
			return c.actor, c.parent, "absent", "key"
		}, fault.EvidenceIntegrity},
		{"evidence owner failed", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			c.owner.evidence = absenceEvidenceOwner{verdict: func(binding.BackendOperationRequestV1, binding.BackendOperationResponseV1) (bool, error) {
				return false, errors.New("private evidence detail")
			}}
			return c.actor, c.parent, "absent", "key"
		}, fault.Operational},
		{"parent key reused", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			return c.actor, c.parent, "absent", "parent"
		}, fault.Conflict},
		{"cut changed during verification", func(t *testing.T, c *absenceCase) (Identity, string, string, string) {
			t.Helper()
			original := c.store.records[c.parent]
			c.owner.evidence = absenceEvidenceOwner{verdict: func(binding.BackendOperationRequestV1, binding.BackendOperationResponseV1) (bool, error) {
				data := provider.OperationData(original)
				data.Invocation.Responses = data.Invocation.Responses[:len(data.Invocation.Responses)-1]
				changed, err := provider.NewOperationRecord(data)
				if err != nil {
					return false, err
				}
				c.store.records[c.parent] = changed
				return true, nil
			}}
			return c.actor, c.parent, "absent", "key"
		}, fault.Conflict},
		{"effect in flight", func(_ *testing.T, c *absenceCase) (Identity, string, string, string) {
			c.owner.inFlight = true
			return c.actor, c.parent, "absent", "key"
		}, fault.Conflict},
	} {
		t.Run(row.name, func(t *testing.T) {
			c := newAbsenceCase(t)
			c.reconcile(t, "absent")
			actor, operation, control, key := row.setup(t, &c)
			before := len(c.store.records)
			_, err := c.owner.ResolveBackendAbsence(t.Context(), actor, operation, control, key)
			c.owner.inFlight, c.owner.evidence = false, providerExecutionEvidence{}
			requireFault(t, err, row.want)
			if row.name != "parent without invocation" && len(c.store.records) != before {
				t.Fatal("a refused resolution retained a child")
			}
			if c.admits(t, "still-blocked") {
				t.Fatal("a refused resolution released the reservation")
			}
		})
	}
}

// silentReconciler admits a reconciliation control without an answer.
type silentReconciler struct{ *absenceBackend }

func (silentReconciler) ReconcileOperation(context.Context, binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	return binding.BackendOperationResponseV1{}, errors.New("no reconciliation answer")
}

// scopedAbsenceParent leaves a participant-scoped provider effect
// indeterminate with an answered reconciliation.
func scopedAbsenceParent(t *testing.T, c *absenceCase, scoped Identity) string {
	t.Helper()
	effect := c.effect
	effect.key = "scoped-parent"
	c.store.records = map[string]provider.OperationRecord{}
	receipt, err := c.owner.submitProviderEffect(t.Context(), scoped, effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	request := SupervisionRequest{OperationID: id, ControlID: "absent", Action: Reconcile}
	if _, err = c.owner.SuperviseOperation(t.Context(), scoped, request); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestBackendAbsenceReplaysOneChild covers the idempotent retry and the
// conflicting reuse of a resolution key.
func TestBackendAbsenceReplaysOneChild(t *testing.T) {
	c := newAbsenceCase(t)
	c.reconcile(t, "absent")
	c.reconcile(t, "second")
	first, err := c.owner.ResolveBackendAbsence(t.Context(), c.actor, c.parent, "absent", "verified-proof")
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := c.owner.ResolveBackendAbsence(t.Context(), c.actor, c.parent, "absent", "verified-proof")
	if err != nil || !sameWire(first, replayed) {
		t.Fatalf("replay = %v, want the retained receipt", err)
	}
	if _, err = c.owner.ResolveBackendAbsence(t.Context(), c.actor, c.parent, "second", "verified-proof"); !errors.Is(err, provider.ErrIdempotencyConflict) {
		t.Fatalf("changed evidence under one key = %v", err)
	}
	if _, err = c.owner.ResolveBackendAbsence(t.Context(), c.actor, c.parent, "second", "second-proof"); err != nil {
		t.Fatalf("a second verified absence = %v", err)
	}
}

// TestForgedAbsenceChildrenDoNotReleaseTheParent changes one field of a
// valid child at a time. The store and the run directory must keep the
// reservation.
func TestForgedAbsenceChildrenDoNotReleaseTheParent(t *testing.T) {
	for _, row := range []struct {
		name string
		edit func(*operationClaim, *string)
	}{
		{"commitment", func(claim *operationClaim, _ *string) {
			claim.scope.RequestCommitment = digest.SHA256([]byte("forged"))
			claim.fingerprint = claim.scope.RequestCommitment
		}},
		{"actor", func(claim *operationClaim, _ *string) { claim.scope.ActorID = "other-operator" }},
		{"scope", func(claim *operationClaim, _ *string) {
			claim.scope.AuthorizationScope = []string{operatorScope, "role:extra"}
		}},
		{"operator role", func(claim *operationClaim, _ *string) { claim.scope.AuthorizationScope = []string{auditorScope} }},
		{"parent", func(claim *operationClaim, _ *string) { claim.scope.ParentOperationID = new(interruptedID) }},
		{"run", func(claim *operationClaim, _ *string) { claim.scope.RunScope = "run:other" }},
		{"parent key", func(claim *operationClaim, _ *string) { claim.key = "parent" }},
		{"state", func(_ *operationClaim, state *string) { *state = stateRunning }},
	} {
		t.Run(row.name, func(t *testing.T) {
			c := newAbsenceCase(t)
			c.reconcile(t, "absent")
			child, err := c.owner.ResolveBackendAbsence(t.Context(), c.actor, c.parent, "absent", "verified-proof")
			if err != nil {
				t.Fatal(err)
			}
			id, _ := child.OperationId.Value()
			valid := c.store.records[id]
			delete(c.store.records, id)
			claim := operationClaim{scope: valid.AdmissionContext(), domain: provisioningDomain, key: "verified-proof",
				fingerprint: valid.AdmissionContext().RequestCommitment}
			state := stateSucceeded
			row.edit(&claim, &state)
			forged, err := makeClaim(claim, id, "2026-01-02T00:00:00Z", state)
			if err != nil {
				t.Fatal(err)
			}
			c.store.records[id] = forged
			if absenceResolved(c.store.records[c.parent], c.store.records) || c.admits(t, "forged") {
				t.Fatal("a forged absence child released the reservation")
			}
		})
	}
}

// TestAutomaticPollLimitPreservesOperatorAbsenceRecovery ports the reference test
// test_local_automatic_poll_limit_preserves_cancel_reconciliation_and_later_admission.
func TestAutomaticPollLimitPreservesOperatorAbsenceRecovery(t *testing.T) {
	c := newAbsenceCase(t)
	data := provider.OperationData(c.store.records[c.parent])
	for index := len(data.Invocation.Automatic); index < 128; index++ {
		id := fmt.Sprintf("poll-%03d", index)
		control, err := c.owner.newSupervisionControl(c.actor, supervisionProposal{id: id, action: Observe, automatic: true}, data.Invocation.Request)
		if err != nil {
			t.Fatal(err)
		}
		data.Invocation.Controls = append(data.Invocation.Controls, control)
		data.Invocation.Automatic = append(data.Invocation.Automatic, id)
		data.Invocation.Delivered = append(data.Invocation.Delivered, id)
	}
	full, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	c.store.records[c.parent] = full
	c.reconcile(t, "recover-after-polls")
	child, err := c.owner.ResolveBackendAbsence(t.Context(), c.actor, c.parent, "recover-after-polls", "verified-after-polls")
	if err != nil {
		t.Fatal(err)
	}
	childID, _ := child.OperationId.Value()
	status, err := c.owner.Operation(t.Context(), c.actor, childID)
	parent := provider.OperationData(c.store.records[c.parent])
	if state, _ := status.State.Value(); err != nil || state != stateSucceeded || len(parent.Invocation.Automatic) != 128 {
		t.Fatalf("child state = %s, %v", state, err)
	}
	if state, _ := parent.Status.State.Value(); state != stateIndeterminate || !c.admits(t, "after-polls") {
		t.Fatal("the full automatic history blocked operator recovery")
	}
}

// mixedAbsenceBridge refuses the first transfer after the time grant and
// reports scoped absence on reconciliation.
type mixedAbsenceBridge struct {
	*mixedPortableServices

	refuse bool
}

func (b *mixedAbsenceBridge) StartOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	if !b.refuse {
		return b.mixedPortableServices.StartOperation(ctx, request)
	}
	b.request = request
	b.starts++
	b.calls = append(b.calls, "bridge")
	return b.respond(request, map[string]any{"kind": "acknowledgement", "disposition": "refused", "reason": "unavailable"})
}

func (b *mixedAbsenceBridge) ReconcileOperation(ctx context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	snapshot, err := b.owner.loadSnapshot(ctx)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	witness, err := commitmentOf(snapshot.Snapshot)
	controlDigest, controlErr := commitmentOf(control)
	if err = errors.Join(err, controlErr); err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	id, _ := control.ControlId.Value()
	return b.respond(b.request, map[string]any{
		"kind": "reconciliation", "control_id": id, "control_digest": controlDigest,
		"effects": map[string]any{"effect": "absent", "cessation_established": true,
			"evidence_refs": []map[string]string{{"contract_id": "runtime-snapshot-v1", "artifact_id": "scoped-absence", "digest": witness}}},
	})
}

// mixedAbsenceEvidence verifies only effects of the exact retained request.
type mixedAbsenceEvidence struct{ services *mixedPortableServices }

func (e mixedAbsenceEvidence) ValidateEffects(_ context.Context, request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1) (bool, error) {
	requestBinding, _ := request.Binding.Value()
	responseBinding, _ := response.Binding.Value()
	left, leftErr := transportObject(requestBinding)
	right, rightErr := transportObject(responseBinding)
	retained, retainedErr := transportObject(e.services.request)
	current, currentErr := transportObject(request)
	if err := errors.Join(leftErr, rightErr, retainedErr, currentErr); err != nil {
		return false, err
	}
	return sameWire(left, right) && sameWire(retained, current), nil
}

func (mixedAbsenceEvidence) ResolveResult(context.Context, binding.BackendOperationRequestV1, binding.BackendOperationResponseV1, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, errors.New("a handoff has no native participant result")
}

// newMixedAbsenceCase installs the portable handoff with a bridge that
// refuses the first transfer, and activates the initial phase.
func newMixedAbsenceCase(t *testing.T) (*runtimeOwner, *startupStore, *mixedAbsenceBridge) {
	t.Helper()
	builder, _ := emptyOwner(t)
	input := mixedStagedInstallation(t, builder)
	store := pendingStore(t, "running")
	clear(store.records)
	services := &mixedPortableServices{fixture: readMixedPortable(t, mixedHandoffFixture, "committed"), store: store}
	installMixedPortableServices(&input, services)
	bridge := &mixedAbsenceBridge{mixedPortableServices: services, refuse: true}
	for id, value := range input.Backends {
		for reference, service := range value.Services {
			if service.Bridge != nil {
				service.Bridge = bridge
				value.Services[reference] = service
			}
		}
		value.Evidence = mixedAbsenceEvidence{services}
		input.Backends[id] = value
	}
	installed, err := NewMixedRuntimeBinding(input)
	if err != nil {
		t.Fatal(err)
	}
	var ref struct {
		Before binding.RuntimeSnapshotV1 `json:"before"`
	}
	raw, err := os.ReadFile("testdata/mixed-staged.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &ref); err != nil {
		t.Fatal(err)
	}
	store.snapshot.Snapshot = ref.Before
	installation, valid := installed.(*mixedRuntimeInstallation)
	if !valid {
		t.Fatalf("installed binding = %T", installed)
	}
	store.run = "run:" + installation.runID
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub"}, Options{
		Profile: profile.P1, Store: &executionGenerationStore{startupStore: store, generation: 1}, Lease: &ownerLease{}, Authority: startupAuthority{},
		Clock: testStartupClock, RunScope: store.run, MixedRuntime: installed,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	services.owner = owner
	applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
	return owner, store, bridge
}

// TestMixedAbsenceUsesTheOriginalInstallationAndPermitsANewHandoff ports the reference test
// test_mixed_absence_uses_the_original_installation_and_permits_a_new_handoff.
func TestMixedAbsenceUsesTheOriginalInstallationAndPermitsANewHandoff(t *testing.T) {
	want := readMixedAbsence(t)
	owner, store, bridge := newMixedAbsenceCase(t)
	actor := startupIdentity("operator")
	if componentPresent(owner.evidence) {
		t.Fatal("the mixed case installed a target evidence owner")
	}
	parent := applyMixed(t, owner, MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "refused-transfer"})
	original := provider.OperationData(store.records[parent])
	requireAbsenceParent(t, original, want)
	if _, err := owner.SuperviseOperation(t.Context(), actor, SupervisionRequest{OperationID: parent, ControlID: "absence", Action: Reconcile}); err != nil {
		t.Fatal(err)
	}
	child, err := owner.ResolveBackendAbsence(t.Context(), actor, parent, "absence", "verified-absence")
	if err != nil {
		t.Fatal(err)
	}
	childID, _ := child.OperationId.Value()
	current := provider.OperationData(store.records[parent])
	scope := store.records[childID].AdmissionContext()
	if !absenceResolved(store.records[parent], store.records) || !sameWire(current.Status, original.Status) || !current.Invocation.Reserved ||
		scope.OperationKind != want.Child.OperationKind || scope.ParentOperationID == nil || *scope.ParentOperationID != parent {
		t.Fatal("the absence child did not link to an unchanged reserved parent")
	}
	bridge.refuse = false
	// The reference bridge reports the current history head. The failed
	// transfer appended its failure event after the activation.
	bridge.stageEdit = func(kind string, stage map[string]any) {
		if kind == "handoff" {
			stage["predecessor_history_head"] = "composition:" + parent + ":failure"
		}
	}
	resumed := applyMixed(t, owner, MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "after-absence"})
	status, err := owner.Operation(t.Context(), actor, resumed)
	state, _ := status.State.Value()
	if err != nil || string(state) != want.Resumed.State || bridge.starts != want.Resumed.Starts {
		t.Fatalf("resumed state = %s, starts %d, calls %v, %v", state, bridge.starts, bridge.calls, err)
	}
	cut := mixedCompositionCut(t, owner)
	number, valid := cut["phase_revision"].(json.Number)
	if revision, err := number.Int64(); !valid || err != nil || revision != int64(want.Resumed.PhaseRevision) {
		t.Fatalf("phase revision = %v, %v", cut["phase_revision"], err)
	}
	after := strings.ReplaceAll(string(want.After), want.OperationID, parent)
	requireMixedHistory(t, owner, mixedStagedCase{ActivationID: want.ActivationID, OperationID: want.Resumed.OperationID,
		After: json.RawMessage(after), State: want.Resumed.State, Diagnostics: []portableDiagnostic{}}, bridge.activation(), resumed)
}

// requireAbsenceParent compares the refused mixed parent with the reference.
func requireAbsenceParent(t *testing.T, parent provider.OperationRecordData, want mixedAbsenceReference) {
	t.Helper()
	if state, _ := parent.Status.State.Value(); string(state) != want.Parent.State || parent.Invocation.Reserved != want.Parent.Reserved ||
		(parent.Invocation.ReleaseCommitment != nil) != want.Parent.Released {
		t.Fatalf("parent state = %s, reserved %v", state, parent.Invocation.Reserved)
	}
	codes := []string{}
	diagnostics, _ := parent.Status.Diagnostics.Value()
	for _, diagnostic := range diagnostics {
		code, _ := diagnostic.Code.Value()
		codes = append(codes, code)
	}
	if strings.Join(codes, ",") != strings.Join(want.Parent.DiagnosticCodes, ",") {
		t.Fatalf("parent diagnostics = %v, want %v", codes, want.Parent.DiagnosticCodes)
	}
}

// TestPhaseQuiescenceRecognizesAReconciledNonMixedParent ports the reference test
// test_phase_quiescence_recognizes_a_reconciled_nonmixed_parent.
func TestPhaseQuiescenceRecognizesAReconciledNonMixedParent(t *testing.T) {
	owner, store, _ := newMixedAbsenceCase(t)
	owner.evidence = providerExecutionEvidence{}
	native := installProviderResultBackend(t, owner, store, false)
	owner.target.components.Operations = &absenceBackend{providerExecutionTestBackend: native, effect: "absent", cessation: true}
	actor := startupIdentity("operator")
	receipt, err := owner.submitProviderEffect(t.Context(), actor, effectRequest{
		kind: provisioningDomain, key: "parent",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("non-mixed parent"))},
		plan:       map[string]any{"purpose": "execution", "operations": []any{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	parent, _ := receipt.OperationId.Value()
	if err = owner.mixedQuiescent(t.Context()); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("a reserved parent left the phase quiescent: %v", err)
	}
	if _, err = owner.SuperviseOperation(t.Context(), actor, SupervisionRequest{OperationID: parent, ControlID: "absence", Action: Reconcile}); err != nil {
		t.Fatal(err)
	}
	if _, err = owner.ResolveBackendAbsence(t.Context(), actor, parent, "absence", "child"); err != nil {
		t.Fatal(err)
	}
	if !absenceResolved(store.records[parent], store.records) {
		t.Fatal("the child does not link to its parent")
	}
	if err = owner.mixedQuiescent(t.Context()); err != nil {
		t.Fatalf("a reconciled parent kept the phase outstanding: %v", err)
	}
}
