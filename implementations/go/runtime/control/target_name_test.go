package control

import (
	"context"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type namedTargetIdentity struct {
	startupIdentity

	target string
}

func (i namedTargetIdentity) TargetRef() string { return i.target }

type targetNameAuthority struct{}

func (targetNameAuthority) Authorize(_ context.Context, id Identity, _ string, target string) error {
	if id.TargetRef() != target {
		return fault.New(fault.Authorization, "target-denied", nil)
	}
	return nil
}

func TestRuntimeConfiguredTargetNameBindsAuthorityWithoutChangingManifest(t *testing.T) {
	var manifest binding.BackendManifestV2
	readMaterializationFixture(t, "../../../../contracts/fixtures/backend-manifest/backend-manifest-v2/valid/operation-supervision.json", &manifest)
	for _, configured := range []string{"", "independent-target"} {
		t.Run(configured, func(t *testing.T) {
			checkConfiguredTargetName(t, manifest, configured)
		})
	}
	if _, err := NewTargetWithOptions(manifest, supervisedTargetComponents(t), TargetOptions{Name: strings.Repeat("a", 257)}); err == nil {
		t.Fatal("configured name exceeded the existing reference bound")
	}
}

func checkConfiguredTargetName(t *testing.T, manifest binding.BackendManifestV2, configured string) {
	t.Helper()
	target, err := NewTargetWithOptions(manifest, supervisedTargetComponents(t), TargetOptions{Name: configured})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := manifest.Identity.Value()
	after, _ := target.Manifest().Identity.Value()
	backendName, _ := before.Name.Value()
	gotBackend, _ := after.Name.Value()
	if gotBackend != backendName {
		t.Fatal("configured name changed backend identity")
	}
	name := configured
	if name == "" {
		name = backendName
	}
	plane, err := New(target, Options{Store: store.NewMemory(), Authority: targetNameAuthority{}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := plane.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	actor := namedTargetIdentity{startupIdentity: "operator", target: "target:" + name}
	if _, err = plane.Snapshot(t.Context(), actor); err != nil {
		t.Fatal(err)
	}
	actor.target = "target:another-target"
	if _, err = plane.Snapshot(t.Context(), actor); err == nil {
		t.Fatal("another target's principal read the named scope")
	}
}
