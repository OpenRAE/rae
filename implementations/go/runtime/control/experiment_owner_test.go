package control

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type experimentAdmissionFixture struct {
	trialServiceFixture

	cuts []string
}

type experimentTestActor struct {
	startupIdentity

	target string
}

func (actor experimentTestActor) TargetRef() string { return actor.target }

func (service *experimentAdmissionFixture) Admit(ctx context.Context, request TrialUnitRequest) error {
	if ctx.Value(extensionContextKey{}) == nil {
		return errors.New("trial callback lacked its extension context")
	}
	service.cuts = append(service.cuts, request.PlanEntryID)
	return nil
}

func TestRuntimeExperimentAdmitsNativeTrialPlansBeforeMountingRuns(t *testing.T) {
	input := experimentRealizationFixture(t)
	owner, store := experimentRuntimeOwner(t, input)
	service := &experimentAdmissionFixture{}
	mounts := 0
	request := ExperimentRequest{Inputs: input, Services: service, StoreFactory: func(context.Context, string) (provider.AtomicStore, error) {
		mounts++
		return nil, errors.New("unexpected run mount")
	}}
	actor := experimentTestActor{startupIdentity("operator"), owner.targetRef()}
	id, err := owner.AdmitExperiment(t.Context(), actor, request)
	expected, _ := input.Plan.PlanId.Value()
	entries, _ := input.Plan.Entries.Value()
	if err != nil || id != expected || len(service.cuts) != len(entries) || len(store.decisions) != 1 {
		t.Fatalf("experiment admission = %q, cuts %v, decisions %d: %v", id, service.cuts, len(store.decisions), err)
	}
	other := experimentTestActor{startupIdentity("other"), owner.targetRef()}
	if _, readErr := owner.ExperimentResults(t.Context(), other, id); readErr == nil {
		t.Fatal("foreign actor obtained experiment results")
	}
	if cancelErr := owner.CancelExperiment(t.Context(), other, id); cancelErr == nil {
		t.Fatal("foreign actor cancelled the experiment")
	}
	results, err := owner.ExperimentResults(t.Context(), actor, id)
	if err != nil || len(results) != 0 || mounts != 0 {
		t.Fatalf("unstarted experiment yielded results or mounted runs: %d results, %d mounts, %v", len(results), mounts, err)
	}
	if cancelErr := owner.CancelExperiment(t.Context(), actor, id); cancelErr != nil {
		t.Fatalf("experiment owner could not retain a cancellation: %v", cancelErr)
	}
	if len(store.decisions) != 2 || mounts != 0 {
		t.Fatal("cancelling an unstarted experiment did not retain exactly one new decision")
	}
}

func TestRuntimeExperimentJournalOutageCannotDispatchOrPublish(t *testing.T) {
	input := experimentRealizationFixture(t)
	owner, store := experimentRuntimeOwner(t, input)
	mounts := 0
	request := ExperimentRequest{Inputs: input, Services: &experimentAdmissionFixture{}, StoreFactory: func(context.Context, string) (provider.AtomicStore, error) {
		mounts++
		return nil, errors.New("unexpected run mount")
	}}
	actor := experimentTestActor{startupIdentity("operator"), owner.targetRef()}
	id, err := owner.AdmitExperiment(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	decisions := len(store.decisions)
	owner.store = unavailableRunJournal{store, "read", fault.New(fault.Operational, "fixture-experiment-journal-unavailable", nil)}
	if progress, advanceErr := owner.AdvanceExperiment(t.Context(), actor, id); advanceErr == nil || progress.ExecutionAttemptID != nil {
		t.Fatalf("journal outage advanced the experiment: %+v, %v", progress, advanceErr)
	}
	if results, readErr := owner.ExperimentResults(t.Context(), actor, id); readErr == nil || len(results) != 0 {
		t.Fatalf("journal outage published experiment results: %v", readErr)
	}
	if cancelErr := owner.CancelExperiment(t.Context(), actor, id); cancelErr == nil || len(store.decisions) != decisions+1 || mounts != 0 {
		t.Fatalf("journal outage lost the cancellation claim, acknowledged completion, or mounted a run: %v", cancelErr)
	}
	owner.store = store
	if cancelErr := owner.CancelExperiment(t.Context(), actor, id); cancelErr != nil || len(store.decisions) != decisions+1 {
		t.Fatalf("recovered journal did not retain the cancellation: %v", cancelErr)
	}
}

func TestRuntimeExperimentHoldsTrialWithUnverifiedRealization(t *testing.T) {
	input := experimentRealizationFixture(t)
	owner, root := experimentRuntimeOwner(t, input)
	var envelope binding.RealizationEnvelopeV1
	if err := json.Unmarshal(input.RealizationEnvelope.JSON(), &envelope); err != nil {
		t.Fatal(err)
	}
	provisioner, err := stub.NewProvisionerWithConfiguration(stub.Configuration{Envelope: &envelope})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Provisioner = provisioner
	service := &experimentAdmissionFixture{}
	mounted := make(map[string]*trialStoreFixture)
	request := ExperimentRequest{Inputs: input, Services: service, StoreFactory: func(_ context.Context, run string) (provider.AtomicStore, error) {
		store := &trialStoreFixture{startupStore: pendingStore(t, stateRunning)}
		clear(store.records)
		store.target, store.run = root.target, "run:"+run
		mounted[run] = store
		return store, nil
	}}
	actor := experimentTestActor{startupIdentity("operator"), owner.targetRef()}
	id, err := owner.AdmitExperiment(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	var firstAttempt string
	for range 2 {
		progress, err := owner.AdvanceExperiment(t.Context(), actor, id)
		if err != nil || progress.ExperimentID != id || progress.State != stateIndeterminate ||
			progress.ExecutionAttemptID == nil || len(mounted) != 1 {
			t.Fatalf("unverified realization did not hold the admitted trial: %+v, %v", progress, err)
		}
		if firstAttempt != "" && firstAttempt != *progress.ExecutionAttemptID {
			t.Fatal("retry replaced the unsettled trial attempt")
		}
		firstAttempt = *progress.ExecutionAttemptID
	}
	for _, store := range mounted {
		checkUnverifiedTrialRun(t, store)
	}
	if len(root.records) != 0 {
		t.Fatal("experiment provisioned resources in its parent ledger")
	}
}

func checkUnverifiedTrialRun(t *testing.T, store *trialStoreFixture) {
	t.Helper()
	entries, _ := store.snapshot.Snapshot.Entries.Value()
	if len(store.records) != 2 || store.leaseCalls != 1 || len(entries) != 0 || store.snapshot.Revision != 13 {
		t.Fatal("unverified realization altered the committed trial state")
	}
	for _, record := range store.records {
		if record.AdmissionContext().OperationKind != provisioningDomain {
			continue
		}
		state, _ := record.Status().State.Value()
		if state != stateIndeterminate {
			t.Fatalf("unverified provisioning settled as %q", state)
		}
		diagnostics, _ := record.Status().Diagnostics.Value()
		for _, item := range diagnostics {
			if code, _ := item.Code.Value(); code == "runtime.control-plane.backend-realization-invalid" {
				return
			}
		}
	}
	t.Fatal("trial did not retain the missing realization evidence diagnostic")
}

func experimentRuntimeOwner(t *testing.T, input trial.RealizationInputs) (*runtimeOwner, *startupStore) {
	t.Helper()
	store := pendingStore(t, stateRunning)
	clear(store.records)
	store.target = "target:" + input.BackendKey.ComponentName
	return experimentOwnerWithLedger(t, input, store, &ownerLease{}), store
}

func experimentOwnerWithLedger(t *testing.T, input trial.RealizationInputs, ledger provider.AtomicStore, lease provider.OwnerLease) *runtimeOwner {
	t.Helper()
	validator, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := admission.NormalizeBackendManifest(validator, *input.ApparatusManifests[input.BackendKey].Backend)
	if err != nil {
		t.Fatal(err)
	}
	name := input.BackendKey.ComponentName
	target := &runtimeTarget{name: name, manifest: manifest}
	owner, err := newRuntimeOwner(t.Context(), target, Options{
		Profile: profile.P1, Store: ledger, Lease: lease, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	return owner
}

type experimentRealizationSource struct {
	Family     json.RawMessage                            `json:"family"`
	Experiment json.RawMessage                            `json:"experiment"`
	Envelope   json.RawMessage                            `json:"realization_envelope"`
	Task       binding.ExperimentTaskV1                   `json:"task"`
	Capture    map[string]binding.ExperimentCaptureSpecV1 `json:"capture_specs"`
	Manifests  []struct {
		Key      [4]string       `json:"key"`
		Manifest json.RawMessage `json:"manifest"`
	} `json:"apparatus_manifests"`
}

func experimentRealizationFixture(t *testing.T) trial.RealizationInputs {
	t.Helper()
	source, err := os.ReadFile("../../processor/trial/testdata/compiler-reference.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := reader.Close(); err != nil {
			t.Error(err)
		}
	}()
	var corpus struct {
		Cases []struct {
			Name    string                      `json:"name"`
			Plan    binding.AdmittedTrialPlanV1 `json:"plan"`
			Request experimentRealizationSource `json:"request"`
		} `json:"cases"`
	}
	if err := json.NewDecoder(reader).Decode(&corpus); err != nil {
		t.Fatal(err)
	}
	for _, row := range corpus.Cases {
		if row.Name == "processor-realization" {
			return experimentRealizationInputs(t, row.Plan, row.Request)
		}
	}
	t.Fatal("processor-realization fixture was unavailable")
	return trial.RealizationInputs{}
}

func experimentRealizationInputs(t *testing.T, plan binding.AdmittedTrialPlanV1, source experimentRealizationSource) trial.RealizationInputs {
	t.Helper()
	owner, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	family, err := sdl.Parse(source.Family, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	family, err = sdl.AdmitFamily(family)
	if err != nil {
		t.Fatal(err)
	}
	experiment, err := owner.Validate("experiment-authoring-input-v1", source.Experiment, snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := owner.Validate("realization-envelope-v1", source.Envelope, snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	input := trial.RealizationInputs{Plan: plan, Family: family, Experiment: experiment, RealizationEnvelope: envelope,
		Task: source.Task, CaptureSpecs: source.Capture, ApparatusManifests: map[trial.ApparatusManifestKey]admission.ApparatusManifest{}}
	for _, row := range source.Manifests {
		key := trial.ApparatusManifestKey{ComponentKind: row.Key[0], ComponentName: row.Key[1], ComponentVersion: row.Key[2], ManifestVersion: row.Key[3]}
		value := admission.ApparatusManifest{Backend: new(binding.BackendManifestV2)}
		if key.ComponentKind == "backend" {
			input.BackendKey = key
			err = json.Unmarshal(row.Manifest, value.Backend)
		} else {
			value = admission.ApparatusManifest{Processor: new(binding.ProcessorManifestV2)}
			err = json.Unmarshal(row.Manifest, value.Processor)
		}
		if err != nil {
			t.Fatal(err)
		}
		input.ApparatusManifests[key] = value
	}
	return input
}

func TestRuntimeExperimentSequenceUsesTheAdmittedActor(t *testing.T) {
	input := experimentRealizationFixture(t)
	owner, store := experimentRuntimeOwner(t, input)
	actor := experimentTestActor{startupIdentity("operator&reviewer"), owner.targetRef()}
	worker := experimentSequenceWorker{sequenceWorker("worker:state"), owner.targetRef()}
	id, err := owner.AdmitExperiment(t.Context(), actor, ExperimentRequest{Inputs: input, Services: &experimentAdmissionFixture{}, StoreFactory: func(context.Context, string) (provider.AtomicStore, error) {
		return nil, errors.New("cancelled experiment must not mount a run")
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err = owner.CancelExperiment(t.Context(), actor, id); err != nil {
		t.Fatal(err)
	}
	reference, err := owner.BindSequence(t.Context(), actor, SequenceOptions{Kind: "experiment", ScopeID: id, ExecutionID: "once", WorkerID: worker.ActorRef(), StateQueue: "state"})
	if err != nil {
		t.Fatal(err)
	}
	if len(store.decisions) != 3 {
		t.Fatalf("expected experiment, cancellation, and binding decisions, got %d", len(store.decisions))
	}
	assertCanonicalExperimentDigest(t, store, reference.RequestDigest)
	if authority, err := owner.WorkerAuthority(t.Context(), worker); err != nil {
		t.Fatal(err)
	} else if state, err := authority.AdvanceRuntime(t.Context(), reference); err != nil || state != "cancelled" {
		t.Fatalf("experiment sequence: %q, %v", state, err)
	}
}

func assertCanonicalExperimentDigest(t *testing.T, ledger *startupStore, got string) {
	t.Helper()
	for _, record := range ledger.decisions {
		if record.SchemaVersion() != "runtime-experiment/v1" {
			continue
		}
		raw := record.JSON()
		canonical, err := canonjson.JCS(raw)
		if err != nil || !bytes.Contains(canonical, []byte("operator&reviewer")) ||
			got != digest.SHA256(canonical) || got == digest.SHA256(raw) {
			t.Fatalf("experiment sequence digest did not commit to canonical JSON: %v", err)
		}
		return
	}
	t.Fatal("admitted experiment decision is missing")
}

type experimentSequenceWorker struct {
	sequenceWorker

	target string
}

func (worker experimentSequenceWorker) TargetRef() string { return worker.target }

func TestRuntimeExperimentRefusesAnIncompleteRequest(t *testing.T) {
	input := experimentRealizationFixture(t)
	owner, _ := experimentRuntimeOwner(t, input)
	factory := func(context.Context, string) (provider.AtomicStore, error) {
		return nil, errors.New("unexpected run mount")
	}
	actor := experimentTestActor{startupIdentity("operator"), owner.targetRef()}
	for name, request := range map[string]ExperimentRequest{
		"no services":      {Inputs: input, StoreFactory: factory},
		"no store factory": {Inputs: input, Services: &experimentAdmissionFixture{}},
		"no archive":       {Inputs: input, Services: &experimentAdmissionFixture{}, StoreFactory: factory, Replacement: &ExperimentReplacement{}},
	} {
		if _, err := owner.AdmitExperiment(t.Context(), actor, request); err == nil {
			t.Fatalf("%s: the experiment was admitted", name)
		}
	}
}
