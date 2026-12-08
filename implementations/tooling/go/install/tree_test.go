package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

// treeCase is one locked complete tree and its raw archive.
type treeCase struct {
	selection fakeSelection
	raw       []byte
	fetches   atomic.Int32
}

func treeArchive(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(compressed)
	for _, header := range []*tar.Header{
		{Name: "prover/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "prover/bin/prove", Typeflag: tar.TypeReg, Mode: 0o755, Size: 5},
		{Name: "prover/lib/data", Typeflag: tar.TypeReg, Mode: 0o644, Size: 4},
		{Name: "prover/current", Typeflag: tar.TypeSymlink, Linkname: "bin/prove"},
	} {
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		body := map[string]string{"prover/bin/prove": "prove", "prover/lib/data": "data"}[header.Name]
		if _, err := writer.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func newTreeCase(t *testing.T) *treeCase {
	t.Helper()
	raw := treeArchive(t)
	entries, err := archive.Tree(context.Background(), archive.TarGz, bytes.NewReader(raw), archive.Ceiling, nil)
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := archive.Describe(entries, archive.TarGz)
	if err != nil {
		t.Fatal(err)
	}
	tree := governance.LockedTree{Format: string(descriptor.Format), ManifestSHA256: descriptor.ManifestSHA256, FileCount: descriptor.Files,
		DirectoryCount: descriptor.Directories, SymlinkCount: descriptor.Symlinks, ExpandedBytes: descriptor.Bytes}
	return &treeCase{raw: raw, selection: fakeSelection{artifact: "prover", platform: "linux-x86_64", refs: []string{"artifact-integrity-v1"},
		raw:       []governance.LockedObject{{Path: "prover.tar.gz", SHA256: sum(raw), Size: int64(len(raw))}},
		installed: []governance.LockedObject{{Path: "prover/bin/prove", SHA256: sum([]byte("prove")), Size: 5, Executable: true}},
		tree:      &tree}}
}

func (c *treeCase) fetch(_ context.Context, path string) error {
	c.fetches.Add(1)
	return os.WriteFile(path, c.raw, 0o600)
}

func installTree(t *testing.T, root string, c *treeCase, legacy TreeLegacy) (string, error) {
	t.Helper()
	return Tree(context.Background(), root, c.selection, c.fetch, legacy)
}

func TestTreeInstallsVerifiesAndReuses(t *testing.T) {
	root := privateCheckout(t)
	c := newTreeCase(t)
	if _, err := RequireTree(t.Context(), root, c.selection); !errors.Is(err, errMissing) {
		t.Errorf("RequireTree(before) error = %v", err)
	}
	tree, err := installTree(t, root, c, TreeLegacy{})
	if err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(filepath.Join(tree, "prover", "current")); err != nil || target != "bin/prove" {
		t.Errorf("link = %q, %v", target, err)
	}
	if again, err := installTree(t, root, c, TreeLegacy{}); err != nil || again != tree || c.fetches.Load() != 1 {
		t.Errorf("warm tree = %s, %v with %d fetches", again, err, c.fetches.Load())
	}
	if required, err := RequireTree(t.Context(), root, c.selection); err != nil || required != tree {
		t.Errorf("RequireTree() = %s, %v", required, err)
	}
	data := filepath.Join(tree, "prover", "lib", "data")
	if err := os.Chmod(filepath.Dir(data), 0o700); err != nil { // #nosec G302 -- Fixture models a tampered installed directory.
		t.Fatal(err)
	}
	if err := os.Chmod(data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data, []byte("evil"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RequireTree(t.Context(), root, c.selection); !errors.Is(err, errCacheIntegrity) {
		t.Errorf("RequireTree(tampered) error = %v", err)
	}
	if _, err := installTree(t, root, c, TreeLegacy{}); !errors.Is(err, errCacheIntegrity) {
		t.Errorf("tampered tree error = %v", err)
	}
	if _, err := installTree(t, root, c, TreeLegacy{}); err != nil || c.fetches.Load() != 1 {
		t.Errorf("reinstall from the retained raw object = %v with %d fetches", err, c.fetches.Load())
	}
}

func TestTreeRawObjectAdmission(t *testing.T) {
	t.Run("tampered raw object", checkTamperedRawObject)
	t.Run("staged acquisition differs", func(t *testing.T) {
		root := privateCheckout(t)
		c := newTreeCase(t)
		c.raw = append([]byte(nil), c.raw...)
		c.raw[len(c.raw)-1] ^= 1
		if _, err := installTree(t, root, c, TreeLegacy{}); !errors.Is(err, errRawMismatch) {
			t.Errorf("staged mismatch error = %v", err)
		}
	})
	t.Run("legacy carrier", func(t *testing.T) {
		for name, valid := range map[string]bool{"valid": true, "invalid": false} {
			t.Run(name, func(t *testing.T) { checkLegacyCarrier(t, valid) })
		}
	})
	t.Run("legacy carrier is a directory", func(t *testing.T) {
		root := privateCheckout(t)
		c := newTreeCase(t)
		carrier := filepath.Join(root, "legacy")
		if err := os.Mkdir(carrier, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := installTree(t, root, c, TreeLegacy{RawCarrier: carrier}); !errors.Is(err, errLegacyIntegrity) {
			t.Errorf("legacy directory error = %v", err)
		}
	})
}

// checkTamperedRawObject refuses a retained raw object whose bytes changed.
func checkTamperedRawObject(t *testing.T) {
	root := privateCheckout(t)
	c := newTreeCase(t)
	tree, err := installTree(t, root, c, TreeLegacy{})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := planTree(installationRoot(root), c.selection)
	if err != nil {
		t.Fatal(err)
	}
	writable(filepath.Dir(tree))
	if removeErr := os.RemoveAll(filepath.Dir(tree)); removeErr != nil {
		t.Fatal(removeErr)
	}
	raw := filepath.Join(plan.rawParent, rawObjectName)
	if chmodErr := os.Chmod(raw, 0o600); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if writeErr := os.WriteFile(raw, bytes.Repeat([]byte{0}, len(c.raw)), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	if chmodErr := os.Chmod(raw, 0o400); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if _, installErr := installTree(t, root, c, TreeLegacy{}); !errors.Is(installErr, errRawIntegrity) {
		t.Errorf("tampered raw error = %v", installErr)
	}
}

// checkLegacyCarrier migrates a legacy carrier and derived tree; only a valid
// carrier is reused.
func checkLegacyCarrier(t *testing.T, valid bool) {
	t.Helper()
	root := privateCheckout(t)
	c := newTreeCase(t)
	carrier := filepath.Join(root, "legacy.tar.gz")
	content := c.raw
	if !valid {
		content = bytes.Repeat([]byte{1}, len(c.raw))
	}
	if err := os.WriteFile(carrier, content, 0o644); err != nil { // #nosec G306 -- Fixture models a shared legacy carrier that migration makes private.
		t.Fatal(err)
	}
	derived := filepath.Join(root, "legacy-tree")
	if err := os.Mkdir(derived, 0o755); err != nil { // #nosec G301 -- Fixture models a shared legacy derived tree that migration quarantines.
		t.Fatal(err)
	}
	_, err := installTree(t, root, c, TreeLegacy{RawCarrier: carrier, Derived: []string{derived}})
	if valid && (err != nil || c.fetches.Load() != 0) || !valid && !errors.Is(err, errLegacyIntegrity) {
		t.Errorf("legacy migration = %v with %d fetches", err, c.fetches.Load())
	}
	if present(carrier) || present(derived) {
		t.Error("legacy content stayed in place")
	}
}

func TestTreeSelectionMustBeBounded(t *testing.T) {
	base := newTreeCase(t).selection
	tests := map[string]func(*fakeSelection){
		"no tree": func(s *fakeSelection) { s.tree = nil },
		"zip":     func(s *fakeSelection) { tree := *s.tree; tree.Format = "zip"; s.tree = &tree },
		"members": func(s *fakeSelection) { tree := *s.tree; tree.FileCount = maxTreeMembers; s.tree = &tree },
		"bytes":   func(s *fakeSelection) { tree := *s.tree; tree.ExpandedBytes = maxTreeBytes + 1; s.tree = &tree },
		"digest":  func(s *fakeSelection) { tree := *s.tree; tree.ManifestSHA256 = "x"; s.tree = &tree },
		"raw size": func(s *fakeSelection) {
			s.raw = []governance.LockedObject{{Path: "p", SHA256: strings.Repeat("a", 64), Size: maxTreeRawBytes + 1}}
		},
		"no executable": func(s *fakeSelection) {
			s.installed = []governance.LockedObject{{Path: "p", SHA256: strings.Repeat("a", 64), Size: 1}}
		},
		"no policy refs": func(s *fakeSelection) { s.refs = nil },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			selection := base
			mutate(&selection)
			if _, err := planTree("/r", selection); !errors.Is(err, errInvalidSelect) {
				t.Errorf("planTree() error = %v", err)
			}
		})
	}
	selection := base
	selection.installed = []governance.LockedObject{{Path: "../p", SHA256: strings.Repeat("a", 64), Size: 1, Executable: true}}
	if _, err := planTree("/r", selection); !errors.Is(err, archive.ErrUnsafeMember) {
		t.Errorf("unsafe installed path error = %v", err)
	}
}

func TestTreeInstalledManifestMustBeInTheArchive(t *testing.T) {
	root := privateCheckout(t)
	c := newTreeCase(t)
	c.selection.installed = []governance.LockedObject{{Path: "prover/bin/prove", SHA256: sum([]byte("other")), Size: 5, Executable: true}}
	if _, err := installTree(t, root, c, TreeLegacy{}); !errors.Is(err, archive.ErrManifestMismatch) {
		t.Errorf("installed manifest error = %v", err)
	}
	c = newTreeCase(t)
	tree := *c.selection.tree
	tree.ManifestSHA256 = strings.Repeat("e", 64)
	c.selection.tree = &tree
	if _, err := installTree(t, privateCheckout(t), c, TreeLegacy{}); !errors.Is(err, archive.ErrManifestMismatch) {
		t.Errorf("manifest digest error = %v", err)
	}
}

func TestTreeInstallUsesExplicitSyncOutsideLinux(t *testing.T) {
	previous, previousSync := darwinHost, syncExecutable
	darwinHost, syncExecutable = true, "/bin/true"
	t.Cleanup(func() { darwinHost, syncExecutable = previous, previousSync })
	if _, err := installTree(t, privateCheckout(t), newTreeCase(t), TreeLegacy{}); err != nil {
		t.Errorf("explicit-sync install error = %v", err)
	}
}

func TestStaleStagingIsRemovedBeforeInstallation(t *testing.T) {
	root := privateCheckout(t)
	c := newTreeCase(t)
	plan, err := planTree(installationRoot(root), c.selection)
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Dir(plan.target)
	stale := filepath.Join(parent, ".stage-"+filepath.Base(plan.target)+"-old")
	if err := os.MkdirAll(filepath.Join(stale, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, ".stage-"+filepath.Base(plan.target)+"-file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(plan.rawParent, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plan.rawParent, ".stage-raw-old"), []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := installTree(t, root, c, TreeLegacy{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{stale, filepath.Join(plan.rawParent, ".stage-raw-old")} {
		if present(name) {
			t.Errorf("stale staging %s remains", name)
		}
	}
}
