package control

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
)

type executionGenerationStore struct {
	*startupStore

	generation int64
	calls      int
}

func (store *executionGenerationStore) AdmitExecutionGeneration(context.Context) (int64, error) {
	store.calls++
	return store.generation, nil
}

func TestRuntimeWorkerStartupRequiresAnExactExecutionGeneration(t *testing.T) {
	store := &executionGenerationStore{startupStore: pendingStore(t, stateRunning)}
	clear(store.records)
	target := startupWorkerTarget(t, store.startupStore)
	dispatcher := &workerDispatcher{}
	options := Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{},
		Clock: testStartupClock, Distributed: dispatcher, Evidence: providerExecutionEvidence{}}
	for _, invalid := range []int64{0, 1 << 53} {
		store.generation = invalid
		owner, err := New(target, options)
		category, _ := fault.CategoryOf(err)
		if owner != nil || category != fault.EvidenceIntegrity {
			t.Fatalf("generation %d admitted worker startup: %v", invalid, err)
		}
	}
	store.generation = 3
	owner, err := New(target, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	worker, err := owner.WorkerAuthority(t.Context(), sequenceWorker(dispatcher.WorkerIdentity()))
	if err != nil || worker == nil || store.calls != 3 || len(store.records) != 0 {
		t.Fatalf("verified startup did not bind the worker after retry: %v", err)
	}
	if _, foreignErr := owner.WorkerAuthority(t.Context(), sequenceWorker("worker:other")); foreignErr == nil {
		t.Fatal("foreign worker obtained startup authority")
	} else if category, _ := fault.CategoryOf(foreignErr); category != fault.Authorization {
		t.Fatalf("foreign worker failed for a different reason: %v", foreignErr)
	}
}

//nolint:ireturn // Only the runtime constructor mints the sealed target.
func startupWorkerTarget(t *testing.T, store *startupStore) Target {
	t.Helper()
	manifest, err := stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true, WithRealizationEnvelope: true})
	if err != nil {
		t.Fatal(err)
	}
	var published binding.BackendManifestV2
	readMaterializationFixture(t, "../../../../contracts/fixtures/backend-manifest/backend-manifest-v2/valid/operation-supervision.json", &published)
	protocols, _ := published.SupportedContractVersions.Value()
	operations := slices.DeleteFunc(slices.Clone(protocols), func(contract string) bool { return !strings.HasPrefix(contract, "backend-operation-") })
	versions, _ := manifest.SupportedContractVersions.Value()
	if updateErr := setField(&manifest.SupportedContractVersions, slices.Concat(versions, operations)); updateErr != nil {
		t.Fatal(updateErr)
	}
	supported, _ := published.Capabilities.Value()
	capabilities, _ := manifest.Capabilities.Value()
	capabilities.OperationSupervision = supported.OperationSupervision
	if updateErr := setField(&manifest.Capabilities, capabilities); updateErr != nil {
		t.Fatal(updateErr)
	}
	provisioner, err := stub.NewProvisioner()
	if err != nil {
		t.Fatal(err)
	}
	orchestrator, err := stub.NewOrchestrator()
	if err != nil {
		t.Fatal(err)
	}
	evaluator, err := stub.NewEvaluator()
	if err != nil {
		t.Fatal(err)
	}
	target, err := NewTarget(manifest, Components{Provisioner: provisioner, Orchestrator: orchestrator,
		Evaluator: evaluator, Operations: &providerExecutionTestBackend{store: store}})
	if err != nil {
		t.Fatal(err)
	}
	return target
}
