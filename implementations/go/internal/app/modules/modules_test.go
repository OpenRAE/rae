package modules

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/sdl/module"
)

const (
	child = "name: shared\nversion: 1.2.3\nmodule:\n  id: acme/shared\n  version: 1.2.3\n  exports:\n    nodes: [vm]\n    infrastructure: [vm]\nnodes:\n  vm:\n    type: compute\n    os: linux\n    resources: {ram: 1 gib, cpu: 1}\ninfrastructure:\n  vm: 1\n"
	root  = "name: importing-root\nmodule:\n  id: acme/root\n  version: 1.0.0\nimports:\n  - source: local:child.yaml\n    namespace: child\n"
)

var testService = sync.OnceValues(New) //nolint:gochecknoglobals // One immutable parser per test binary.

func service(t *testing.T) *Service {
	t.Helper()
	s, err := testService()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func tree(entries map[string]string) fstest.MapFS {
	result := fstest.MapFS{}
	for name, content := range entries {
		result[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return result
}

func usage(err error) string {
	if refused, ok := errors.AsType[*UsageError](err); ok {
		return refused.Error()
	}
	return ""
}

// TestFormatReturnsCanonicalSourceAndAdvisories checks content and the
// positions of the migration advisories.
func TestFormatReturnsCanonicalSourceAndAdvisories(t *testing.T) {
	result, err := service(t).Format(t.Context(), Request{Files: tree(map[string]string{"s.yaml": "Name: example\r\n"}), Root: "s.yaml", Cache: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if string(result.Original) != "Name: example\n" || !bytes.Contains(result.Content, []byte("name: example")) || len(result.Advisories) == 0 {
		t.Fatalf("result = %q, %+v", result.Content, result.Advisories)
	}
	if first := result.Advisories[0]; first.Code == "" || first.Severity == "" || first.Line != 1 || first.Column != 1 {
		t.Fatalf("advisory = %+v", first)
	}
}

// TestResolveVerifyLifecycle covers the lockfile bytes, a fresh lockfile, a
// stale lockfile and an absent lockfile.
func TestResolveVerifyLifecycle(t *testing.T) {
	files := tree(map[string]string{"mod/root.yaml": root, "mod/child.yaml": child})
	request := Request{Files: files, Root: "mod/root.yaml", Cache: t.TempDir()}
	if reason := usage(service(t).Verify(t.Context(), request)); !strings.Contains(reason, "run `raes sdl resolve` first") {
		t.Fatalf("absent lockfile reason = %q", reason)
	}
	encoded, err := service(t).Resolve(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	var lock struct {
		SchemaVersion string           `json:"schema_version"`
		Imports       []map[string]any `json:"imports"`
	}
	if err = json.Unmarshal(encoded, &lock); err != nil || !bytes.HasSuffix(encoded, []byte("}\n")) || lock.SchemaVersion == "" || len(lock.Imports) != 1 || lock.Imports[0]["resolved_source"] != "child.yaml" {
		t.Fatalf("lockfile = %s, %v", encoded, err)
	}
	if !bytes.Contains(encoded, []byte("\n  \"imports\": [")) {
		t.Fatalf("lockfile is not indented with sorted keys: %s", encoded)
	}
	files["mod/"+module.LockfileName] = &fstest.MapFile{Data: encoded}
	if err = service(t).Verify(t.Context(), request); err != nil {
		t.Fatalf("fresh lockfile: %v", err)
	}
	files["mod/child.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(child, "cpu: 1", "cpu: 2", 1))}
	if reason := usage(service(t).Verify(t.Context(), request)); !strings.Contains(reason, "stale") {
		t.Fatalf("stale lockfile reason = %q", reason)
	}
	files["mod/"+module.LockfileName] = &fstest.MapFile{Data: []byte("not json")}
	if err = service(t).Verify(t.Context(), request); err == nil || usage(err) != "" {
		t.Fatalf("malformed lockfile error = %v", err)
	}
	if category, _ := fault.CategoryOf(&UsageError{}); category != fault.InvalidInput {
		t.Fatal("usage refusals are not invalid input")
	}
}

// TestVerifyValidatesTheRootAfterTheLockfile refuses a root that resolves but
// does not validate.
func TestVerifyValidatesTheRootAfterTheLockfile(t *testing.T) {
	files := tree(map[string]string{"s.yaml": "name: example\nnodes:\n  vm: {type: compute, features: {absent: admin}}\n"})
	request := Request{Files: files, Root: "s.yaml", Cache: t.TempDir()}
	encoded, err := service(t).Resolve(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	files[module.LockfileName] = &fstest.MapFile{Data: encoded}
	if err = service(t).Verify(t.Context(), request); err == nil || usage(err) != "" {
		t.Fatalf("invalid root error = %v", err)
	}
}

// TestPublishWritesAnImmutableLayout publishes a module, signed and unsigned.
func TestPublishWritesAnImmutableLayout(t *testing.T) {
	seed := sha256.Sum256([]byte("modules-test"))
	encoded, err := x509.MarshalPKCS8PrivateKey(ed25519.NewKeyFromSeed(seed[:]))
	if err != nil {
		t.Fatal(err)
	}
	key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded})
	for name, signing := range map[string]PublishRequest{"unsigned": {}, "signed": {Signer: "test-signer", Key: key}} {
		t.Run(name, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "dist")
			signing.Request = Request{Files: tree(map[string]string{"child.yaml": child}), Root: "child.yaml", Cache: t.TempDir()}
			signing.Output = output
			publication, err := service(t).Publish(t.Context(), signing)
			if err != nil {
				t.Fatal(err)
			}
			if publication.ModuleID != "acme/shared" || publication.SignerID != signing.Signer || !strings.HasPrefix(publication.LayoutDir, output) {
				t.Fatalf("publication = %+v", publication)
			}
			if _, err = os.Stat(filepath.Join(publication.LayoutDir, "index.json")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestOpenRegistryAppliesTheTrustPolicyAndCache covers the trust file, the
// user cache default and a registry without a user cache directory.
func TestOpenRegistryAppliesTheTrustPolicyAndCache(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	registry, err := OpenRegistry(tree(map[string]string{"s.yaml": "name: a\n"}), "s.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = registry.Close()
	// A file at the default cache path proves that the registry selects it.
	if err = os.MkdirAll(filepath.Join(cache, "raes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(cache, "raes", "module-cache"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenRegistry(tree(map[string]string{"s.yaml": "name: a\n"}), "s.yaml", ""); err == nil {
		t.Fatal("the registry did not select the user cache directory")
	}
	if _, err = OpenRegistry(tree(map[string]string{"dir/s.yaml": "name: a\n", "dir/" + trustFile: "registries: [" + "\n"}), "dir/s.yaml", t.TempDir()); err == nil {
		t.Fatal("a malformed trust policy was accepted")
	}
	unreadable := fstest.MapFS{"s.yaml": &fstest.MapFile{Data: []byte("name: a\n")}, trustFile: &fstest.MapFile{Mode: os.ModeDir}}
	if _, err = OpenRegistry(unreadable, "s.yaml", t.TempDir()); err == nil {
		t.Fatal("an unreadable trust policy was accepted")
	}
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	uncached, err := OpenRegistry(tree(map[string]string{"s.yaml": "name: a\n"}), "s.yaml", "")
	if err != nil {
		t.Fatalf("a registry without a user cache directory: %v", err)
	}
	_ = uncached.Close()
}

// TestFormatRefusesUnreadableAndNonUTF8Sources keeps both as usage refusals.
func TestFormatRefusesUnreadableAndNonUTF8Sources(t *testing.T) {
	files := tree(map[string]string{"bad.yaml": "\xff"})
	if reason := usage(mustFail(service(t).Format(t.Context(), Request{Files: files, Root: "bad.yaml", Cache: t.TempDir()}))); reason != "SDL source must be valid UTF-8" {
		t.Fatalf("non-UTF-8 reason = %q", reason)
	}
	if reason := usage(mustFail(service(t).Format(t.Context(), Request{Files: files, Root: "absent.yaml", Cache: t.TempDir()}))); reason != "SDL source is not readable" {
		t.Fatalf("absent reason = %q", reason)
	}
}

func mustFail(_ Formatted, err error) error { return err }

// TestWorkspaceMetadataReadsAreBounded refuses an oversized trust policy and
// reads at most one byte beyond the source limit.
func TestWorkspaceMetadataReadsAreBounded(t *testing.T) {
	limit := int(sourceLimit())
	files := tree(map[string]string{"s.yaml": "name: a\n", trustFile: strings.Repeat("#", limit+1), "exact": strings.Repeat("a", limit), "over": strings.Repeat("a", limit+5)})
	if _, err := OpenRegistry(files, "s.yaml", t.TempDir()); err == nil {
		t.Fatal("an oversized trust policy was accepted")
	} else if category, _ := fault.CategoryOf(err); category != fault.InvalidInput {
		t.Fatalf("oversized trust policy error = %v", err)
	}
	if raw, err := readSource(files, "exact"); err != nil || len(raw) != limit {
		t.Fatalf("readSource(exact) = %d bytes, %v", len(raw), err)
	}
	if raw, err := readSource(files, "over"); err != nil || len(raw) != limit+1 {
		t.Fatalf("readSource(over) = %d bytes, %v", len(raw), err)
	}
}

// TestFormatAppliesTheLimitAfterNewlineNormalization keeps the reference
// rule: the limit applies to the normalized text. A CRLF source larger than
// the limit formats when its normalized text fits. A source whose read
// prefix only fits after normalization is refused, not truncated.
func TestFormatAppliesTheLimitAfterNewlineNormalization(t *testing.T) {
	limit := int(sourceLimit())
	line := "#" + strings.Repeat("a", 997) + "\r\n"
	fits := "name: example\r\n" + strings.Repeat(line, limit/len(line)+1)
	if len(fits) <= limit || len(strings.ReplaceAll(fits, "\r\n", "\n")) > limit {
		t.Fatalf("fixture sizes: raw %d, normalized %d", len(fits), len(strings.ReplaceAll(fits, "\r\n", "\n")))
	}
	if _, err := service(t).Format(t.Context(), Request{Files: tree(map[string]string{"s.yaml": fits}), Root: "s.yaml", Cache: t.TempDir()}); err != nil {
		t.Fatalf("a source that fits after normalization was refused: %v", err)
	}
	oversized := "name: example\r\n" + strings.Repeat("#\r\n", limit)
	if _, err := service(t).Format(t.Context(), Request{Files: tree(map[string]string{"s.yaml": oversized}), Root: "s.yaml", Cache: t.TempDir()}); err == nil {
		t.Fatal("an oversized source was formatted")
	}
}

// TestCompleteRunesTrimsOnlyATruncatedSequence keeps the UTF-8 check exact
// for complete reads.
func TestCompleteRunesTrimsOnlyATruncatedSequence(t *testing.T) {
	euro := []byte("a€")
	for _, c := range []struct {
		raw       []byte
		truncated bool
		want      string
	}{
		{euro[:2], true, "a"},
		{euro[:3], true, "a"},
		{euro, true, "a€"},
		{euro[:2], false, string(euro[:2])},
		{[]byte("ab"), true, "ab"},
		{[]byte{0xff}, true, "\xff"},
		{nil, true, ""},
	} {
		if got := string(completeRunes(c.raw, c.truncated)); got != c.want {
			t.Errorf("completeRunes(%q, %v) = %q, want %q", c.raw, c.truncated, got, c.want)
		}
	}
}

// TestLocalCommandsNeedNoWritableCache formats, resolves, verifies and
// publishes local sources when the cache cannot be created.
func TestLocalCommandsNeedNoWritableCache(t *testing.T) {
	locked := t.TempDir()
	if err := os.Chmod(locked, 0o500); err != nil { //nolint:gosec // The test needs a directory that it cannot write.
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // Restores the test directory for its removal.
	cache := filepath.Join(locked, "cache")
	if err := os.Mkdir(cache, 0o700); err == nil {
		t.Skip("the test process can write to a read-only directory")
	}
	files := tree(map[string]string{"s.yaml": "name: example\n"})
	request := Request{Files: files, Root: "s.yaml", Cache: cache}
	if _, err := service(t).Format(t.Context(), request); err != nil {
		t.Fatalf("Format: %v", err)
	}
	encoded, err := service(t).Resolve(t.Context(), request)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	files[module.LockfileName] = &fstest.MapFile{Data: encoded}
	if err = service(t).Verify(t.Context(), request); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	publish := PublishRequest{Files: tree(map[string]string{"child.yaml": child}), Root: "child.yaml", Cache: cache, Output: filepath.Join(t.TempDir(), "dist")}
	if _, err = service(t).Publish(t.Context(), publish); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if _, err = os.Lstat(cache); !os.IsNotExist(err) {
		t.Fatalf("a local command created the cache: %v", err)
	}
}
