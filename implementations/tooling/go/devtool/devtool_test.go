package devtool

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const checkout = "../../../.."

// authorities returns the reviewed authority files that a fixture copies. The
// lock file is first.
func authorities() []string {
	return []string{
		"implementations/tooling/artifacts.lock.json",
		"implementations/tooling/admission-policy.json",
		"implementations/tooling/profiles/development-profiles.json",
		"implementations/tooling/schemas/artifact-lock.schema.json",
		"implementations/tooling/schemas/admission-policy.schema.json",
		"implementations/tooling/schemas/profiles.schema.json",
		"implementations/tooling/schemas/selector-bindings.schema.json",
		"implementations/tooling/selector-bindings.json",
	}
}

func digest(data []byte) string {
	value := sha256.Sum256(data)
	return hex.EncodeToString(value[:])
}

func gitleaksArchive(t *testing.T, body string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(compressed)
	if err := writer.WriteHeader(&tar.Header{Name: "gitleaks", Typeflag: tar.TypeReg, Size: int64(len(body)), Mode: 0o755}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// toolRepository copies the reviewed authorities and rebinds the Linux
// x86-64 gitleaks entry to a synthetic carrier.
func toolRepository(t *testing.T, carrier []byte, binary string, change func(map[string]any)) string {
	t.Helper()
	return reboundRepository(t, "gitleaks", func(entry map[string]any) {
		platform := asMap(t, entry["platform"])
		platform["raw_manifest"] = []any{map[string]any{"path": "gitleaks.tar.gz", "sha256": digest(carrier), "size": len(carrier)}}
		platform["installed_manifest"] = []any{map[string]any{"path": "gitleaks", "sha256": digest([]byte(binary)), "size": len(binary), "executable": true}}
		if change != nil {
			change(entry)
		}
	})
}

// reboundRepository copies the reviewed authorities and changes the Linux
// x86-64 entry of one artifact.
func reboundRepository(t *testing.T, artifactID string, change func(map[string]any)) string {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	t.Cleanup(func() { restoreOwnerAccess(base) })
	copyAuthorities(t, root)
	lockPath := filepath.Join(root, authorities()[0])
	data, err := os.ReadFile(lockPath) // #nosec G304 -- The lock copy in this test's private temporary repository.
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var lock map[string]any
	if decodeErr := decoder.Decode(&lock); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	for _, value := range asSlice(t, lock["artifacts"]) {
		artifact := asMap(t, value)
		if artifact["artifact_id"] != artifactID {
			continue
		}
		for _, platformValue := range asSlice(t, artifact["platforms"]) {
			platform := asMap(t, platformValue)
			if platform["platform_id"] != "linux-x86_64" {
				continue
			}
			change(map[string]any{"artifact": artifact, "platform": platform})
		}
	}
	encoded, err := json.Marshal(lock)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

// restoreOwnerAccess restores owner access so the test directory can be
// removed.
func restoreOwnerAccess(base string) {
	tree, err := os.OpenRoot(base)
	if err != nil {
		return
	}
	defer func() { _ = tree.Close() }()
	_ = fs.WalkDir(tree.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type()&fs.ModeSymlink == 0 {
			_ = tree.Chmod(name, 0o700)
		}
		return nil
	})
}

// copyAuthorities copies the reviewed authorities below root.
func copyAuthorities(t *testing.T, root string) {
	t.Helper()
	for _, name := range authorities() {
		data, err := os.ReadFile(filepath.Join(checkout, name)) // #nosec G304 -- A fixed reviewed authority file of this checkout.
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), data, 0o600); err != nil { // #nosec G703 -- A fixed authority path below this test's private temporary repository.
			t.Fatal(err)
		}
	}
}

// asMap returns a decoded JSON object.
func asMap(t *testing.T, value any) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("decoded value %T is not an object", value)
	}
	return object
}

// asSlice returns a decoded JSON array.
func asSlice(t *testing.T, value any) []any {
	t.Helper()
	array, ok := value.([]any)
	if !ok {
		t.Fatalf("decoded value %T is not an array", value)
	}
	return array
}

func useLinux(t *testing.T) {
	t.Helper()
	previous := hostPlatform
	hostPlatform = func() (string, error) { return "linux-x86_64", nil }
	t.Cleanup(func() { hostPlatform = previous })
}

func TestEnsureInstallsFromAnExplicitLocalInput(t *testing.T) {
	useLinux(t)
	carrier := gitleaksArchive(t, "#!/bin/sh\necho gitleaks\n")
	root := toolRepository(t, carrier, "#!/bin/sh\necho gitleaks\n", nil)
	local := filepath.Join(t.TempDir(), "gitleaks.tar.gz")
	if err := os.WriteFile(local, carrier, 0o600); err != nil {
		t.Fatal(err)
	}
	executable, err := Ensure(context.Background(), root, "gitleaks", local)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(executable) != "gitleaks" || !strings.HasPrefix(executable, root) {
		t.Errorf("executable = %s", executable)
	}
	if again, err := Ensure(context.Background(), root, "gitleaks", filepath.Join(t.TempDir(), "absent")); err != nil || again != executable {
		t.Errorf("warm reuse = %s, %v", again, err)
	}
}

// TestEnsureInstallsTheAnalysisSolver installs the executable and the license
// notice that the solver entry locks.
func TestEnsureInstallsTheAnalysisSolver(t *testing.T) {
	useLinux(t)
	files := map[string]string{"z3/bin/z3": "#!/bin/sh\necho z3\n", "z3/LICENSE.txt": "notice"}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	installed := []any{}
	for _, name := range []string{"z3/bin/z3", "z3/LICENSE.txt"} {
		member, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := member.Write([]byte(files[name])); err != nil {
			t.Fatal(err)
		}
		installed = append(installed, map[string]any{"path": name, "sha256": digest([]byte(files[name])), "size": len(files[name]), "executable": name == "z3/bin/z3"})
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	root := reboundRepository(t, "z3-analysis", func(entry map[string]any) {
		platform := asMap(t, entry["platform"])
		platform["raw_manifest"] = []any{map[string]any{"path": "z3.zip", "sha256": digest(buffer.Bytes()), "size": buffer.Len()}}
		platform["installed_manifest"] = installed
	})
	local := filepath.Join(t.TempDir(), "z3.zip")
	if err := os.WriteFile(local, buffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	executable, err := Ensure(context.Background(), root, "z3-analysis", local)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(executable) != "z3" || !strings.HasPrefix(executable, root) {
		t.Errorf("executable = %s", executable)
	}
	if err := os.WriteFile(local, append(buffer.Bytes(), 0), 0o600); err != nil { // #nosec G703 -- The local input in this test's private temporary directory.
		t.Fatal(err)
	}
	if _, err := Ensure(context.Background(), reboundRepository(t, "z3-analysis", func(map[string]any) {}), "z3-analysis", local); err == nil || !strings.Contains(err.Error(), "local input failed locked identity validation") {
		t.Errorf("foreign solver archive error = %v", err)
	}
}

func TestEnsureRefusals(t *testing.T) {
	useLinux(t)
	carrier := gitleaksArchive(t, "tool")
	if _, err := Ensure(context.Background(), t.TempDir(), "unknown", ""); err == nil || !strings.Contains(err.Error(), "selection rejected") {
		t.Errorf("unknown tool error = %v", err)
	}
	root := toolRepository(t, carrier, "tool", nil)
	wrong := filepath.Join(t.TempDir(), "wrong.tar.gz")
	if err := os.WriteFile(wrong, gitleaksArchive(t, "evil"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Ensure(context.Background(), root, "gitleaks", wrong); err == nil || err.Error() != "gitleaks local input failed locked identity validation" {
		t.Errorf("wrong local input error = %v", err)
	}
	mirrored := toolRepository(t, carrier, "tool", func(m map[string]any) {
		platform := asMap(t, m["platform"])
		platform["source_urls"] = append(asSlice(t, platform["source_urls"]), "https://example.invalid/mirror.tar.gz")
		source := asMap(t, asMap(t, m["artifact"])["source"])
		source["locator_refs"] = append(asSlice(t, source["locator_refs"]), "official-go-release")
	})
	if _, err := Ensure(context.Background(), mirrored, "gitleaks", wrong); err == nil || err.Error() != "gitleaks lock selection must contain one source, raw asset, and installed binary" {
		t.Errorf("two-source selection error = %v", err)
	}
	previous := hostPlatform
	hostPlatform = func() (string, error) {
		return "", policyError("development artifact policy does not support this host platform")
	}
	defer func() { hostPlatform = previous }()
	if _, err := Ensure(context.Background(), root, "gitleaks", ""); err == nil || !strings.Contains(err.Error(), "does not support this host platform") {
		t.Errorf("unsupported host error = %v", err)
	}
}

func TestHostPlatformNamesThisHost(t *testing.T) {
	platform, err := hostPlatform()
	if err != nil {
		t.Skip(err)
	}
	if platform != "linux-x86_64" && platform != "linux-arm64" && platform != "macos-arm64" && platform != "macos-x86_64" {
		t.Errorf("hostPlatform() = %s", platform)
	}
	if len(Tools()) != len(carriers) {
		t.Error("the tool list differs from the carrier registry")
	}
}

func TestOSVOutcomes(t *testing.T) {
	for code, want := range map[int]OSVOutcome{0: OSVClean, 1: OSVFindings, 2: OSVError, 127: OSVError} {
		if got := ClassifyOSV(code); got != want {
			t.Errorf("ClassifyOSV(%d) = %s, want %s", code, got, want)
		}
	}
	dir := t.TempDir()
	scanner := filepath.Join(dir, "osv-scanner")
	if err := os.WriteFile(scanner, []byte("#!/bin/sh\necho '{\"results\":[]}'\nexit \"$EXIT_CODE\"\n"), 0o700); err != nil { // #nosec G306 -- The fake scanner must be executable; only the owner has access.
		t.Fatal(err)
	}
	for _, code := range []string{"0", "1", "128"} {
		t.Setenv("EXIT_CODE", code)
		report := filepath.Join(dir, "reports", code+".json")
		got, err := ScanOSV(context.Background(), scanner, "go.mod", report)
		if err != nil || got != map[string]int{"0": 0, "1": 1, "128": 128}[code] {
			t.Errorf("ScanOSV(exit %s) = %d, %v", code, got, err)
		}
		if data, err := os.ReadFile(report); err != nil || !strings.Contains(string(data), "results") { // #nosec G304 -- A report in this test's private temporary directory.
			t.Errorf("report = %q, %v", data, err)
		}
	}
	if _, err := ScanOSV(context.Background(), filepath.Join(dir, "absent"), "go.mod", filepath.Join(dir, "r.json")); err == nil {
		t.Error("a missing scanner ran")
	}
	if _, err := ScanOSV(context.Background(), scanner, "go.mod", filepath.Join(scanner, "r.json")); !errors.Is(err, policyError("osv-scanner report could not be written")) {
		t.Errorf("unwritable report error = %v", err)
	}
}
