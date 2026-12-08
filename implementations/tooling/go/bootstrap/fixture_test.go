package bootstrap

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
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

type tarEntry struct {
	name, body, link string
	typeflag         byte
	mode             int64
}

func tarGz(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(compressed)
	for _, entry := range entries {
		header := entry.header()
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == tar.TypeReg {
			if _, err := writer.Write([]byte(entry.body)); err != nil {
				t.Fatal(err)
			}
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

// header returns the tar header of an entry. A zero type is a regular file
// and a zero mode is 0755.
func (e tarEntry) header() *tar.Header {
	typeflag := e.typeflag
	if typeflag == 0 {
		typeflag = tar.TypeReg
	}
	mode := e.mode
	if mode == 0 {
		mode = 0o755
	}
	header := &tar.Header{Name: e.name, Typeflag: typeflag, Mode: mode, Linkname: e.link}
	if typeflag == tar.TypeReg {
		header.Size = int64(len(e.body))
	}
	return header
}

// rebind replaces one locked platform's raw object, and optionally its
// installed manifest, with a synthetic object.
type rebind struct {
	artifact, platform string
	raw                []byte
	installed          map[string]string
	change             func(artifact, platform map[string]any)
}

// fixtureRepository copies the reviewed authorities and applies rebinds.
func fixtureRepository(t *testing.T, rebinds ...rebind) string {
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
	for _, change := range rebinds {
		applyRebind(t, lock, change)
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

func applyRebind(t *testing.T, lock map[string]any, change rebind) {
	t.Helper()
	for _, value := range asSlice(t, lock["artifacts"]) {
		artifact := asMap(t, value)
		if artifact["artifact_id"] != change.artifact {
			continue
		}
		for _, platformValue := range asSlice(t, artifact["platforms"]) {
			platform := asMap(t, platformValue)
			if platform["platform_id"] != change.platform {
				continue
			}
			rebindPlatform(t, artifact, platform, change)
			return
		}
	}
	t.Fatalf("missing fixture artifact %s on %s", change.artifact, change.platform)
}

// rebindPlatform applies one rebind to its locked platform entry.
func rebindPlatform(t *testing.T, artifact, platform map[string]any, change rebind) {
	t.Helper()
	raws := asSlice(t, platform["raw_manifest"])
	if len(raws) == 0 {
		t.Fatalf("fixture platform %s has no raw object", change.platform)
	}
	raw := asMap(t, raws[0])
	if change.raw != nil {
		raw["sha256"], raw["size"] = digest(change.raw), len(change.raw)
	}
	if change.installed != nil {
		entries := []any{}
		executable := true
		for name, body := range change.installed {
			entries = append(entries, map[string]any{"path": name, "sha256": digest([]byte(body)), "size": len(body), "executable": executable})
			executable = false
		}
		platform["installed_manifest"] = entries
	}
	if change.change != nil {
		change.change(artifact, platform)
	}
}

// kitArchive places a raw archive at its kit path.
func kitArchive(t *testing.T, kit, artifact, name string, data []byte) {
	t.Helper()
	target := filepath.Join(kit, "archives", artifact, name)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// rawName returns the locked Linux x86-64 raw path of an artifact.
func rawName(t *testing.T, artifact string) string {
	t.Helper()
	var lock struct {
		Artifacts []struct {
			ID        string `json:"artifact_id"`
			Platforms []struct {
				ID  string `json:"platform_id"`
				Raw []struct {
					Path string `json:"path"`
				} `json:"raw_manifest"`
			} `json:"platforms"`
		} `json:"artifacts"`
	}
	data, err := os.ReadFile(filepath.Join(checkout, authorities()[0])) // #nosec G304 -- The fixed reviewed lock of this checkout.
	if err != nil {
		t.Fatal(err)
	}
	if decodeErr := json.Unmarshal(data, &lock); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	for _, item := range lock.Artifacts {
		for _, candidate := range item.Platforms {
			if item.ID == artifact && candidate.ID == platformLinuxX8664 && len(candidate.Raw) > 0 {
				return candidate.Raw[0].Path
			}
		}
	}
	t.Fatalf("no raw path for %s %s", artifact, platformLinuxX8664)
	return ""
}
