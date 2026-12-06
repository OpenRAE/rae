package admission

import (
	"encoding/json"
	"testing"
)

func TestMaterializationNodeReferencesRetainDeclaredGraph(t *testing.T) {
	for _, test := range []struct {
		name       string
		dependency string
		link       string
		namespace  string
		expected   string
		refresh    []any
		accepted   bool
	}{
		{"complete graph", "host", "lan", "nodes.host", "provision.node.host", []any{"provision.node.host", "provision.network.lan"}, true},
		{"missing direct dependency", "missing", "lan", "nodes.host", "provision.node.host", nil, false},
		{"node substituted for network", "host", "host", "nodes.host", "provision.node.host", nil, false},
		{"missing namespace source", "host", "lan", "nodes.missing", "provision.node.host", nil, false},
		{"mismatched namespace target", "host", "lan", "nodes.host", "provision.node.other", nil, false},
		{"invented namespace target", "host", "lan", "", "provision.node.host", nil, false},
		{"refresh edge omitted", "host", "lan", "nodes.host", "provision.node.host", []any{"provision.node.host"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			node := map[string]any{"runtime": map[string]any{"container": map[string]any{
				"namespaces": map[string]any{"network": map[string]any{"target_node_ref": test.namespace}},
			}}}
			entry := map[string]any{
				"resource_type": termNode, "ordering_dependencies": []any{"provision.node.host", "provision.network.lan"},
				"refresh_dependencies": test.refresh,
				"payload": map[string]any{"network_namespace_target": test.expected, "spec": map[string]any{
					"infrastructure": map[string]any{"dependencies": []any{test.dependency}, "links": []any{test.link}},
				}},
			}
			available := map[string]any{
				"host": map[string]any{"address": "provision.node.host", "resource_type": termNode},
				"lan":  map[string]any{"address": "provision.network.lan", "resource_type": termNetwork},
			}
			if err := materializationNodeReferences(entry, node, available); (err == nil) != test.accepted {
				t.Fatalf("node graph admission = %v, accepted = %t", err, test.accepted)
			}
		})
	}
}

func TestMaterializationExecutionChecksObservedResourceMetadataAndNodeProjection(t *testing.T) {
	owner := boundTestOwner(t)
	fixture := materializationInventoryCases(t)[1]
	for _, test := range []struct {
		name   string
		mutate func(map[string]any, map[string]any)
	}{
		{"unexpected ordering dependency", func(entry, _ map[string]any) { entry["ordering_dependencies"] = []any{"provision.node.foreign"} }},
		{"unexpected profile binding", func(entry, _ map[string]any) {
			entry["profile_bindings"] = []any{map[string]any{"binding_id": "foreign"}}
		}},
		{"absent backend specification", func(entry, _ map[string]any) { delete(object(at(entry, "payload")), "spec") }},
		{"unknown expected node", func(_, resource map[string]any) {
			object(at(resource, "payload", "spec"))["node"] = map[string]any{"type": "unknown"}
		}},
		{"unknown observed node", func(entry, _ map[string]any) {
			object(at(entry, "payload", "spec"))["node"] = map[string]any{"type": "unknown"}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := materializationInventoryState(t, owner, fixture)
			resource := object(state.execution.current.resources["provision.node.host"])
			entry := object(decodeRuleObject(t, string(controlJSON(t, resource))))
			requireNoError(t, state.execution.entryMatches(entry, resource, nil))
			test.mutate(entry, resource)
			if err := state.execution.entryMatches(entry, resource, nil); err == nil {
				t.Fatal("materialization accepted a foreign or incomplete resource")
			}
		})
	}
}

func TestMaterializationExecutionUsesExactNonNodePayloads(t *testing.T) {
	execution := materializationExecution{}
	resource := map[string]any{"domain": termOrchestration, "resource_type": "script", "payload": map[string]any{"kind": "static"}}
	entry := map[string]any{"domain": termOrchestration, "resource_type": "script", "payload": map[string]any{"kind": "static"}}
	requireNoError(t, execution.entryMatches(entry, resource, nil))
	object(entry["payload"])["kind"] = "different"
	if err := execution.entryMatches(entry, resource, nil); err == nil {
		t.Fatal("non-node payload changed after materialization")
	}
}

func TestMaterializationReplicaIndicesFollowNormalizedCount(t *testing.T) {
	for _, test := range []struct {
		name     string
		count    any
		indices  map[string]bool
		accepted bool
	}{
		{"zero count normalization", jsonZero, map[string]bool{termNull: true}, true},
		{"singleton missing index", jsonOne, map[string]bool{termNull: true}, true},
		{"complete replicas", json.Number("2"), map[string]bool{"0": true, "1": true}, true},
		{"missing replica", json.Number("2"), map[string]bool{"1": true}, false},
		{"invalid count", "two", map[string]bool{"0": true, "1": true}, false},
		{"index outside replica interval", json.Number("2"), map[string]bool{"1": true, "2": true}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			resource := map[string]any{"payload": map[string]any{"count": test.count}}
			if err := materializationIndices(resource, test.indices, 2); (err == nil) != test.accepted {
				t.Fatalf("replica admission = %v, accepted = %t", err, test.accepted)
			}
		})
	}
}
