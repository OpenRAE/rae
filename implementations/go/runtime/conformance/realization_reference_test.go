package conformance

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/conformance/realization"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

type realizationEvidenceReference struct {
	Accepted  bool     `json:"accepted"`
	Accounted []string `json:"accounted_operations"`
	Changed   []string `json:"changed_addresses"`
	Expected  []struct {
		Address string `json:"address"`
		Field   string `json:"field_path"`
		Concern string `json:"concern"`
		Value   any    `json:"value"`
	} `json:"expected_observations"`
	Observations []struct {
		Address       string `json:"address"`
		Field         string `json:"field_path"`
		Concern       string `json:"concern"`
		Source        string `json:"source"`
		Value         any    `json:"value"`
		Operation     string `json:"operation_id"`
		Probe         string `json:"probe_digest"`
		Envelope      string `json:"envelope_digest"`
		Configuration string `json:"configuration_digest"`
		Observer      string `json:"observer_version"`
		Origin        string `json:"origin"`
		Sequence      *int64 `json:"sequence"`
		Verified      bool   `json:"binding_verified"`
	} `json:"observations"`
	Driver         bool     `json:"driver_invoked"`
	Mutated        bool     `json:"native_mutated"`
	PortableBefore string   `json:"portable_state_before"`
	PortableAfter  string   `json:"portable_state_after"`
	NativeBefore   string   `json:"native_state_before"`
	NativeAfter    string   `json:"native_state_after"`
	Sequence       int64    `json:"baseline_sequence"`
	Cleanup        bool     `json:"cleanup_verified"`
	Residual       []string `json:"residual_state"`
	Refs           []string `json:"evidence_refs"`
}

func (e realizationEvidenceReference) evidence() realization.Evidence {
	out := realization.Evidence{Accepted: e.Accepted, AccountedOperations: e.Accounted, Changed: e.Changed, DriverInvoked: e.Driver, NativeMutated: e.Mutated, PortableBefore: e.PortableBefore, PortableAfter: e.PortableAfter, NativeBefore: e.NativeBefore, NativeAfter: e.NativeAfter, BaselineSequence: e.Sequence, CleanupVerified: e.Cleanup, ResidualState: e.Residual, EvidenceRefs: e.Refs}
	for _, row := range e.Expected {
		out.Expected = append(out.Expected, realization.ExpectedObservation{Address: row.Address, FieldPath: row.Field, Concern: row.Concern, Value: row.Value})
	}
	for _, row := range e.Observations {
		out.Observations = append(out.Observations, realization.Observation{Address: row.Address, FieldPath: row.Field, Concern: row.Concern, Source: row.Source, Value: row.Value, OperationID: row.Operation, ProbeDigest: row.Probe, EnvelopeDigest: row.Envelope, ConfigurationDigest: row.Configuration, ObserverVersion: row.Observer, Origin: row.Origin, Sequence: row.Sequence, BindingVerified: row.Verified})
	}
	return out
}

type realizationRequestReference struct {
	Digest     string                       `json:"probe_digest"`
	Negative   bool                         `json:"negative"`
	Payload    map[string]any               `json:"payload"`
	Operations []string                     `json:"operations"`
	Evidence   realizationEvidenceReference `json:"evidence"`
}
type recordedRealizationHarness struct {
	test  *testing.T
	rows  []realizationRequestReference
	calls int
}

func (h *recordedRealizationHarness) Execute(_ context.Context, request realization.Request) (realization.Evidence, error) {
	if h.calls >= len(h.rows) {
		h.test.Fatal("an unrecorded realization probe ran")
	}
	row := h.rows[h.calls]
	h.calls++
	if request.ProbeDigest != row.Digest || request.Negative != row.Negative || !equalValue(request.Payload, row.Payload) {
		h.test.Fatal("probe request differs from the independent Python request")
	}
	var operations []string
	if request.Plan != nil {
		for _, operation := range objectRows(listValue(document(*request.Plan), "operations")) {
			if operation["action"] != "unchanged" {
				operations = append(operations, stringValue(operation, "address"))
			}
		}
	}
	if !slices.Equal(operations, row.Operations) || request.Negative != (request.Plan == nil) {
		h.test.Fatal("constructive planning changed the probe operations")
	}
	return row.Evidence.evidence(), nil
}

func TestRealizationOrchestrationMatchesIndependentPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/realization-live-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Name     string                        `json:"target"`
		Manifest backend.Manifest              `json:"manifest"`
		Envelope binding.RealizationEnvelopeV1 `json:"envelope"`
		Requests []realizationRequestReference `json:"requests"`
		Cases    []struct {
			Name    string   `json:"name"`
			Passed  bool     `json:"passed"`
			Outcome string   `json:"outcome"`
			Codes   []string `json:"codes"`
		} `json:"cases"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	target, options := targetFixture(t, stub.DefaultOptions())
	target.Name, target.Manifest = reference.Name, reference.Manifest
	options.Envelope = &reference.Envelope
	harness := &recordedRealizationHarness{test: t, rows: reference.Requests}
	options.Realization = harness
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	run, err := runner.realizationCases(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	if harness.calls != len(reference.Requests) || len(run.cases) != len(reference.Cases) || run.native {
		t.Fatal("realization catalog or native claim changed")
	}
	for i, want := range reference.Cases {
		got := run.cases[i]
		if got.Name != want.Name || got.Passed != want.Passed || got.Basis != portable.HermeticLive {
			t.Fatalf("realization case differs:%+v", got)
		}
	}
}
