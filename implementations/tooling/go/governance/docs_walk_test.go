package governance

import (
	"errors"
	"testing"
	"testing/fstest"
)

func TestDocumentationProtectedSubtree(t *testing.T) {
	// In-memory names exercise refusal without creating or accessing a secret
	// directory or reading any user's files.
	tree := fstest.MapFS{"site/_downloads/.secrets/payload": {Data: []byte("inert fixture")}}
	_, err := walkDocumentationEntries(tree, "site/_downloads", "site/_downloads")
	if !errors.Is(err, errUnsafePath) {
		t.Fatalf("protected subtree became empty successful inventory: %v", err)
	}
}
