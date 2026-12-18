package release

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestNativeSBOMReconcilesGoModules(t *testing.T) {
	sum := "h1:" + strings.Repeat("A", 43) + "="
	info := &debug.BuildInfo{GoVersion: "go1.27.5", Path: "github.com/OpenRAE/rae/implementations/go/cmd/raes-mcp", Main: debug.Module{Path: "github.com/OpenRAE/rae/implementations/go", Version: "(devel)"}, Deps: []*debug.Module{{Path: "example.org/dep", Version: "v1.0.0", Sum: sum}}, Settings: []debug.BuildSetting{{Key: "CGO_ENABLED", Value: "0"}, {Key: "GOOS", Value: "linux"}, {Key: "GOARCH", Value: "amd64"}}}
	mod := []byte("module github.com/OpenRAE/rae/implementations/go\ngo 1.27.5\nrequire example.org/dep v1.0.0\n")
	sums := []byte("example.org/dep v1.0.0 " + sum + "\n")
	record := subject{Role: "linux-amd64", File: asset{Filename: "raes-mcp-0.1.0-linux-amd64.tar.gz", Size: 3, SHA256: strings.Repeat("a", 64)}}
	data, err := renderSBOM(record, "0.1.0", info, mod, sums, nil)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if checkErr := json.Unmarshal(data, &doc); checkErr != nil {
		t.Fatal(checkErr)
	}
	if got := doc["bomFormat"]; got != "CycloneDX" {
		t.Errorf("format=%v", got)
	}
	second, err := renderSBOM(record, "0.1.0", info, mod, sums, nil)
	if err != nil || string(second) != string(data) {
		t.Errorf("SBOM is not deterministic: %v", err)
	}
	for _, tc := range []struct {
		name, code string
		change     func(*debug.BuildInfo)
	}{
		{"unlocked", "runtime-dependency-unlocked", func(i *debug.BuildInfo) { i.Deps[0].Version = "v1.0.1" }},
		{"sum", "runtime-dependency-version-mismatch", func(i *debug.BuildInfo) { i.Deps[0].Sum = "h1:other" }},
		{"replace", "runtime-dependency-unlocked", func(i *debug.BuildInfo) { i.Deps[0].Replace = &debug.Module{Path: "../local"} }},
		{"cgo", "release-build-settings-invalid", func(i *debug.BuildInfo) { i.Settings[0].Value = "1" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copyInfo := *info
			dep := *info.Deps[0]
			copyInfo.Deps = []*debug.Module{&dep}
			copyInfo.Settings = append([]debug.BuildSetting{}, info.Settings...)
			tc.change(&copyInfo)
			_, err := renderSBOM(record, "0.1.0", &copyInfo, mod, sums, nil)
			if got := failureCode(err); got != tc.code {
				t.Errorf("code=%q; want %q", got, tc.code)
			}
		})
	}
}

func TestNativeFilesRefuseLinksAndSpecialFiles(t *testing.T) {
	for _, kind := range []string{"link", "fifo", "directory", "parent-link"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			outside := t.TempDir()
			writeFixture(t, filepath.Join(outside, "file"), []byte("outside"))
			name := unsafeFixture(t, root, outside, kind)
			dir, err := openDirectory(root)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = dir.Close() }()
			if _, checkErr := fileIdentity(dir, name); checkErr == nil {
				t.Error("unsafe file was read")
			}
		})
	}
}

func unsafeFixture(t *testing.T, root, outside, kind string) string {
	t.Helper()
	name := "file"
	switch kind {
	case "link":
		if checkErr := os.Symlink(filepath.Join(outside, "file"), filepath.Join(root, name)); checkErr != nil {
			t.Fatal(checkErr)
		}
	case "fifo":
		if checkErr := syscall.Mkfifo(filepath.Join(root, name), 0o600); checkErr != nil {
			t.Fatal(checkErr)
		}
	case "directory":
		if checkErr := os.Mkdir(filepath.Join(root, name), 0o700); checkErr != nil {
			t.Fatal(checkErr)
		}
	case "parent-link":
		if checkErr := os.Symlink(outside, filepath.Join(root, "parent")); checkErr != nil {
			t.Fatal(checkErr)
		}
		name = "parent/file"
	}
	return name
}

func TestNativeHandoffExistsOnlyAfterAdmission(t *testing.T) {
	f := nativeFixture(t)
	sink := filepath.Join(t.TempDir(), "handoff.env")
	if checkErr := writeHandoff(sink, []asset{{Filename: "safe", Size: 1, SHA256: strings.Repeat("a", 64)}}); checkErr != nil {
		t.Fatal(checkErr)
	}
	if checkErr := writeHandoff(sink, nil); checkErr == nil {
		t.Fatal("existing sink was accepted")
	}
	data, err := os.ReadFile(sink) // #nosec G304 -- Explicit test-owned handoff path under t.TempDir.
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "assets=") || strings.Count(string(data), "\n") != 1 {
		t.Errorf("unsafe handoff=%q", data)
	}
	for _, name := range []string{"../outside", "a\nb", "a=b"} {
		if checkErr := writeHandoff(filepath.Join(t.TempDir(), "handoff"), []asset{{Filename: name, Size: 1, SHA256: strings.Repeat("a", 64)}}); checkErr == nil {
			t.Errorf("unsafe asset %q accepted", name)
		}
	}
	delete(f.attestations, f.index.Subjects[0].File.SHA256)
	assets, err := f.verify()
	if err == nil || assets != nil {
		t.Fatalf("refusal has usable output=%v, %v", assets, err)
	}
}

func TestNativeCollectVerifiesTheIndexAndEverySidecar(t *testing.T) {
	f := nativeFixture(t)
	assets, err := f.verify()
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{}
	for _, a := range assets {
		paths[a.Filename] = "/fixture/" + a.Filename
	}
	seen := []string{}
	result, err := collectAttestations(t.Context(), assets, paths, f.identity, "OpenRAE/rae/.github/workflows/go-release.yml", func(_ context.Context, args []string) ([]byte, error) {
		seen = append(seen, args[2])
		var record asset
		for _, candidate := range assets {
			if paths[candidate.Filename] == args[2] {
				record = candidate
			}
		}
		statement := map[string]any{"predicateType": "https://slsa.dev/provenance/v1", "subject": []any{map[string]any{"name": record.Filename, "digest": map[string]string{"sha256": record.SHA256}}}, "predicate": map[string]any{"buildDefinition": map[string]any{"resolvedDependencies": []any{map[string]any{"uri": "git+https://github.com/" + f.identity.Repository, "digest": map[string]string{"gitCommit": f.identity.SourceSHA}}}}, "runDetails": map[string]any{"metadata": map[string]string{"invocationId": "https://github.com/" + f.identity.Repository + "/actions/runs/42/attempts/1"}}}}
		data, marshalErr := json.Marshal([]any{map[string]any{"verificationResult": map[string]any{"signature": map[string]any{"certificate": validCertificate()}, "statement": statement}}})
		return data, marshalErr
	})
	if err != nil || len(seen) != 6 || len(result) != len(f.attestations) {
		t.Errorf("verification=%v, %v, %v", seen, result, err)
	}
}

func TestNativeVersionTagsAreIndependentOfPython(t *testing.T) {
	f := nativeFixture(t)
	for _, tag := range []string{"v12.0.0", "implementations/go/v12.0.0", "implementations/go/v0.1.0-rc.1", "implementations/go/v01.0.0", "implementations/go/v0.1.0\n"} {
		if _, checkErr := releaseVersion(tag, f.profile); failureCode(checkErr) != "admission-release-tag-malformed" {
			t.Errorf("tag=%q error=%v", tag, checkErr)
		}
	}
	names, err := expectedNames(f.profile, "implementations/go/v1.2.3")
	want := map[string]string{"source": "rae-1.2.3-source.tar.gz", "linux-amd64": "raes-mcp-1.2.3-linux-amd64.tar.gz"}
	if diff := cmp.Diff(want, names); err != nil || diff != "" {
		t.Errorf("names differ (-want +got): %s; %v", diff, err)
	}
}

func TestNativeSBOMPreservesCompiledDependencyEdges(t *testing.T) {
	refs := map[string]string{"example.org/a": "a", "example.org/b": "b", "example.org/c": "c"}
	graph := []string{"example.org/a@v1.0.0 example.org/b@v1.2.0", "example.org/a@v1.0.0 example.org/c@v1.0.0", "example.org/a@v1.0.0 example.org/b@v1.2.0", "example.org/a@v1.0.0 example.org/build-only@v1.0.0", "example.org/b@v1.2.0 example.org/c@v1.0.0"}
	want := map[string][]string{"example.org/a": {"b", "c"}, "example.org/b": {"c"}, "example.org/c": {}}
	if diff := cmp.Diff(want, moduleEdges(graph, refs)); diff != "" {
		t.Errorf("dependency edges differ (-want +got): %s", diff)
	}
}
