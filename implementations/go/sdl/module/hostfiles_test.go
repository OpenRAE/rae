package module

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func useUnsupportedHost(t *testing.T) {
	t.Helper()
	supported := host
	host = unsupportedHost()
	t.Cleanup(func() { host = supported })
}

func expectUnsupported(t *testing.T, err error) {
	t.Helper()
	if category, ok := fault.CategoryOf(err); !ok || category != fault.Operational || !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("storage error = %v, want an unsupported operational fault", err)
	}
}

func TestUnsupportedHostRefusesStorageBeforeWriting(t *testing.T) {
	useUnsupportedHost(t)
	directory := t.TempDir()
	cache := filepath.Join(directory, "cache")
	policy := DefaultPolicy()
	policy.Registries = map[string]RegistryTrust{"registry.example": {}}
	registry, err := NewRegistry(cache, policy, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = registry.cacheRoot()
	expectUnsupported(t, err)
	// The host name cannot resolve, so registry traffic gives another error.
	_, err = registry.Resolve(t.Context(), "oci:registry.example/acme/module", "1.0.0", "")
	expectUnsupported(t, err)
	_, err = publishLayout(t.Context(), filepath.Join(directory, "layout"), "module", nil, "identity", defaultResourceLimits())
	expectUnsupported(t, err)
	if entries, err := os.ReadDir(directory); err != nil || len(entries) != 0 {
		t.Fatalf("refused storage left files: %v, %v", entries, err)
	}
}

func TestUnsupportedHostPrimitivesRefuse(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	held, err := lockFile(t.Context(), root, "lock")
	if err != nil {
		t.Fatal(err)
	}
	if err = held.Close(); err != nil {
		t.Fatal(err)
	}
	openNoFollow := host.openNoFollow
	useUnsupportedHost(t)
	_, err = lockFile(t.Context(), root, "new-lock")
	expectUnsupported(t, err)
	if _, err = root.Lstat("new-lock"); !os.IsNotExist(err) {
		t.Fatalf("refused lock created a file: %v", err)
	}
	// A host without a kernel lock gives no lock, even when it can open the file.
	host.openNoFollow = openNoFollow
	file, err := lockFile(t.Context(), root, "lock")
	expectUnsupported(t, err)
	if file != nil {
		t.Fatal("lock returned without a kernel lock")
	}
}
