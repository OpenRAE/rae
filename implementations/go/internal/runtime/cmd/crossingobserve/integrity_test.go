package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/crossingtrace"
)

func TestCrossingIntegrityAcceptsFreshPublicObservations(t *testing.T) {
	observations, err := observeCrossingCases(t.Context(), crossingFixtureInput(t))
	if err != nil {
		t.Fatal(err)
	}
	// Test the wire path as well as native values. Private recorder pointers and
	// fixture objects must play no part in admission.

	raw, err := json.Marshal(observations) //nolint:musttag // Preserve the provider SnapshotState and private Event wire fields.
	if err != nil {
		t.Fatal(err)
	}
	var detached map[string]*crossingObservation
	if err = observerStrictDecode(raw, &detached); err != nil {
		t.Fatal(err)
	}
	result, err := validateCrossingCases(t.Context(), detached)
	if err != nil {
		t.Fatal(err)
	}
	for name, issues := range result {
		if len(issues) > 0 {
			t.Errorf("%s: %v", name, issues)
		}
	}
	prior, err := observerCopy(*detached["provider/owner"])
	if err != nil {
		t.Fatal(err)
	}
	editIntegritySnapshot(t, &prior.After.Snapshot, func(doc map[string]any) { doc["participant_control_evaluation_history"] = map[string]any{} })
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	issues, err := crossingIntegrity(t.Context(), validator, &prior)
	if err != nil || !slices.Contains(issues, "history-integrity-invalid") {
		t.Fatalf("retained evaluation prefix rewrite was accepted: %v %v", issues, err)
	}
}
func TestCrossingIntegrityRejectsPublicationTampering(t *testing.T) {
	observation, validator := forbiddenIntegrityFixture(t)
	for _, test := range []struct {
		name, code string
		change     func(*crossingObservation)
	}{
		{"audit", "audit-prefix-changed", func(o *crossingObservation) { o.AuditAfter = nil }},
		{"record", "operation-records-not-preserved", func(o *crossingObservation) {
			for id := range o.RecordsBefore {
				delete(o.RecordsAfter, id)
				break
			}
		}},
		{"backend", "backend-executed-during-refusal", func(o *crossingObservation) { o.BackendCalls = 1 }},
		{"prior-record-before-commit", "operation-records-not-preserved", func(o *crossingObservation) {
			for id := range o.RecordsBefore {
				delete(o.Commits[0].RecordsBefore, id)
				break
			}
		}},
		{"prior-record-after-commit", "operation-records-not-preserved", func(o *crossingObservation) {
			for id := range o.RecordsBefore {
				delete(o.Commits[0].RecordsAfter, id)
				break
			}
		}},
		{"audit-before-commit", "audit-prefix-changed", func(o *crossingObservation) { o.Commits[0].AuditBefore = nil }},
		{"audit-after-commit", "audit-prefix-changed", func(o *crossingObservation) { o.Commits[0].AuditAfter = o.Commits[0].AuditAfter[1:] }},
		{"expected-revision", "partial-publication", func(o *crossingObservation) { o.Commits[0].ExpectedRevision++ }},
		{"identity", "identity-context-mismatch", func(o *crossingObservation) { o.Binding["controller"] = "different" }},
		{"final-cut", "partial-publication", func(o *crossingObservation) {
			id, _ := o.Commits[len(o.Commits)-1].Record.Receipt.OperationId.Value()
			record := o.RecordsAfter[id]
			record.RequestFingerprint = "different"
			o.RecordsAfter[id] = record
		}},
	} {
		t.Run(test.name, func(t *testing.T) { requireIntegrityTamper(t, observation, validator, test.change, test.code) })
	}
}

func TestCrossingIntegrityRejectsHistoryAndAuthorizationTampering(t *testing.T) {
	original, validator := forbiddenIntegrityFixture(t)
	for _, test := range []struct {
		name, code string
		change     func(*crossingObservation)
	}{
		{"occurrence-context", "invalid-occurrence-context", func(o *crossingObservation) { o.Validation.Authority = nil }},
		{"identity-context", "operation-context-mismatch", func(o *crossingObservation) { o.Binding["principal"] = "other" }},
		{"history-prefix", "history-prefix-changed", func(o *crossingObservation) {
			o.Before.Snapshot, o.After.Snapshot = o.After.Snapshot, o.Before.Snapshot
		}},
		{"protected-state", "protected-state-changed-after-refusal", func(o *crossingObservation) {
			editIntegritySnapshot(t, &o.After.Snapshot, func(doc map[string]any) { doc["metadata"] = map[string]any{"changed": true} })
		}},
		{"unrelated-refusal-history", "unrelated-refusal-state-change", func(o *crossingObservation) {
			editIntegritySnapshot(t, &o.After.Snapshot, func(doc map[string]any) {
				histories := observerObject(doc["participant_crossing_history"])
				histories["other-participant"] = histories[observerParticipant]
			})
		}},
		{"unowned-history", "unowned-refusal-history-change", func(o *crossingObservation) {
			editIntegritySnapshot(t, &o.After.Snapshot, func(doc map[string]any) {
				histories := observerObject(doc["participant_crossing_history"])
				rows := observerRows(histories[observerParticipant])
				histories[observerParticipant] = append(rows, rows[len(rows)-1])
			})
		}},
		{"expected-audit-content", "partial-publication", func(o *crossingObservation) { o.Commits[0].Audit.Identity = "other" }},
		{"prior-cut", "partial-publication", func(o *crossingObservation) { o.Commits[0].Before.Revision++ }},
		{"receipt", "receipt-record-mismatch", func(o *crossingObservation) {
			raw, err := json.Marshal(o.Receipt)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err = observerDecode(raw, &doc); err != nil {
				t.Fatal(err)
			}
			doc["operation_id"] = "00000000-0000-0000-0000-000000000001"
			if err = observerDecode(observerJSON(doc), &o.Receipt); err != nil {
				t.Fatal(err)
			}
		}},
		{"successful-refusal", "refusal-outcome-invalid", func(o *crossingObservation) { succeedRefusedRecords(t, o) }},
	} {
		t.Run(test.name, func(t *testing.T) { requireIntegrityTamper(t, original, validator, test.change, test.code) })
	}
}
func editIntegritySnapshot(t *testing.T, snapshot *binding.RuntimeSnapshotV1, edit func(map[string]any)) {
	t.Helper()
	doc, err := observerSnapshotDocument(*snapshot)
	if err != nil {
		t.Fatal(err)
	}
	edit(doc)
	if err = observerDecode(observerJSON(doc), snapshot); err != nil {
		t.Fatal(err)
	}
}
func TestCrossingIntegrityPreservesUnknownSnapshotMembersAsInvalidEvidence(t *testing.T) {
	fixture, err := newObserverFixture(t.Context(), crossingFixtureInput(t), "forbidden", "p0")
	if err != nil {
		t.Fatal(err)
	}
	o, err := fixture.observe(t.Context(), "forbidden", "p0", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = fixture.close(); err != nil {
		t.Fatal(err)
	}
	o.finish(t.Context())

	raw, err := json.Marshal(o) //nolint:musttag // Preserve the provider SnapshotState and private Event wire fields.
	if err != nil {
		t.Fatal(err)
	}
	var evidence map[string]any
	if err = observerDecode(raw, &evidence); err != nil {
		t.Fatal(err)
	}
	snapshot := observerObject(observerObject(evidence["After"])["Snapshot"])
	histories := observerObject(snapshot["participant_crossing_history"])
	rows := observerRows(histories[observerParticipant])
	observerObject(rows[0])["unknown_member"] = true
	raw, err = json.Marshal(map[string]any{"version": 1, "operation": integrityOperation, "input": map[string]any{"cases": map[string]any{"case": evidence}}})
	if err != nil {
		t.Fatal(err)
	}
	var output, diagnostic bytes.Buffer
	if code := run(t.Context(), bytes.NewReader(raw), &output, &diagnostic); code != 0 {
		t.Fatalf("wire integrity failed: %d %s", code, diagnostic.String())
	}
	if !bytes.Contains(output.Bytes(), []byte(`"history-integrity-invalid"`)) {
		t.Fatal("unknown snapshot member was silently discarded")
	}
}

func TestCrossingIntegrityDistinguishesLostSuccessAcknowledgmentAndStaleCut(t *testing.T) {
	fixture, err := newObserverFixture(t.Context(), crossingFixtureInput(t), "plain", "p0")
	if err != nil {
		t.Fatal(err)
	}
	o, err := fixture.observe(t.Context(), "plain", "p0", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = fixture.close(); err != nil {
		t.Fatal(err)
	}
	o.finish(t.Context())
	o.ErrorType = "OperationalError"
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	issues, err := crossingIntegrity(t.Context(), validator, o)
	if err != nil || len(issues) > 0 {
		t.Fatalf("proven authorized result became a refusal: %v %v", issues, err)
	}
	o.Events = append(o.Events, crossingtrace.Event{Phase: "runtime.state-cut.changed"})
	issues, err = crossingIntegrity(t.Context(), validator, o)
	if err != nil || !slices.Contains(issues, "backend-executed-during-refusal") {
		t.Fatalf("stale cut hid external execution: %v %v", issues, err)
	}
}

func forbiddenIntegrityFixture(t *testing.T) (*crossingObservation, *admission.Validator) {
	t.Helper()
	fixture, err := newObserverFixture(t.Context(), crossingFixtureInput(t), "forbidden", "p0")
	if err != nil {
		t.Fatal(err)
	}
	observed, err := fixture.observe(t.Context(), "forbidden", "p0", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = fixture.close(); err != nil {
		t.Fatal(err)
	}
	observed.finish(t.Context())
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	return observed, validator
}
func requireIntegrityTamper(t *testing.T, original *crossingObservation, validator *admission.Validator, change func(*crossingObservation), code string) {
	t.Helper()
	candidate, err := observerCopy(*original)
	if err != nil {
		t.Fatal(err)
	}
	change(&candidate)
	issues, err := crossingIntegrity(t.Context(), validator, &candidate)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(issues, code) {
		t.Fatalf("missing %s: %v", code, issues)
	}
}

func succeedRefusedRecords(t *testing.T, o *crossingObservation) {
	t.Helper()
	for id, record := range o.RecordsAfter {
		if _, old := o.RecordsBefore[id]; !old {
			if err := json.Unmarshal([]byte(`"succeeded"`), &record.Status.State); err != nil {
				t.Fatal(err)
			}
			o.RecordsAfter[id] = record
		}
	}
}
