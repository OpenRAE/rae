package parity

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

// Issue #2186 permits different compressed bundle bytes. Thus the bundle and
// manifest digests, the manifest size and the version directory can differ.
// Validate their relations in each observation before projecting them out.
// The command runner also checks them against the published blobs.
// The runner never sees the oracle.
func compareCaseResults(c Case, want, got json.RawMessage) (string, error) {
	if c.Surface == "http-trace" {
		return compareProjected(want, got, httpTraceComparison)
	}
	if receiptHTTPCase(c) {
		return compareProjected(want, got, participantHTTPComparison)
	}

	if c.Key() == keySatisfiability {
		expected, err := solverIdentityComparison(want, false)
		if err != nil {
			return "", err
		}
		actual, err := solverIdentityComparison(got, true)
		if err != nil {
			return "", err
		}
		return compareResults(expected, actual)
	}
	if c.Key() != keySDLPublish {
		return compareResults(want, got)
	}
	expected, err := publicationComparison(c.Args, want)
	if err != nil {
		return "", err
	}
	actual, err := publicationComparison(c.Args, got)
	if err != nil {
		return "", err
	}
	return compareResults(expected, actual)
}

func publicationComparison(args []string, raw json.RawMessage) (json.RawMessage, error) {
	value, err := decodeResult(raw)
	if err != nil {
		return nil, err
	}
	result, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("publication result is not an object")
	}
	if result["exit_code"] != json.Number("0") {
		return raw, nil
	}
	output := optionValue(args, "--output-dir")
	if output == "" {
		output = "dist"
	}
	stdout, ok := result["stdout"].(map[string]any)
	if !ok {
		return nil, errors.New("publication has no result")
	}
	manifest, _ := stdout["manifest_digest"].(string)
	content, _ := stdout["content_digest"].(string)
	hash, tagged := strings.CutPrefix(manifest, "sha256:")
	contentHash, contentTagged := strings.CutPrefix(content, "sha256:")
	if !tagged || !contentTagged || !hexDigest(hash, 64) || !hexDigest(contentHash, 64) {
		return nil, errors.New("publication digest is invalid")
	}
	layout, _ := stdout["layout_dir"].(string)
	id, _ := stdout["module_id"].(string)
	version, _ := stdout["module_version"].(string)
	prefix := path.Join(output, strings.ReplaceAll(id, "/", "_")+"-"+version+".oci", "versions")
	coordinate := path.Base(layout)
	stable, nonce, ok := strings.Cut(coordinate, "-")
	if !fs.ValidPath(layout) || id == "" || version == "" || path.Dir(layout) != prefix || !ok || stable != hash[:20] || !hexDigest(nonce, 20) {
		return nil, errors.New("publication version coordinate is invalid")
	}
	generated, ok := result["generated_files"].(map[string]any)
	if !ok || len(generated) != 1 {
		return nil, errors.New("publication generated files are incomplete")
	}
	index, present := generated[path.Join(layout, "index.json")]
	if !present {
		return nil, errors.New("publication index does not belong to its immutable layout")
	}
	if err = projectIndexManifest(index, manifest); err != nil {
		return nil, err
	}
	projected := path.Join(prefix, "<digest>-<nonce>")
	stdout["layout_dir"] = projected
	delete(stdout, "manifest_digest")
	delete(stdout, "content_digest")
	result["generated_files"] = map[string]any{path.Join(projected, "index.json"): index}
	return json.Marshal(result)
}

// projectIndexManifest removes the digest and size of the one indexed manifest
// after it checks that the index names the reported manifest.
func projectIndexManifest(index any, manifest string) error {
	document, _ := index.(map[string]any)
	entries, _ := document["manifests"].([]any)
	if len(entries) != 1 {
		return errors.New("publication index does not have one manifest")
	}
	entry, _ := entries[0].(map[string]any)
	size, _ := entry["size"].(json.Number)
	if count, err := size.Int64(); err != nil || count <= 0 || entry["digest"] != manifest {
		return errors.New("publication index does not name the reported manifest")
	}
	delete(entry, "digest")
	delete(entry, "size")
	return nil
}

type layoutDescriptor struct {
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

func checkPublication(c Case, code int, dir string, stdout []byte) error {
	if c.Key() != keySDLPublish || code != 0 {
		return nil
	}
	return checkPublishedLayout(dir, stdout)
}

// checkPublishedLayout checks the reported digests and the recorded sizes
// against the exact blobs in the published layout.
func checkPublishedLayout(dir string, stdout []byte) error {
	var reported struct {
		Layout   string `json:"layout_dir"`
		Manifest string `json:"manifest_digest"`
		Content  string `json:"content_digest"`
	}
	if err := json.Unmarshal(stdout, &reported); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	var index struct {
		Manifests []layoutDescriptor `json:"manifests"`
	}
	raw, err := root.ReadFile(path.Join(reported.Layout, "index.json"))
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, &index); err != nil {
		return err
	}
	manifest, err := publishedBlob(root, reported.Layout, reported.Manifest, index.Manifests)
	if err != nil {
		return err
	}
	var layers struct {
		Layers []layoutDescriptor `json:"layers"`
	}
	if err = json.Unmarshal(manifest, &layers); err != nil {
		return err
	}
	_, err = publishedBlob(root, reported.Layout, reported.Content, layers.Layers)
	return err
}

func publishedBlob(root *os.Root, layout, reported string, descriptors []layoutDescriptor) ([]byte, error) {
	if len(descriptors) != 1 || descriptors[0].Digest != reported {
		return nil, errors.New("published descriptor does not name the reported digest")
	}
	raw, err := root.ReadFile(path.Join(layout, "blobs/sha256", strings.TrimPrefix(reported, "sha256:")))
	if err != nil {
		return nil, err
	}
	if digest.SHA256(raw) != reported || len(raw) != descriptors[0].Size {
		return nil, errors.New("published blob does not match its descriptor")
	}
	return raw, nil
}

func compareProjected(want, got json.RawMessage, project func(json.RawMessage) (json.RawMessage, error)) (string, error) {
	expected, err := project(want)
	if err != nil {
		return "", err
	}
	actual, err := project(got)
	if err != nil {
		return "", err
	}
	return compareResults(expected, actual)
}
