package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type releaseFixture struct {
	dist, evidence string
	identity       releaseIdentity
	profile        releaseProfile
	index          releaseIndex
	attestations   map[string]producer
	policy         map[string]string
}

func writeFixture(t *testing.T, name string, data []byte) {
	t.Helper()
	if checkErr := os.MkdirAll(filepath.Dir(name), 0o700); checkErr != nil {
		t.Fatal(checkErr)
	}
	if checkErr := os.WriteFile(name, data, 0o600); checkErr != nil { // #nosec G703 -- All callers use paths in test-owned temporary directories.
		t.Fatal(checkErr)
	}
}

func fixtureJSON(t *testing.T, name string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, name, data)
}

func fixtureDigest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func fixtureArchive(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		if checkErr := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); checkErr != nil {
			t.Fatal(checkErr)
		}
		if _, checkErr := tw.Write(content); checkErr != nil {
			t.Fatal(checkErr)
		}
	}
	if checkErr := tw.Close(); checkErr != nil {
		t.Fatal(checkErr)
	}
	if checkErr := gz.Close(); checkErr != nil {
		t.Fatal(checkErr)
	}
	return data.Bytes()
}

func nativeFixture(t *testing.T) *releaseFixture {
	t.Helper()
	root := t.TempDir()
	f := &releaseFixture{dist: filepath.Join(root, "dist"), evidence: filepath.Join(root, "evidence"),
		identity: releaseIdentity{Repository: "OpenRAE/rae", SourceSHA: strings.Repeat("a", 40), WorkflowRef: "OpenRAE/rae/.github/workflows/go-release.yml@refs/heads/go-cutover", WorkflowSHA: strings.Repeat("e", 40), RunID: "42", RunAttempt: "1", Tag: "implementations/go/v0.1.0"},
		profile:  releaseProfile{Schema: "raes-go-release-profile/v1", Repository: "OpenRAE/rae", ModulePath: "github.com/OpenRAE/rae/implementations/go", ModuleDir: "implementations/go", TagPrefix: "implementations/go/", Binary: "raes-mcp", Targets: []target{{OS: "linux", Arch: "amd64"}}, Producers: []producer{{Issuer: "https://token.actions.githubusercontent.com", Repository: "OpenRAE/rae", WorkflowRef: "OpenRAE/rae/.github/workflows/go-release.yml@refs/heads/go-cutover"}}},
		policy:   map[string]string{"release_profile_sha256": strings.Repeat("b", 64), "tooling_policy_sha256": strings.Repeat("c", 64)}, attestations: map[string]producer{}}
	binary := []byte("smoke-tested executable")
	archives := map[string][]byte{"rae-0.1.0-source.tar.gz": fixtureArchive(t, map[string][]byte{"implementations/go/go.mod": []byte("module github.com/OpenRAE/rae/implementations/go\n")}), "raes-mcp-0.1.0-linux-amd64.tar.gz": fixtureArchive(t, map[string][]byte{"raes-mcp": binary, "LICENSE": []byte("license"), "THIRD_PARTY_NOTICES.md": []byte("notices")})}
	f.index = releaseIndex{Schema: "raes-go-release-evidence/v1", Release: f.identity, Policy: f.policy}
	for _, name := range []string{"rae-0.1.0-source.tar.gz", "raes-mcp-0.1.0-linux-amd64.tar.gz"} {
		data := archives[name]
		record := subject{Role: "source", File: asset{Filename: name, Size: int64(len(data)), SHA256: fixtureDigest(data)}}
		if strings.HasPrefix(name, "raes-mcp-") {
			record.Role = "linux-amd64"
			record.Executable = &asset{Filename: "raes-mcp", Size: int64(len(binary)), SHA256: fixtureDigest(binary)}
		}
		f.index.Subjects = append(f.index.Subjects, record)
		writeFixture(t, filepath.Join(f.dist, name), data)
		fixtureJSON(t, filepath.Join(f.evidence, name+".cdx.json"), map[string]any{"bomFormat": "CycloneDX", "specVersion": "1.6", "version": 1, "metadata": map[string]any{"component": map[string]any{"name": name, "hashes": []any{map[string]any{"alg": "SHA-256", "content": record.File.SHA256}}}}, "components": []any{}})
	}
	fixtureJSON(t, filepath.Join(f.evidence, "build-inventory.json"), buildInventory{Schema: "raes-go-build-inventory/v1", Release: f.identity, Subjects: f.index.Subjects, Policy: f.policy, Smokes: map[string]string{"source-rebuild": "passed", "mcp-initialize": "passed", "mcp-tools": "passed"}})
	f.reindex(t)
	return f
}

func (f *releaseFixture) reindex(t *testing.T) {
	t.Helper()
	f.index.Evidence = nil
	for _, name := range []string{"build-inventory.json", "rae-0.1.0-source.tar.gz.cdx.json", "raes-mcp-0.1.0-linux-amd64.tar.gz.cdx.json"} {
		data, err := os.ReadFile(filepath.Join(f.evidence, name)) // #nosec G304 -- Fixed evidence names in this private test directory.
		if err != nil {
			t.Fatal(err)
		}
		f.index.Evidence = append(f.index.Evidence, asset{Filename: name, Size: int64(len(data)), SHA256: fixtureDigest(data)})
	}
	f.persist(t)
}

func (f *releaseFixture) persist(t *testing.T) {
	t.Helper()
	fixtureJSON(t, filepath.Join(f.evidence, "release-evidence-index.json"), f.index)
	f.attestations = map[string]producer{}
	for _, dir := range []string{f.dist, f.evidence} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			data, err := os.ReadFile(filepath.Join(dir, entry.Name())) // #nosec G304 -- Entries were created by this fixture in its private directory.
			if err != nil {
				t.Fatal(err)
			}
			f.attestations[fixtureDigest(data)] = f.profile.Producers[0]
		}
	}
}

func failureCode(err error) string {
	if refusal, ok := errors.AsType[*releaseError](err); ok {
		return refusal.Code
	}
	if err != nil {
		return "unexpected"
	}
	return ""
}

func (f *releaseFixture) verify() ([]asset, error) {
	return verifyAdmission(tContext(), options{dist: f.dist, evidence: f.evidence}, f.index, f.identity, f.profile, f.policy, f.attestations)
}

func TestNativeAdmissionCompleteSet(t *testing.T) {
	f := nativeFixture(t)
	assets, err := f.verify()
	if err != nil || len(assets) != 6 {
		t.Fatalf("admission = %d assets, %v; want 6, nil", len(assets), err)
	}
}

func TestNativeAdmissionRefusesIncompleteOrChangedBytes(t *testing.T) {
	cases := []struct {
		name, code string
		change     func(*testing.T, *releaseFixture)
	}{
		{"missing-source", "admission-subject-missing", func(t *testing.T, f *releaseFixture) {
			t.Helper()
			if checkErr := os.Remove(filepath.Join(f.dist, f.index.Subjects[0].File.Filename)); checkErr != nil {
				t.Fatal(checkErr)
			}
		}},
		{"extra", "admission-unexpected-distribution", func(t *testing.T, f *releaseFixture) {
			t.Helper()
			writeFixture(t, filepath.Join(f.dist, "extra"), nil)
		}},
		{"tamper", "admission-subject-digest-mismatch", func(t *testing.T, f *releaseFixture) {
			t.Helper()
			writeFixture(t, filepath.Join(f.dist, f.index.Subjects[0].File.Filename), []byte("tamper"))
		}},
		{"missing-evidence", "admission-evidence-missing", func(t *testing.T, f *releaseFixture) {
			t.Helper()
			if checkErr := os.Remove(filepath.Join(f.evidence, "build-inventory.json")); checkErr != nil {
				t.Fatal(checkErr)
			}
		}},
		{"extra-evidence", "admission-unexpected-evidence", func(t *testing.T, f *releaseFixture) {
			t.Helper()
			writeFixture(t, filepath.Join(f.evidence, "extra.json"), []byte("{}"))
		}},
		{"stripped", "admission-required-evidence-missing", func(t *testing.T, f *releaseFixture) { t.Helper(); f.index.Evidence = f.index.Evidence[1:] }},
		{"sidecar-swap", "admission-evidence-digest-mismatch", func(t *testing.T, f *releaseFixture) {
			t.Helper()
			writeFixture(t, filepath.Join(f.evidence, "build-inventory.json"), []byte("{}"))
		}},
		{"missing-index", "admission-evidence-missing", func(t *testing.T, f *releaseFixture) {
			t.Helper()
			if checkErr := os.Remove(filepath.Join(f.evidence, "release-evidence-index.json")); checkErr != nil {
				t.Fatal(checkErr)
			}
		}},
		{"duplicate-role", "admission-subject-cardinality", func(t *testing.T, f *releaseFixture) {
			t.Helper()
			f.index.Subjects = append(f.index.Subjects, f.index.Subjects[0])
		}},
		{"duplicate-evidence", "admission-index-unsupported", func(t *testing.T, f *releaseFixture) {
			t.Helper()
			f.index.Evidence = append(f.index.Evidence, f.index.Evidence[0])
		}},
		{"foreign-version", "admission-subject-version-mismatch", func(t *testing.T, f *releaseFixture) {
			t.Helper()
			f.index.Subjects[0].File.Filename = "rae-0.1.00-source.tar.gz"
		}},
		{"traversal", "admission-index-unsupported", func(t *testing.T, f *releaseFixture) { t.Helper(); f.index.Subjects[0].File.Filename = "../outside" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := nativeFixture(t)
			tc.change(t, f)
			assets, err := f.verify()
			if got := failureCode(err); got != tc.code || assets != nil {
				t.Errorf("admission = %v, %q; want nil, %q", assets, got, tc.code)
			}
		})
	}
}

func TestNativeAdmissionBindsEveryIdentity(t *testing.T) {
	for _, field := range []string{"repository", "source", "workflow", "workflow-sha", "run", "attempt", "tag", "policy"} {
		t.Run(field, func(t *testing.T) {
			f := nativeFixture(t)
			switch field {
			case "repository":
				f.index.Release.Repository = "foreign/repo"
			case "source":
				f.index.Release.SourceSHA = strings.Repeat("d", 40)
			case "workflow":
				f.index.Release.WorkflowRef = "foreign/workflow"
			case "workflow-sha":
				f.index.Release.WorkflowSHA = strings.Repeat("d", 40)
			case "run":
				f.index.Release.RunID = "43"
			case "attempt":
				f.index.Release.RunAttempt = "2"
			case "tag":
				f.index.Release.Tag = "implementations/go/v0.1.1"
			case "policy":
				f.index.Policy = map[string]string{}
			}
			_, err := f.verify()
			code := "admission-run-identity-mismatch"
			if field == "policy" {
				code = "admission-policy-hash-mismatch"
			}
			if got := failureCode(err); got != code {
				t.Errorf("code = %q; want %q", got, code)
			}
		})
	}
}

func TestNativeAdmissionRejectsForeignOrAbsentAttestations(t *testing.T) {
	for _, field := range []string{"absent", "issuer", "repository", "workflow"} {
		t.Run(field, func(t *testing.T) {
			f := nativeFixture(t)
			key := f.index.Subjects[0].File.SHA256
			p := f.attestations[key]
			switch field {
			case "absent":
				delete(f.attestations, key)
			case "issuer":
				p.Issuer = "foreign"
			case "repository":
				p.Repository = "foreign/repo"
			case "workflow":
				p.WorkflowRef = "other"
			}
			if field != "absent" {
				f.attestations[key] = p
			}
			_, err := f.verify()
			code := "admission-attestation-foreign-producer"
			if field == "absent" {
				code = "admission-attestation-missing"
			}
			if got := failureCode(err); got != code {
				t.Errorf("code=%q; want %q", got, code)
			}
		})
	}
}

func TestNativeEvidenceSemantics(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		data       []byte
	}{
		{"malformed", "admission-evidence-unparsable", []byte("[")},
		{"duplicate", "admission-evidence-unparsable", []byte(`{"subjects":[],"subjects":[]}`)},
		{"integer", "admission-evidence-unparsable", []byte(`{"n":` + strings.Repeat("1", 4301) + `}`)},
		{"deep", "admission-evidence-unparsable", []byte(`{"n":` + strings.Repeat("[", 513) + `0` + strings.Repeat("]", 513) + `}`)},
		{"oversized", "admission-evidence-oversized", bytes.Repeat([]byte(" "), 4*1024*1024+1)},
		{"inventory", "admission-inventory-subject-mismatch", []byte(`{"schema_version":"raes-go-build-inventory/v1","subjects":[]}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := nativeFixture(t)
			writeFixture(t, filepath.Join(f.evidence, "build-inventory.json"), tc.data)
			f.reindex(t)
			_, err := f.verify()
			if got := failureCode(err); got != tc.code {
				t.Errorf("code = %q; want %q", got, tc.code)
			}
		})
	}
}

func TestNativeAdmissionRechecksTheParsedIndex(t *testing.T) {
	f := nativeFixture(t)
	changed := f.index
	changed.Release.SourceSHA = strings.Repeat("d", 40)
	data, err := json.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(f.evidence, indexFilename), data)
	f.attestations[fixtureDigest(data)] = f.profile.Producers[0]
	assets, err := f.verify()
	if got := failureCode(err); got != "admission-evidence-digest-mismatch" || assets != nil {
		t.Errorf("admission=%v, %q; want nil, admission-evidence-digest-mismatch", assets, got)
	}
}

func TestNativeIndexRejectsWrongScalarTypes(t *testing.T) {
	for _, data := range []string{`{"subjects":[{"file":{"size":true}}]}`, `{"subjects":[{"file":{"size":1.5}}]}`, `{"subjects":[{"file":{"size":"12"}}]}`, `{"subjects":{}}`, `[]`, `null`} {
		var index releaseIndex
		err := decodeDocument([]byte(data), &index)
		if err == nil {
			f := nativeFixture(t)
			err = validateIndex(index, f.profile)
		}
		if err == nil {
			t.Errorf("invalid typed index accepted: %s", data)
		}
	}
}
