package control

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/realization"
)

func TestRuntimeRealizationReadbackKeepsIndependentObservationBindings(t *testing.T) {
	const address = "provision.node.server"
	envelope := digest.SHA256([]byte("selected envelope"))
	configuration := digest.SHA256([]byte("selected configuration"))
	observation := runtimecontract.RealizationObservationDisclosure{
		Address: address, FieldPath: "nodes.server.operating-system", Domain: "runtime-realization", RequirementKind: "operating-system",
		VerificationScope: "presence", ObservationStrength: "guest-observed", BindingVerified: true,
		OperatingSystem: &runtimecontract.ObservedOperatingSystemIdentity{Family: "linux", Distribution: "debian", Version: "12"},
		OperationID:     new("operation:server"), EnvelopeDigest: &envelope,
		ConfigurationDigest: &configuration, ObserverVersion: new("1.0.0"), Sequence: new(int64(7)),
	}
	result := runtimecontract.ApplyResult{OperationalRealizationObservations: []runtimecontract.RealizationObservationDisclosure{observation}}
	view, err := observationReadbackView(result)
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := view.RealizationObservations.Value()
	if len(rows) != 1 || result.Snapshot.RealizationObservations.Present() {
		t.Fatal("temporary readback changed the original snapshot")
	}
	doc, err := transportObject(rows[0])
	if err != nil || doc["operation_id"] != *observation.OperationID || doc["envelope_digest"] != envelope ||
		doc["configuration_digest"] != configuration || doc["observer_version"] != *observation.ObserverVersion ||
		doc["binding_verified"] != true || doc["sequence"] != json.Number("7") || doc["observed_value"] != nil {
		t.Fatalf("verification lost an observation binding: %v", err)
	}
	os, _ := doc["operating_system"].(map[string]any)
	if os["family"] != "linux" || os["distribution"] != "debian" || os["version"] != "12" {
		t.Fatalf("operating system readback retained %v", os)
	}
}

func TestRuntimeRealizationProvenanceFollowsSurvivingResources(t *testing.T) {
	const stable, replaced, deleted, foreign = "provision.node.stable", "provision.node.replaced", "provision.node.deleted", "provision.node.foreign"
	row := func(address, provenance string) realization.Provenance {
		return realization.Provenance{Address: address, FieldPath: "/platform", Domain: provisioningDomain, Kind: "operating-system",
			Posture: "open", Provenance: provenance, GoverningScope: "#/nodes"}
	}
	var previous binding.RuntimeSnapshotV1
	if err := setField(&previous.RealizationProvenance, []any{realizationProvenanceRow(row(stable, "author-declared")),
		realizationProvenanceRow(row(replaced, "author-declared")), realizationProvenanceRow(row(deleted, "author-declared"))}); err != nil {
		t.Fatal(err)
	}
	var next binding.RuntimeSnapshotV1
	entry := json.RawMessage(`{"kind":"node"}`)
	if err := setField(&next.Entries, map[string]json.RawMessage{stable: entry, replaced: entry}); err != nil {
		t.Fatal(err)
	}
	if err := retainRealizationProvenance(&next, previous, []string{replaced, deleted},
		[]realization.Provenance{row(replaced, "backend-selected"), row(foreign, "backend-selected")}); err != nil {
		t.Fatal(err)
	}
	rows, _ := next.RealizationProvenance.Value()
	if len(rows) != 2 {
		t.Fatalf("retained %d provenance rows for two surviving resources", len(rows))
	}
	stableAddress, _ := rows[0].Address.Value()
	newAddress, _ := rows[1].Address.Value()
	newOrigin, _ := rows[1].Provenance.Value()
	if stableAddress != stable || newAddress != replaced || newOrigin != "backend-selected" {
		t.Fatalf("provenance points to %q and %q with replacement origin %q", stableAddress, newAddress, newOrigin)
	}
}
