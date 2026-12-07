package realization

import (
	"bytes"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestPreparedNodeSnapshotSanitizationRejectsInvalidBoundary(t *testing.T) {
	const address = "provision.node.server"
	base := evaluationTestSnapshot(t, map[string]any{})
	invalid := evaluationTestSnapshot(t, map[string]any{})
	requireNoError(t, invalid.SchemaVersion.UnmarshalJSON([]byte(`"runtime-snapshot/v2"`)))
	for _, row := range []struct {
		name      string
		addresses []string
		snapshot  binding.RuntimeSnapshotV1
	}{
		{"duplicate address", []string{address, address}, base},
		{"foreign domain", []string{"participant.node.server"}, base},
		{"invalid address", []string{"provision.node."}, base},
		{"invalid snapshot version", []string{address}, invalid},
		{"invalid mount", []string{address}, realizationCoverageRuntimeSnapshot(t, map[string]any{"mounts": []any{"invalid"}})},
		{"invalid capability lists", []string{address}, realizationCoverageRuntimeSnapshot(t, map[string]any{"linux_capabilities": []any{"invalid"}})},
	} {
		t.Run(row.name, func(t *testing.T) {
			original := requireJSON(t, row.snapshot)
			result, err := SanitizePreparedNodeSnapshot(row.addresses, row.snapshot)
			if err == nil || result.Entries.Present() {
				t.Fatal("invalid prepared snapshot produced a sanitized result")
			}
			if !bytes.Equal(requireJSON(t, row.snapshot), original) {
				t.Fatal("failed sanitization modified the input")
			}
		})
	}
}

func TestSnapshotSanitizationKeepsUnselectedEntriesAndRejectsBrokenReferences(t *testing.T) {
	const address = "provision.node.server"
	mounts := []any{map[string]any{"target": "/data", "source_kind": "bind", "source": "/data"}}
	component := map[string]any{"component_id": "app", "name": "Example", "package_ref": map[string]any{"manager": "apt", "name": "example"}}
	packageRow := map[string]any{"manager": "apt", "name": "example", "version": "1"}
	requirements := []Requirement{
		{Address: address, Kind: "node-type"},
		{Address: "provision.node.missing", Kind: "runtime-mounts"},
		{Address: address, Kind: "runtime-mounts"},
		{Address: address, Kind: "runtime-mounts"},
		{Address: address, Kind: "runtime-environment"},
	}
	valid := realizationCoverageRuntimeSnapshot(t, map[string]any{"mounts": mounts, "software_components": []any{component}, "packages": []any{packageRow}})
	original := requireJSON(t, valid)
	safe, err := SanitizeSnapshot(requirements, valid)
	requireNoError(t, err)
	if !safe.Entries.Present() || !bytes.Contains(requireJSON(t, safe), []byte(`"name":"example"`)) {
		t.Fatal("valid module dependency inventory disappeared")
	}
	if !bytes.Equal(requireJSON(t, valid), original) {
		t.Fatal("sanitization modified the input snapshot")
	}
	invalid := realizationCoverageRuntimeSnapshot(t, map[string]any{"mounts": mounts, "software_components": []any{component}})
	result, err := SanitizeSnapshot(requirements, invalid)
	if err == nil || result.Entries.Present() {
		t.Fatal("snapshot with unresolved software references was published")
	}
}

func TestSnapshotEquivalenceRequiresOwnedObjectValues(t *testing.T) {
	object, err := nativeValueFragment(map[string]any{"ready": true})
	requireNoError(t, err)
	scalar, err := nativeValueFragment("not a payload record")
	requireNoError(t, err)
	const address = "provision.node.server"
	if equivalent, err := Equivalent(nil, address, nil, object); err == nil || equivalent {
		t.Fatal("missing source handle was accepted")
	}
	if equivalent, err := Equivalent(nil, address, object, scalar); err != nil || equivalent {
		t.Fatalf("legacy scalar should require reconciliation, got %v %v", equivalent, err)
	}
}

func realizationCoverageRuntimeSnapshot(t *testing.T, runtime map[string]any) binding.RuntimeSnapshotV1 {
	t.Helper()
	payload := map[string]any{"spec": map[string]any{"node": map[string]any{"runtime": runtime}}}
	return evaluationTestSnapshot(t, payload)
}

func TestResolutionRefusesInvalidAuthorityWithoutPartialOutput(t *testing.T) {
	compiled := compileRealizationFixture(t, "name: example\nnodes: {server: {type: compute}}\n")
	valid := compiled.Authority[0]
	wrongConstraint, err := nativeValueFragment(map[string]any{"value": "literal"})
	requireNoError(t, err)
	for _, row := range []struct {
		name   string
		change func(*Authority)
	}{
		{"missing payload path", func(authority *Authority) { authority.PayloadPath = nil }},
		{"unsupported posture", func(authority *Authority) { authority.Posture = "unknown" }},
		{"wrong constraint kind", func(authority *Authority) { authority.Constraint = wrongConstraint }},
	} {
		t.Run(row.name, func(t *testing.T) {
			invalid := valid
			row.change(&invalid)
			result, err := Resolve(compiled.Requirements, []Authority{valid, invalid}, ResolveOptions{Manifest: fixtureManifest(t)})
			if err == nil || len(result.Requirements)+len(result.Authority)+len(result.Diagnostics) != 0 {
				t.Fatal("invalid authority yielded a partial realization")
			}
		})
	}
	manifest := fixtureManifest(t)
	manifest.Identity = binding.BackendManifestV2{}.Identity
	if result, err := Resolve(compiled.Requirements, compiled.Authority, ResolveOptions{Manifest: manifest}); err == nil || len(result.Requirements) != 0 {
		t.Fatal("unidentified backend yielded a realization")
	}
}
