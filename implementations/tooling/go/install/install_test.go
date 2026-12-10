package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"math"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/sys/unix"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

// fakeSelection supplies the locked fields an installation reads.
type fakeSelection struct {
	artifact, platform string
	refs               []string
	raw, installed     []governance.LockedObject
	tree               *governance.LockedTree
}

func (s fakeSelection) ArtifactID() string                   { return s.artifact }
func (s fakeSelection) PlatformID() string                   { return s.platform }
func (s fakeSelection) PolicyRefs() []string                 { return s.refs }
func (s fakeSelection) Raw() []governance.LockedObject       { return s.raw }
func (s fakeSelection) Installed() []governance.LockedObject { return s.installed }
func (s fakeSelection) Tree() (governance.LockedTree, bool) {
	if s.tree == nil {
		return governance.LockedTree{}, false
	}
	return *s.tree, true
}

func sum(data []byte) string {
	value := sha256.Sum256(data)
	return hex.EncodeToString(value[:])
}

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(compressed)
	for name, body := range files {
		if err := writer.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Size: int64(len(body)), Mode: 0o755}); err != nil {
			t.Fatal(err)
		}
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

// toolCase is one locked single-file tool and its carrier bytes.
type toolCase struct {
	selection fakeSelection
	carrier   []byte
	fetches   atomic.Int32
}

func newToolCase(t *testing.T) *toolCase {
	t.Helper()
	carrier := tarGz(t, map[string]string{"bin/tool": "tool", "README": "doc"})
	return &toolCase{selection: fakeSelection{
		artifact: "tool", platform: "linux-x86_64", refs: []string{"artifact-integrity-v1"},
		raw:       []governance.LockedObject{{Path: "tool.tar.gz", SHA256: sum(carrier), Size: int64(len(carrier))}},
		installed: []governance.LockedObject{{Path: "bin/tool", SHA256: sum([]byte("tool")), Size: 4, Executable: true}},
	}, carrier: carrier}
}

func (c *toolCase) fetch(context.Context) ([]byte, error) {
	c.fetches.Add(1)
	return c.carrier, nil
}

// privateCheckout returns a checkout root whose ancestors pass the guard.
func privateCheckout(t *testing.T) string {
	t.Helper()
	base := physicalTempDir(t)
	root := filepath.Join(base, "checkout")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { writable(base) })
	return root
}

// physicalTempDir resolves aliases in the test runner's temporary directory.
func physicalTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// writable restores owner write permission so the test directory can be removed.
func writable(root string) {
	_ = os.Chmod(root, 0o700) // #nosec G302 -- Cleanup restores owner access to this test's private temporary tree.
	tree, err := os.OpenRoot(root)
	if err != nil {
		return
	}
	defer func() { _ = tree.Close() }()
	_ = fs.WalkDir(tree.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type()&fs.ModeSymlink == 0 && name != "." {
			_ = tree.Chmod(name, 0o700)
		}
		return nil
	})
}

func install(t *testing.T, root string, c *toolCase) (string, error) {
	t.Helper()
	return Tool(context.Background(), root, c.selection, archive.TarGz, c.fetch, "")
}

func TestToolPathIdentityMatchesTheReference(t *testing.T) {
	selection := fakeSelection{artifact: "tool", platform: "linux-x86_64", refs: []string{"artifact-integrity-v1"},
		raw: []governance.LockedObject{{Path: "tool.tar.gz", SHA256: strings.Repeat("a", 64), Size: 10}},
		installed: []governance.LockedObject{{Path: "bin/tool", SHA256: strings.Repeat("b", 64), Size: 4, Executable: true},
			{Path: "doc/é.txt", SHA256: strings.Repeat("c", 64), Size: 3}}}
	got, err := toolTarget("/r", selection)
	// Recorded from Python's installation_tree_path.
	want := "/r/tool/linux-x86_64/" + strings.Repeat("a", 64) + "/install-v1/e8f4c29b11068a88a25f13b99daa21d4e997745ec648d8379b7b1bb092acab62/6c85a64245d08dc0c34891df8977ad96585587139fd366cd36d09de706565003"
	if err != nil || got != want {
		t.Errorf("toolTarget() = %s, %v; want %s", got, err, want)
	}
	tree := governance.LockedTree{Format: "tar.gz", ManifestSHA256: strings.Repeat("d", 64), FileCount: 1, DirectoryCount: 1, ExpandedBytes: 4}
	treeSelection := fakeSelection{artifact: "prover", platform: "linux-x86_64", refs: []string{"artifact-integrity-v1"},
		raw:       []governance.LockedObject{{Path: "p.tar.gz", SHA256: strings.Repeat("a", 64), Size: 10}},
		installed: []governance.LockedObject{{Path: "bin/p", SHA256: strings.Repeat("b", 64), Size: 4, Executable: true}}, tree: &tree}
	plan, err := planTree("/r", treeSelection)
	wantTree := "/r/prover/linux-x86_64/" + strings.Repeat("a", 64) + "/install-tree-v1/acab51dd1a1efc97fdfe1c6ca5517b59782584c4aa310d0f51494e79430a844e/" + strings.Repeat("d", 64)
	if err != nil || plan.target != wantTree {
		t.Errorf("planTree() = %s, %v; want %s", plan.target, err, wantTree)
	}
}

func TestToolSelectionMustBeClosed(t *testing.T) {
	base := newToolCase(t).selection
	tests := map[string]func(*fakeSelection){
		"two raw":      func(s *fakeSelection) { s.raw = append(s.raw, s.raw[0]) },
		"no installed": func(s *fakeSelection) { s.installed = nil },
		"two executables": func(s *fakeSelection) {
			s.installed = append(s.installed, governance.LockedObject{Path: "b", SHA256: s.installed[0].SHA256, Size: 1, Executable: true})
		},
		"duplicate path": func(s *fakeSelection) { s.installed = append(s.installed, s.installed[0]) },
		"no policy":      func(s *fakeSelection) { s.refs = nil },
		"empty policy":   func(s *fakeSelection) { s.refs = []string{""} },
		"digest":         func(s *fakeSelection) { s.raw[0].SHA256 = "AB" },
		"size":           func(s *fakeSelection) { s.raw[0].Size = maxToolBytes + 1 },
		"path":           func(s *fakeSelection) { s.installed[0].Path = "../tool" },
		"artifact":       func(s *fakeSelection) { s.artifact = "Tool" },
		"platform":       func(s *fakeSelection) { s.platform = "linux/x86" },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			selection := base
			selection.raw = append([]governance.LockedObject(nil), base.raw...)
			selection.installed = append([]governance.LockedObject(nil), base.installed...)
			mutate(&selection)
			if _, err := toolTarget("/r", selection); !errors.Is(err, errInvalidSelect) {
				t.Errorf("toolTarget() error = %v", err)
			}
		})
	}
}

func TestToolInstallsOnceAndReusesWarm(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	executable, err := install(t, root, c)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(executable) // #nosec G304 -- An installation in this test's private temporary checkout.
	if err != nil || string(data) != "tool" {
		t.Fatalf("installed executable = %q, %v", data, err)
	}
	for _, name := range []string{executable, filepath.Dir(executable), filepath.Dir(filepath.Dir(executable))} {
		info, statErr := os.Lstat(name)
		if statErr != nil || info.Mode().Perm() != 0o500 {
			t.Errorf("%s mode = %v, %v; want 0500", name, info.Mode(), statErr)
		}
	}
	again, err := install(t, root, c)
	if err != nil || again != executable || c.fetches.Load() != 1 {
		t.Errorf("warm reuse = %s, %v with %d fetches", again, err, c.fetches.Load())
	}
}

func TestToolRefusesWrongBytes(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	c.carrier = append([]byte(nil), c.carrier...)
	c.carrier[len(c.carrier)-1] ^= 1
	if _, err := install(t, root, c); !errors.Is(err, errRawMismatch) {
		t.Errorf("wrong raw bytes error = %v", err)
	}
	c = newToolCase(t)
	substituted := tarGz(t, map[string]string{"bin/tool": "evil"})
	c.carrier = substituted
	c.selection.raw[0] = governance.LockedObject{Path: "tool.tar.gz", SHA256: sum(substituted), Size: int64(len(substituted))}
	if _, err := install(t, root, c); !errors.Is(err, archive.ErrManifestMismatch) {
		t.Errorf("substituted content error = %v", err)
	}
	traversal := tarGz(t, map[string]string{"../bin/tool": "tool"})
	c.carrier = traversal
	c.selection.raw[0] = governance.LockedObject{Path: "tool.tar.gz", SHA256: sum(traversal), Size: int64(len(traversal))}
	if _, err := install(t, root, c); !errors.Is(err, archive.ErrUnsafeMember) {
		t.Errorf("traversal error = %v", err)
	}
	target, err := toolTarget(installationRoot(root), c.selection)
	if err != nil {
		t.Fatal(err)
	}
	if present(target) {
		t.Error("a refused carrier was published")
	}
}

func TestToolDirectCarrier(t *testing.T) {
	root := privateCheckout(t)
	binary := []byte("osv")
	selection := fakeSelection{artifact: "osv-scanner", platform: "linux-x86_64", refs: []string{"artifact-integrity-v1"},
		raw:       []governance.LockedObject{{Path: "osv-scanner_linux_amd64", SHA256: sum(binary), Size: 3}},
		installed: []governance.LockedObject{{Path: "osv-scanner", SHA256: sum(binary), Size: 3, Executable: true}}}
	executable, err := Tool(context.Background(), root, selection, archive.Direct, func(context.Context) ([]byte, error) { return binary, nil }, "")
	if err != nil || filepath.Base(executable) != "osv-scanner" {
		t.Errorf("Tool(direct) = %s, %v", executable, err)
	}
}

func TestToolFetchFailuresKeepTheirMeaning(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	refusal := errors.New("acquisition refused")
	if _, err := Tool(context.Background(), root, c.selection, archive.TarGz, func(context.Context) ([]byte, error) { return nil, refusal }, ""); !errors.Is(err, refusal) {
		t.Errorf("fetch refusal = %v", err)
	}
	full := &fs.PathError{Op: "write", Path: "x", Err: unix.ENOSPC}
	if _, err := Tool(context.Background(), root, c.selection, archive.TarGz, func(context.Context) ([]byte, error) { return nil, full }, ""); !errors.Is(err, errStorage) {
		t.Errorf("storage error = %v", err)
	}
	broken := &fs.PathError{Op: "read", Path: "x", Err: unix.EIO}
	if _, err := Tool(context.Background(), root, c.selection, archive.TarGz, func(context.Context) ([]byte, error) { return nil, broken }, ""); !errors.Is(err, errFilesystem) {
		t.Errorf("filesystem error = %v", err)
	}
}

func TestToolSealsBeforeRenameExceptOnAPFS(t *testing.T) {
	for _, apfs := range []bool{false, true} {
		t.Run(strconv.FormatBool(apfs), func(t *testing.T) {
			previous, previousCheckpoint := renameNeedsWritableSource, checkpoint
			renameNeedsWritableSource = apfs
			observed := []string{}
			checkpoint = func(name, path string) {
				info, err := os.Lstat(path)
				if err == nil && name == "staged-durable" {
					name += ":" + strconv.FormatUint(uint64(info.Mode().Perm()), 8)
				}
				observed = append(observed, name)
			}
			t.Cleanup(func() { renameNeedsWritableSource, checkpoint = previous, previousCheckpoint })
			if _, err := install(t, privateCheckout(t), newToolCase(t)); err != nil {
				t.Fatal(err)
			}
			want := []string{"staged-written", "staged-durable:500", "published", "parent-durable"}
			if apfs {
				want = []string{"staged-written", "staged-durable:700", "renamed-unsealed", "published", "parent-durable"}
			}
			if diff := cmp.Diff(want, observed); diff != "" {
				t.Errorf("checkpoints (-want +got):\n%s", diff)
			}
		})
	}
}

// interruptAfterRename publishes, then restores the unsealed APFS state.
func interruptAfterRename(t *testing.T, root string, c *toolCase) string {
	t.Helper()
	executable, err := install(t, root, c)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Dir(filepath.Dir(executable))
	if err := os.Chmod(target, 0o700); err != nil { // #nosec G302 -- Fixture models an APFS root renamed before its seal.
		t.Fatal(err)
	}
	return target
}

func TestInterruptedAPFSSealIsCompleted(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	target := interruptAfterRename(t, root, c)
	previous := renameNeedsWritableSource
	renameNeedsWritableSource = true
	t.Cleanup(func() { renameNeedsWritableSource = previous })
	if _, err := install(t, root, c); err != nil {
		t.Fatalf("APFS recovery error = %v", err)
	}
	if info, err := os.Lstat(target); err != nil || info.Mode().Perm() != 0o500 {
		t.Errorf("recovered root = %v, %v", info, err)
	}
	quarantined, _ := os.ReadDir(filepath.Join(installationRoot(root), "tool", ".quarantine"))
	if len(quarantined) != 0 {
		t.Errorf("APFS recovery quarantined %d objects", len(quarantined))
	}
	renameNeedsWritableSource = false
	root = privateCheckout(t)
	interruptAfterRename(t, root, c)
	if _, err := install(t, root, c); !errors.Is(err, errCacheIntegrity) {
		t.Errorf("non-APFS unsealed root error = %v", err)
	}
}

func TestTamperedCacheIsQuarantinedWithoutAcquisition(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	executable, err := install(t, root, c)
	if err != nil {
		t.Fatal(err)
	}
	if chmodErr := os.Chmod(executable, 0o700); chmodErr != nil { // #nosec G302 -- Fixture models a tampered installed executable.
		t.Fatal(chmodErr)
	}
	if writeErr := os.WriteFile(executable, []byte("evil"), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	if _, installErr := install(t, root, c); !errors.Is(installErr, errCacheIntegrity) {
		t.Fatalf("tampered cache error = %v", installErr)
	}
	if c.fetches.Load() != 1 {
		t.Errorf("fetches = %d, want 1", c.fetches.Load())
	}
	entries, err := os.ReadDir(filepath.Join(installationRoot(root), "tool", ".quarantine"))
	if err != nil || len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "cache-") {
		t.Fatalf("quarantine = %v, %v", entries, err)
	}
	if _, err := install(t, root, c); err != nil || c.fetches.Load() != 2 {
		t.Errorf("reinstall = %v with %d fetches", err, c.fetches.Load())
	}
}

func TestHardlinkedLeafIsQuarantined(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	executable, err := install(t, root, c)
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Link(executable, alias); err != nil {
		t.Skipf("hard links are not available: %v", err)
	}
	if _, err := install(t, root, c); !errors.Is(err, errCacheIntegrity) {
		t.Errorf("hard-linked leaf error = %v", err)
	}
	if !present(alias) {
		t.Error("the external alias was removed")
	}
}

func TestConcurrentObserverRevalidatesARepair(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	executable, err := install(t, root, c)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Dir(filepath.Dir(executable))
	locks := filepath.Join(installationRoot(root), "tool", ".locks")
	if err := os.Chmod(executable, 0o700); err != nil { // #nosec G302 -- Fixture models a tampered installed executable.
		t.Fatal(err)
	}
	held := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- withLock(filepath.Join(locks, "install-"+filepath.Base(target)+".lock"), time.Minute, func() error {
			close(held)
			<-release
			return os.Chmod(executable, 0o500) // #nosec G302 -- The repair restores the installed executable mode.
		})
	}()
	<-held
	result := make(chan error, 1)
	go func() {
		_, err := install(t, root, c)
		result <- err
	}()
	time.Sleep(200 * time.Millisecond)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Errorf("observer error = %v", err)
	}
	quarantined, _ := os.ReadDir(filepath.Join(installationRoot(root), "tool", ".quarantine"))
	if len(quarantined) != 0 {
		t.Errorf("observer quarantined a repaired tree")
	}
}

func TestLegacyCacheIsAlwaysQuarantined(t *testing.T) {
	for name, tc := range map[string]struct {
		content []byte
		mode    os.FileMode
		want    error
	}{
		"valid":          {[]byte("tool"), 0o755, nil},
		"invalid":        {[]byte("evil"), 0o755, errLegacyIntegrity},
		"world writable": {[]byte("tool"), 0o757, errLegacyIntegrity},
		"not executable": {[]byte("tool"), 0o644, errLegacyIntegrity},
	} {
		t.Run(name, func(t *testing.T) {
			root := privateCheckout(t)
			c := newToolCase(t)
			legacy := writeLegacyCache(t, root, tc.content, tc.mode)
			_, err := Tool(context.Background(), root, c.selection, archive.TarGz, c.fetch, legacy)
			if !errors.Is(err, tc.want) && (tc.want != nil || err != nil) {
				t.Fatalf("Tool(legacy) error = %v, want %v", err, tc.want)
			}
			if tc.want == nil && c.fetches.Load() != 0 {
				t.Errorf("valid legacy migration fetched %d times", c.fetches.Load())
			}
			checkLegacyQuarantined(t, root, legacy)
		})
	}
}

// writeLegacyCache writes a version-keyed legacy cache file with a mode.
func writeLegacyCache(t *testing.T, root string, content []byte, mode os.FileMode) string {
	t.Helper()
	legacy := filepath.Join(root, ".cache", "raes-sdl", "tooling", "tool", "1.0", "tool")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(legacy, mode); err != nil {
		t.Fatal(err)
	}
	return legacy
}

// checkLegacyQuarantined requires that the legacy cache moved into one
// non-executable quarantine entry.
func checkLegacyQuarantined(t *testing.T, root, legacy string) {
	t.Helper()
	if present(legacy) {
		t.Error("the legacy cache stayed in place")
	}
	entries, err := os.ReadDir(filepath.Join(installationRoot(root), "tool", ".quarantine"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("quarantine entries = %d, %v", len(entries), err)
	}
	moved := filepath.Join(installationRoot(root), "tool", ".quarantine", entries[0].Name(), "tool")
	if info, statErr := os.Lstat(moved); statErr != nil || info.Mode().Perm()&0o111 != 0 {
		t.Errorf("quarantined legacy cache = %v, %v; want non-executable", info, statErr)
	}
}

func TestPrivateRootGuard(t *testing.T) {
	c := newToolCase(t)
	t.Run("open install root", func(t *testing.T) { checkOpenInstallRoot(t, c) })
	t.Run("world writable ancestor", func(t *testing.T) { checkWritableAncestor(t, c) })
	t.Run("symlinked install root", func(t *testing.T) { checkSymlinkedInstallRoot(t, c) })
}

func TestPrivateCheckoutResolvesTemporaryDirectoryAlias(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "temporary")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(target, alias); err != nil {
		t.Fatal(err)
	}
	t.Run("aliased TMPDIR", func(t *testing.T) {
		t.Setenv("TMPDIR", alias)
		checkout := privateCheckout(t)
		if err := RequirePrivateDirectory(t.Context(), checkout); err != nil {
			t.Fatalf("fixture checkout %q failed the unchanged guard: %v", checkout, err)
		}
		relative, err := filepath.Rel(target, checkout)
		if err != nil || !filepath.IsLocal(relative) {
			t.Fatalf("fixture checkout is outside the physical temporary directory: %q, %v", checkout, err)
		}
		if err := RequirePrivateDirectory(t.Context(), filepath.Join(alias, relative)); !errors.Is(err, errUnsafeRoot) {
			t.Fatalf("the guard accepted the symlink alias: %v", err)
		}
	})
}

// checkOpenInstallRoot refuses an installation root that others can write.
func checkOpenInstallRoot(t *testing.T, c *toolCase) {
	t.Helper()
	root := privateCheckout(t)
	installRoot := installationRoot(root)
	if err := os.MkdirAll(installRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(installRoot, 0o777); err != nil { // #nosec G302 -- Fixture models an unsafe open installation root.
		t.Fatal(err)
	}
	if _, err := install(t, root, c); !errors.Is(err, errUnsafeRoot) {
		t.Errorf("open root error = %v", err)
	}
}

// checkWritableAncestor refuses a world-writable ancestor unless it is sticky.
func checkWritableAncestor(t *testing.T, c *toolCase) {
	t.Helper()
	base := physicalTempDir(t)
	t.Cleanup(func() { writable(base) })
	parent := filepath.Join(base, "shared")
	root := filepath.Join(parent, "checkout")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0o777); err != nil { // #nosec G302 -- Fixture models an unsafe world-writable ancestor.
		t.Fatal(err)
	}
	if _, err := install(t, root, c); !errors.Is(err, errUnsafeRoot) {
		t.Errorf("writable ancestor error = %v", err)
	}
	if err := os.Chmod(parent, 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	if _, err := install(t, root, c); err != nil {
		t.Errorf("sticky ancestor error = %v", err)
	}
}

// checkSymlinkedInstallRoot refuses an installation root reached by a link.
func checkSymlinkedInstallRoot(t *testing.T, c *toolCase) {
	t.Helper()
	root := privateCheckout(t)
	elsewhere := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".cache", "raes-sdl"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(root, ".cache", "raes-sdl", "tooling")); err != nil {
		t.Fatal(err)
	}
	if _, err := install(t, root, c); !errors.Is(err, errUnsafeRoot) {
		t.Errorf("symlinked root error = %v", err)
	}
}

// writeAccounts installs a fake account database client. An empty group
// answer exits 2, as getent does for an unknown key.
func writeAccounts(t *testing.T, group, passwd string) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"group": group, "passwd": passwd} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script := "#!/bin/sh\nfile=\"" + dir + "/$1\"\nif [ ! -s \"$file\" ]; then exit 2; fi\ncat \"$file\"\n"
	client := filepath.Join(dir, "getent")
	if err := os.WriteFile(client, []byte(script), 0o700); err != nil { // #nosec G306 -- The fake client must be executable.
		t.Fatal(err)
	}
	previous := getentExecutable
	getentExecutable = client
	t.Cleanup(func() { getentExecutable = previous })
}

func TestGroupWritableRootDependsOnTheGroupMembers(t *testing.T) {
	current, err := currentUserName()
	if err != nil {
		t.Skip(err)
	}
	gid := os.Getgid()
	group := strconv.Itoa(gid)
	for name, tc := range map[string]struct {
		group, passwd string
		admitted      bool
	}{
		"only me":            {"me:x:" + group + ":\n", current + ":x:1:" + group + ":::\n", true},
		"explicit member":    {"me:x:" + group + ":other\n", current + ":x:1:" + group + ":::\n", false},
		"primary member":     {"me:x:" + group + ":\n", current + ":x:1:" + group + ":::\nother:x:2:" + group + ":::\n", false},
		"group lookup fail":  {"", current + ":x:1:" + group + ":::\n", false},
		"passwd lookup fail": {"me:x:" + group + ":\n", "", false},
	} {
		t.Run(name, func(t *testing.T) { checkGroupWritableRoot(t, tc.group, tc.passwd, tc.admitted) })
	}
	previous := getentExecutable
	getentExecutable = filepath.Join(t.TempDir(), "absent")
	defer func() { getentExecutable = previous }()
	if gid < 0 || gid > math.MaxUint32 {
		t.Fatalf("group id %d is outside the uint32 range", gid)
	} else if !groupHasOtherPrincipal(t.Context(), uint32(gid)) {
		t.Error("a host without the account database client was treated as private")
	}
}

// checkGroupWritableRoot installs below a group-writable directory with the
// given account files.
func checkGroupWritableRoot(t *testing.T, group, passwd string, admitted bool) {
	t.Helper()
	writeAccounts(t, group, passwd)
	root := privateCheckout(t)
	installRoot := installationRoot(root)
	if err := os.MkdirAll(installRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, ".cache"), 0o770); err != nil { // #nosec G302 -- Fixture models a group-writable ancestor.
		t.Fatal(err)
	}
	_, err := install(t, root, newToolCase(t))
	if admitted && err != nil || !admitted && !errors.Is(err, errUnsafeRoot) {
		t.Errorf("Tool() error = %v, admitted = %v", err, admitted)
	}
}

func TestLocks(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "x.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil { // #nosec G306 -- Fixture models an open lock file that withLock must refuse.
		t.Fatal(err)
	}
	if err := withLock(lock, time.Second, func() error { return nil }); !errors.Is(err, errUnsafeLock) {
		t.Errorf("open lock file error = %v", err)
	}
	if err := os.Chmod(lock, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := withLock(lock, time.Second, func() error { return nil }); err != nil {
		t.Errorf("private lock error = %v", err)
	}
	link := filepath.Join(dir, "link.lock")
	if err := os.Symlink(lock, link); err != nil {
		t.Fatal(err)
	}
	if err := withLock(link, time.Second, func() error { return nil }); !errors.Is(err, errUnsafeLock) {
		t.Errorf("symlinked lock error = %v", err)
	}
}

func currentUserName() (string, error) {
	current, err := user.Current()
	if err != nil {
		return "", err
	}
	return current.Username, nil
}

func TestLockTimeout(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "x.lock")
	release := make(chan struct{})
	held := make(chan struct{})
	go func() {
		_ = withLock(lock, time.Second, func() error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	defer close(release)
	if err := withLock(lock, 100*time.Millisecond, func() error { return nil }); !errors.Is(err, errLockTimeout) {
		t.Errorf("lock timeout error = %v", err)
	}
}

func TestDarwinDirectorySyncUsesTheSystemCommand(t *testing.T) {
	previous, previousSync := darwinHost, syncExecutable
	darwinHost = true
	t.Cleanup(func() { darwinHost, syncExecutable = previous, previousSync })
	syncExecutable = "/bin/true"
	if err := fsyncDirectory(t.Context(), "/nonexistent"); err != nil {
		t.Errorf("sync error = %v", err)
	}
	syncExecutable = "/bin/false"
	if err := fsyncDirectory(t.Context(), "/nonexistent"); !errors.Is(err, unix.EIO) {
		t.Errorf("failed sync error = %v", err)
	}
	darwinHost = false
	if err := fsyncDirectory(t.Context(), filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a missing directory synchronized")
	}
}

func TestLegacyCacheNeedsASingleInstalledFile(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	c.selection.installed = append(c.selection.installed, governance.LockedObject{Path: "doc/README", SHA256: sum([]byte("doc")), Size: 3})
	legacy := writeLegacyCache(t, root, []byte("tool"), 0o600)
	if _, err := Tool(context.Background(), root, c.selection, archive.TarGz, c.fetch, legacy); !errors.Is(err, errLegacyIntegrity) {
		t.Errorf("multi-file legacy error = %v", err)
	}
	absent := filepath.Join(root, ".cache", "raes-sdl", "tooling", "tool", "1.0", "absent")
	single := newToolCase(t)
	if _, err := Tool(context.Background(), root, single.selection, archive.TarGz, single.fetch, absent); err != nil {
		t.Errorf("absent legacy cache error = %v", err)
	}
}

func TestStaleToolStagingIsRemoved(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	target, targetErr := toolTarget(installationRoot(root), c.selection)
	if targetErr != nil {
		t.Fatal(targetErr)
	}
	if err := os.MkdirAll(filepath.Join(filepath.Dir(target), ".stage-"+filepath.Base(target)+"-old", "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(filepath.Dir(target), ".stage-"+filepath.Base(target)+"-link")); err != nil {
		t.Fatal(err)
	}
	if _, err := install(t, root, c); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil || len(entries) != 1 {
		t.Errorf("target parent = %v, %v; want only the installation", entries, err)
	}
}

// failSync makes every directory sync fail through the macOS sync seam.
func failSync(t *testing.T) {
	t.Helper()
	previous, previousSync := darwinHost, syncExecutable
	darwinHost, syncExecutable = true, "/bin/false"
	t.Cleanup(func() { darwinHost, syncExecutable = previous, previousSync })
}

func TestReuseReportsAFailedSync(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	if _, err := install(t, root, c); err != nil {
		t.Fatal(err)
	}
	failSync(t)
	if _, err := install(t, root, c); !errors.Is(err, errFilesystem) {
		t.Errorf("warm reuse with a failed sync error = %v, want %v", err, errFilesystem)
	}
}

func TestInterruptedAPFSSealReportsAFailedSync(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	interruptAfterRename(t, root, c)
	previous := renameNeedsWritableSource
	renameNeedsWritableSource = true
	t.Cleanup(func() { renameNeedsWritableSource = previous })
	failSync(t)
	if _, err := install(t, root, c); !errors.Is(err, errFilesystem) {
		t.Errorf("APFS recovery with a failed sync error = %v, want %v", err, errFilesystem)
	}
}

func TestLegacyCarrierMustStayInTheToolingCache(t *testing.T) {
	root := privateCheckout(t)
	c := newToolCase(t)
	outside := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, legacy := range map[string]string{
		"outside the checkout": outside,
		"a traversing version": root + "/.cache/raes-sdl/tooling/tool/1/../../../../../src/tool",
		"the cache root":       filepath.Join(root, ".cache", "raes-sdl", "tooling"),
		"the installations":    filepath.Join(installationRoot(root), "tool"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Tool(t.Context(), root, c.selection, archive.TarGz, c.fetch, legacy); !errors.Is(err, errLegacyIntegrity) {
				t.Errorf("Tool() error = %v, want %v", err, errLegacyIntegrity)
			}
		})
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "keep" { // #nosec G304 -- Test-owned path.
		t.Errorf("outside file = %q, %v; want it untouched", data, err)
	}
}
