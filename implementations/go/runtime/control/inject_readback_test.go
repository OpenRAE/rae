package control

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type injectTestIdentity string

func (i injectTestIdentity) ActorRef() string { return string(i) }
func (injectTestIdentity) ScopeRef() string   { return "role:operator" }
func (injectTestIdentity) TargetRef() string  { return "target:reference" }

func loadInjectFixture(t *testing.T, name string, output any) {
	t.Helper()
	raw, err := os.ReadFile("../../../../contracts/fixtures/control-plane/" + name) // #nosec G304 -- This test selects fixed contract fixtures.
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, output); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeInjectReadbackMatchesReferenceCorrelation(t *testing.T) {
	var occurrence binding.InjectOccurrenceV1
	var request binding.BackendOperationRequestV1
	var outcome binding.InjectOccurrenceOutcomeV1
	var correlation binding.InjectOccurrenceCorrelationV1
	loadInjectFixture(t, "inject-occurrence-v1/valid/participant-free-environment.json", &occurrence)
	loadInjectFixture(t, "backend-operation-request-v1/valid/inject-release.json", &request)
	loadInjectFixture(t, "inject-occurrence-outcome-v1/valid/participant-free-environment.json", &outcome)
	loadInjectFixture(t, "inject-occurrence-correlation-v1/valid/participant-free-environment.json", &correlation)
	id, _ := occurrence.OperationId.Value()
	disposition, _ := outcome.Response.Value()
	var response binding.BackendOperationResponseV1
	if err := encodeTo(disposition, &response); err != nil {
		t.Fatal(err)
	}
	acknowledge, err := makeProviderResponse(request, 2, map[string]any{"kind": "acknowledgement", "disposition": "accepted", "reason": nil})
	if err != nil {
		t.Fatal(err)
	}
	authority, _ := occurrence.Admission.Value()
	commitment, _ := authority.RequestCommitment.Value()
	claim, err := makeClaim(operationClaim{scope: provider.OperationAdmissionContext{
		ActorID: "researcher-1", AuthorizationScope: []string{"role:operator"},
		TargetScope: "target:reference", RunScope: "run:environment-1", OperationKind: "orchestration",
		RequestCommitment: commitment,
	}, domain: "orchestration", key: "researcher-release-key-1", fingerprint: commitment}, id, "2026-01-01T00:00:00Z", "succeeded")
	if err != nil {
		t.Fatal(err)
	}
	data := provider.OperationData(claim)
	data.Inject, data.InjectOutcome = &occurrence, &outcome
	data.Invocation = &provider.InvocationState{Request: request, Consumed: true,
		ReleaseCommitment: &commitment, Responses: []binding.BackendOperationResponseV1{acknowledge, response}}
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	checkInjectRecordRequiresItsAuthorityAndTranscript(t, record)
	store := pendingStore(t, "running")
	clear(store.records)
	store.target, store.run, store.records[id] = "target:reference", "run:environment-1", record
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "reference"}, Options{
		Store: store, Lease: &ownerLease{}, RunScope: store.run, Profile: profile.P1, Authority: startupAuthority{},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	result, err := owner.InjectCorrelation(t.Context(), injectTestIdentity("researcher-1"), id)
	if err != nil || result == nil {
		t.Fatalf("reference correlation was absent: %v", err)
	}
	got, _ := commitmentOf(result)
	want, _ := commitmentOf(correlation)
	if got != want {
		t.Fatal("correlation differed from the shared reference fixture")
	}
	foreign, err := owner.InjectOutcome(t.Context(), injectTestIdentity("other"), id)
	if err != nil || foreign != nil {
		t.Fatal("inject outcome was disclosed to a different actor")
	}
}

func checkInjectRecordRequiresItsAuthorityAndTranscript(t *testing.T, record provider.OperationRecord) {
	t.Helper()
	for _, row := range []struct {
		name   string
		change func(*provider.OperationRecordData) error
	}{
		{"outcome without occurrence", func(data *provider.OperationRecordData) error {
			data.Inject = nil
			return nil
		}},
		{"occurrence from a different operation", func(data *provider.OperationRecordData) error {
			return setField(&data.Inject.OperationId, "another-inject-operation")
		}},
		{"occurrence with different actor authority", func(data *provider.OperationRecordData) error {
			context, _ := data.Inject.Admission.Value()
			if err := setField(&context.ActorId, "another-operator"); err != nil {
				return err
			}
			return setField(&data.Inject.Admission, context)
		}},
		{"outcome without invocation", func(data *provider.OperationRecordData) error {
			data.Invocation = nil
			return nil
		}},
		{"outcome without its response", func(data *provider.OperationRecordData) error {
			data.Invocation.Responses = data.Invocation.Responses[:1]
			return nil
		}},
		{"outcome bound to another occurrence", func(data *provider.OperationRecordData) error {
			occurrence, _ := data.InjectOutcome.Occurrence.Value()
			if err := setField(&occurrence.ArtifactId, "foreign-occurrence"); err != nil {
				return err
			}
			return setField(&data.InjectOutcome.Occurrence, occurrence)
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			data := provider.OperationData(record)
			if err := row.change(&data); err != nil {
				t.Fatal(err)
			}
			if _, err := provider.NewOperationRecord(data); err == nil {
				t.Fatal("inject record accepted an unbound outcome or occurrence")
			}
		})
	}
}
