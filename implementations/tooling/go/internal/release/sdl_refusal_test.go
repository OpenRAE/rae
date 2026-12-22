package release

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	fixtureModel     = "implementations/architecture.json"
	fixtureInventory = "docs/decisions/issue-1891-runtime-extraction-inventory.json"
	fixtureSDLMod    = "implementations/tooling/release/sdl/sdl.mod"
	fixtureSDLSum    = "implementations/tooling/release/sdl/sdl.sum"
)

// TestSDLPolicyRefusals changes one protected policy file in each case.
func TestSDLPolicyRefusals(t *testing.T) {
	const module = "module github.com/OpenRAE/rae/implementations/go\ngo 1.27.5\n"
	for _, test := range []struct{ name, file, old, changed string }{
		{"model is not JSON", fixtureModel, "", "{"},
		{"model has no packages", fixtureModel, "", "{}"},
		{"package directory leaves the repository", fixtureModel, "implementations/go/runtime/provider", "../provider"},
		{"package has two records", fixtureModel, "implementations/go/runtime/provider", "implementations/go/contract/runtime"},
		{"package has an unknown owner", fixtureModel, `"owner":"rae"`, `"owner":"other"`},
		{"mixed input is also a package", fixtureModel, "implementations/go/cmd/raes", "implementations/go/testdata/consumer"},
		{"inventory is not JSON", fixtureInventory, "", "{"},
		{"inventory prefix leaves the repository", fixtureInventory, "implementations/go/internal/parity", "../parity"},
		{"inventory has a duplicate prefix", fixtureInventory, "implementations/go/internal/parity", "implementations/go"},
		{"module file is not valid", fixtureSDLMod, "", "module\n"},
		{"module file has another path", fixtureSDLMod, "", "module example.org/other\n"},
		{"module file has a replacement", fixtureSDLMod, "", module + "replace example.org/a => ../a\n"},
		{"module file has an exclusion", fixtureSDLMod, "", module + "exclude example.org/a v1.0.0\n"},
		{"sum record is incomplete", fixtureSDLSum, "", "example.org/a v1.0.0\n"},
		{"sum digest is not valid", fixtureSDLSum, "", "example.org/a v1.0.0 h1:short\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newSDLFixture(t)
			changeSDLPolicy(t, f, test.file, test.old, test.changed)
			requireStageRefusal(t, f)
		})
	}
	for _, name := range []string{fixtureModel, fixtureInventory, fixtureSDLMod, fixtureSDLSum} {
		t.Run("missing "+filepath.Base(name), func(t *testing.T) {
			f := newSDLFixture(t)
			if err := os.Remove(filepath.Join(f.root, name)); err != nil {
				t.Fatal(err)
			}
			requireStageRefusal(t, f)
		})
	}
}

// changeSDLPolicy replaces old in the policy file, or the complete file when old is empty.
func changeSDLPolicy(t *testing.T, f *sdlFixture, file, old, changed string) {
	t.Helper()
	if old != "" {
		data, err := fs.ReadFile(os.DirFS(f.root), file)
		if err != nil {
			t.Fatal(err)
		}
		changed = strings.ReplaceAll(string(data), old, changed)
		if changed == string(data) {
			t.Fatal("the case did not change the policy")
		}
	}
	writeFixture(t, filepath.Join(f.root, file), []byte(changed))
}

func requireStageRefusal(t *testing.T, f *sdlFixture) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "stage")
	if code, _ := f.stage(t.Context(), t, out); code == 0 {
		t.Fatal("changed policy was admitted")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatalf("refusal left output: %v", err)
	}
}

func TestSDLFixtureRecordRefusals(t *testing.T) {
	for field, value := range map[string]string{"path": "contracts/schema.json", "source_path": "../wire.json", "source_revision": "main", "sha256": "short"} {
		t.Run(field, func(t *testing.T) {
			f := newSDLFixture(t)
			record := map[string]string{"path": "implementations/go/contract/runtime/testdata/wire.json", "source_revision": f.sha, "source_path": "implementations/go/runtime/provider/testdata/wire.json", "sha256": digestBytes([]byte("wire\n"))}
			record[field] = value
			f.selection["fixtures"] = []any{record}
			requireStageRefusal(t, f)
		})
	}
	t.Run("original has other bytes", func(t *testing.T) {
		f := newSDLFixture(t)
		f.selection["fixtures"] = []any{map[string]string{"path": "implementations/go/contract/runtime/testdata/wire.json", "source_revision": f.sha, "source_path": "contracts/schema.json", "sha256": digestBytes([]byte("wire\n"))}}
		requireStageRefusal(t, f)
	})
}

func TestSDLSourceRefusesUnreadableInputs(t *testing.T) {
	for name, change := range map[string]func(*sdlFixture){
		"missing license":  func(f *sdlFixture) { delete(f.files, licenseFilename) },
		"malformed source": func(f *sdlFixture) { f.files["implementations/go/contract/runtime/bad.go"] = []byte("not Go") },
		"secret directory": func(f *sdlFixture) { f.files["contracts/"+secretStoreComponent+"/value"] = []byte("synthetic\n") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newSDLFixture(t)
			change(f)
			f.sha = sdlGitTree(t, f.root, f.files)
			requireStageRefusal(t, f)
		})
	}
	for name, revision := range map[string]string{"name": "HEAD", "absent object": strings.Repeat("0", 40)} {
		t.Run(name, func(t *testing.T) {
			f := newSDLFixture(t)
			f.sha = revision
			requireStageRefusal(t, f)
		})
	}
}

// TestSDLGitBlobRefusesMalformedOutput checks the bounds of the Git batch protocol.
func TestSDLGitBlobRefusesMalformedOutput(t *testing.T) {
	blob := strings.Repeat("a", 40)
	for name, output := range map[string]string{
		"no header":      "",
		"missing object": blob + " missing\n",
		"other object":   strings.Repeat("b", 40) + " blob 1\nx\n",
		"other kind":     blob + " tree 1\nx\n",
		"size text":      blob + " blob one\nx\n",
		"negative size":  blob + " blob -1\nx\n",
		"size too large": blob + " blob 9999\nx\n",
		"short data":     blob + " blob 40\nx\n",
		"no terminator":  blob + " blob 1\nxy",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readSDLGitBlob(bufio.NewReader(strings.NewReader(output)), sdlSourceFile{blob: blob}, len(output)); err == nil {
				t.Fatal("malformed Git output was admitted")
			}
		})
	}
	output := blob + " blob 1\nx\n"
	if data, err := readSDLGitBlob(bufio.NewReader(strings.NewReader(output)), sdlSourceFile{blob: blob}, len(output)); err != nil || string(data) != "x" {
		t.Fatalf("exact Git output was refused: %q: %v", data, err)
	}
}

func TestSDLArchiveRefusesMalformedBytes(t *testing.T) {
	for name, source := range map[string]string{"empty": "", "not gzip": "archive"} {
		if err := matchSDLSourceHeaders([]byte(source), nil); err == nil {
			t.Errorf("%s: malformed archive was admitted", name)
		}
	}
}
