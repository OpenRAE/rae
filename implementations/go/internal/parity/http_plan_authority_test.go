package parity

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/httpapi"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type httpPlanReference struct {
	Manifest    binding.BackendManifestV2     `json:"Manifest"`
	Predecessor binding.RuntimeSnapshotV1     `json:"Predecessor"`
	Envelope    binding.RealizationEnvelopeV1 `json:"Envelope"`
	Original    struct {
		Document json.RawMessage `json:"Document"`
	} `json:"Original"`
}

type httpRefreshCollector struct {
	backend.Provisioner

	calls int
}

func (p *httpRefreshCollector) RefreshInventory(context.Context, binding.ProvisioningPlanV1, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	p.calls++
	return runtimecontract.ApplyResult{}, nil
}

// These dependencies are configured but must not be used for an unattested
// inventory result. A call would fail the fixture immediately.
type unusedHTTPInventory struct {
	admission.MaterializationInventoryContext
}
type unusedHTTPArchive struct {
	control.MaterializationArchivePublisher
	admission.MaterializationArchiveContext
}

func TestHTTPRegisteredNonemptyPlanInventoryRefresh(t *testing.T) {
	for _, variant := range []string{"registered", "unregistered-empty", "altered-empty"} {
		t.Run(variant, func(t *testing.T) { assertHTTPPlanRefresh(t, variant) })
	}
}

func assertHTTPPlanRefresh(t *testing.T, variant string) {
	t.Helper()
	handler, collector, phase := httpRefreshFixture(t, variant != "unregistered-empty")
	body, err := json.Marshal(phase)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err = json.Unmarshal(body, &document); err != nil {
		t.Fatal(err)
	}
	operations, ok := document["operations"].([]any)
	if !ok || len(operations) == 0 {
		t.Fatal("fixture needs a genuine nonempty plan")
	}
	if variant != "registered" {
		document["operations"] = []any{}
	}
	document["inventory_refresh"] = true
	body, err = json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequestWithContext(t.Context(), "POST", "/operations/provisioning", strings.NewReader(string(body)))
	request.Header.Set("Authorization", "Bearer operator")
	request.Header.Set("Idempotency-Key", "registered-refresh")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	wantStatus, wantCalls := 200, 1
	if variant != "registered" {
		wantStatus, wantCalls = 403, 0
	}
	if response.Code != wantStatus || collector.calls != wantCalls {
		t.Fatalf("status=%d calls=%d, want %d/%d; body=%s", response.Code, collector.calls, wantStatus, wantCalls, response.Body.String())
	}
}

func httpRefreshReference(t *testing.T) httpPlanReference {
	t.Helper()
	raw, err := os.ReadFile("../../contract/admission/testdata/materialization-inventory.json")
	if err != nil {
		t.Fatal(err)
	}
	var references []httpPlanReference
	if err = json.Unmarshal(raw, &references); err != nil {
		t.Fatal(err)
	}
	return references[1]
}

func httpRefreshFixture(t *testing.T, register bool) (*httpapi.Handler, *httpRefreshCollector, binding.ProvisioningPlanV1) {
	t.Helper()
	reference := httpRefreshReference(t)
	provisioner, err := stub.NewProvisionerWithConfiguration(stub.Configuration{Envelope: &reference.Envelope})
	if err != nil {
		t.Fatal(err)
	}
	collector := &httpRefreshCollector{Provisioner: provisioner}
	target, err := control.NewTargetWithOptions(reference.Manifest, control.Components{Provisioner: collector}, control.TargetOptions{Name: "descendants"})
	if err != nil {
		t.Fatal(err)
	}
	ledger := store.NewMemory()
	plane, err := control.New(target, control.Options{Store: ledger, Clock: participantFixtureClock, Authority: participantFixtureAuthority{}, RunScope: "run:run-1", MaterializationInventory: &unusedHTTPInventory{}, MaterializationArchive: &unusedHTTPArchive{}, EnforceFinalSinkFlowControl: new(false)})
	if err != nil {
		t.Fatal(err)
	}
	cut, err := ledger.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal([]byte(`"runtime-snapshot/v1"`), &reference.Predecessor.SchemaVersion); err != nil {
		t.Fatal(err)
	}
	if _, err = ledger.SaveSnapshot(t.Context(), reference.Predecessor, cut.Revision); err != nil {
		t.Fatal(err)
	}
	plan := httpRefreshPlan(t, target, reference)
	if register {
		if _, err = plane.RegisterPlannerProducedPlan(t.Context(), plan); err != nil {
			t.Fatal(err)
		}
	}
	security := httpapi.DefaultSecurity()
	security.BearerTokens = map[string]httpapi.Principal{"operator": {Identity: "operator", TargetName: "descendants", Roles: []httpapi.Role{httpapi.Operator}}}
	handler, err := httpapi.New(plane, httpapi.Options{Security: &security})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := handler.Close(); err != nil {
			t.Error(err)
		}
	})
	return handler, collector, plan.Provisioning()
}

//nolint:ireturn // The regression requires a genuine sealed planner result.
func httpRefreshPlan(t *testing.T, target control.Target, reference httpPlanReference) planning.ExecutionPlan {
	t.Helper()
	scenario, err := sdl.Parse(reference.Original.Document, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	run, name := "run-1", "descendants"
	result, err := planning.PlanWithManifest(compiled, target.Manifest(), planning.Options{Scope: &planning.Scope{RunID: &run, TargetName: &name}, Snapshot: &reference.Predecessor, RealizationEnvelope: &reference.Envelope})
	if err != nil || !result.Plan.Valid() {
		t.Fatalf("planner result=%+v error=%v", result.Diagnostics, err)
	}
	return result.Plan
}
