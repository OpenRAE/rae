package parity

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

func TestPublicationComparisonKeepsStableIdentity(t *testing.T) {
	caseValue := Case{Surface: "cli", Command: "sdl publish", Args: []string{"sdl", "publish", "root.yaml", "--output-dir", "dist"}}
	observation := func(hash, content string, size int, nonce string) string {
		layout := "dist/example_module-1.0.0.oci/versions/" + hash[:20] + "-" + nonce
		entry := map[string]any{"digest": "sha256:" + hash, "size": size, "mediaType": "manifest-type"}
		result := map[string]any{
			"exit_code":       0,
			"stdout":          map[string]any{"module_id": "example/module", "module_version": "1.0.0", "export_hash": "exports", "manifest_digest": "sha256:" + hash, "content_digest": "sha256:" + content, "layout_dir": layout},
			"generated_files": map[string]any{layout + "/index.json": map[string]any{"schemaVersion": 2, "manifests": []any{entry}}},
		}
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	manifest, content, nonce := strings.Repeat("d", 64), strings.Repeat("e", 64), strings.Repeat("2", 20)
	want := json.RawMessage(observation(strings.Repeat("a", 64), strings.Repeat("b", 64), 498, strings.Repeat("1", 20)))
	got := observation(manifest, content, 500, nonce)
	diff, err := compareCaseResults(caseValue, want, json.RawMessage(got))
	if err != nil || diff != "" {
		t.Fatalf("independent compressed bytes and nonces differ: %s %v", diff, err)
	}
	for name, change := range map[string][2]string{
		"content digest":       {"sha256:" + content, "sha256:invalid"},
		"index digest":         {`"digest":"sha256:` + manifest, `"digest":"sha256:` + content},
		"index size":           {`"size":500`, `"size":0`},
		"index media type":     {"manifest-type", "other-type"},
		"index schema version": {`"schemaVersion":2`, `"schemaVersion":1`},
		"empty index":          {`"manifests":[`, `"other":[`},
		"export hash":          {`"export_hash":"exports"`, `"export_hash":"changed"`},
		"wrong prefix":         {"/versions/" + manifest[:20], "/versions/" + content[:20]},
		"wrong slot":           {"example_module-1.0.0.oci", "other-1.0.0.oci"},
		"invalid nonce":        {nonce, "invalid"},
		"inconsistent index":   {"/index.json", "/other.json"},
	} {
		t.Run(name, func(t *testing.T) {
			changed := strings.ReplaceAll(got, change[0], change[1])
			if changed == got {
				t.Fatal("the case did not change the publication")
			}
			diff, err := compareCaseResults(caseValue, want, json.RawMessage(changed))
			if err == nil && diff == "" {
				t.Fatal("stable publication change was ignored")
			}
		})
	}
}

func TestPublicationComparisonRefusesAnIncompletePublication(t *testing.T) {
	hash := strings.Repeat("a", 64)
	layout := "dist/example_module-1.0.0.oci/versions/" + hash[:20] + "-" + strings.Repeat("1", 20)
	stdout := func() map[string]any {
		return map[string]any{"module_id": "example/module", "module_version": "1.0.0", "manifest_digest": "sha256:" + hash, "content_digest": "sha256:" + hash, "layout_dir": layout}
	}
	for name, result := range map[string]any{
		"not an object":     []any{},
		"no result":         map[string]any{"exit_code": 0},
		"untagged digest":   map[string]any{"exit_code": 0, "stdout": map[string]any{"manifest_digest": hash, "content_digest": "sha256:" + hash}},
		"no files":          map[string]any{"exit_code": 0, "stdout": stdout()},
		"two files":         map[string]any{"exit_code": 0, "stdout": stdout(), "generated_files": map[string]any{"a": 1, "b": 2}},
		"another directory": map[string]any{"exit_code": 0, "stdout": stdout(), "generated_files": map[string]any{"elsewhere/index.json": 1}},
	} {
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = publicationComparison([]string{"sdl", "publish", "root.yaml"}, raw); err == nil {
			t.Fatalf("%s: the publication was compared", name)
		}
	}
	failed := json.RawMessage(`{"exit_code":1}`)
	if projected, err := publicationComparison(nil, failed); err != nil || string(projected) != string(failed) {
		t.Fatalf("a failed publication changed: %s %v", projected, err)
	}
}

func TestPublishedLayoutMatchesItsBlobs(t *testing.T) {
	bundle := "bundle bytes"
	content := digest.SHA256([]byte(bundle))
	manifest := fmt.Sprintf(`{"layers":[{"digest":%q,"size":%d}]}`, content, len(bundle))
	hash := digest.SHA256([]byte(manifest))
	index := fmt.Sprintf(`{"manifests":[{"digest":%q,"size":%d}]}`, hash, len(manifest))
	check := func(t *testing.T, index, bundle, content string) error {
		t.Helper()
		dir := t.TempDir()
		blob := func(name string) string { return "dist/blobs/sha256/" + strings.TrimPrefix(name, "sha256:") }
		files := map[string][]byte{
			"dist/index.json": []byte(index),
			blob(hash):        []byte(manifest),
			blob(digest.SHA256([]byte("bundle bytes"))): []byte(bundle),
		}
		if err := materialize(dir, files); err != nil {
			t.Fatal(err)
		}
		stdout := fmt.Sprintf(`{"layout_dir":"dist","manifest_digest":%q,"content_digest":%q}`, hash, content)
		return checkPublishedLayout(dir, []byte(stdout))
	}
	if err := check(t, index, bundle, content); err != nil {
		t.Fatal(err)
	}
	for name, row := range map[string][3]string{
		"reported content digest": {index, bundle, "sha256:" + strings.Repeat("0", 64)},
		"manifest size":           {strings.Replace(index, fmt.Sprintf(`"size":%d`, len(manifest)), `"size":1`, 1), bundle, content},
		"bundle bytes":            {index, "Bundle bytes", content},
		"no manifest":             {`{"manifests":[]}`, bundle, content},
	} {
		t.Run(name, func(t *testing.T) {
			if err := check(t, row[0], row[1], row[2]); err == nil {
				t.Fatal("a wrong publication identity was accepted")
			}
		})
	}
}
