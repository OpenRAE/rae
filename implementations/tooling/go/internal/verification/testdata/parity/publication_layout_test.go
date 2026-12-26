package parity

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

type layoutDescriptor struct {
	Digest string `json:"digest"`
	Size   int    `json:"size"`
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

// recordedPublications returns the recorded publications that succeeded.
func recordedPublications(t *testing.T) []Case {
	t.Helper()
	cases, err := loadTestCases()
	if err != nil {
		t.Fatal(err)
	}
	selected := []Case{}
	for _, c := range cases {
		if c.Key() != keySDLPublish {
			continue
		}
		var want struct {
			Code int `json:"exit_code"`
		}
		if err = json.Unmarshal(c.Result, &want); err != nil {
			t.Fatal(err)
		}
		if want.Code == 0 {
			selected = append(selected, c)
		}
	}
	if len(selected) == 0 {
		t.Fatal("no recorded publication succeeded")
	}
	return selected
}

// TestRecordedPublicationsMatchTheirBlobs covers the values that the
// publication comparison omits.
func TestRecordedPublicationsMatchTheirBlobs(t *testing.T) {
	for _, c := range recordedPublications(t) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			err := executeCase(t.Context(), c, func(dir string, code int, stdout []byte, _ map[string]any) error {
				if code != 0 {
					return fmt.Errorf("publication exit code = %d", code)
				}
				return checkPublishedLayout(dir, stdout)
			})
			if err != nil {
				t.Fatal(err)
			}
		})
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
