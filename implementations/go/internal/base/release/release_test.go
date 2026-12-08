package release_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/base/release"
)

// TestVersionMatchesTheReleaseManifest keeps the Go version on the release
// that Release Please records.
func TestVersionMatchesTheReleaseManifest(t *testing.T) {
	raw, err := os.ReadFile("../../../../../.release-please-manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var releases map[string]string
	if err = json.Unmarshal(raw, &releases); err != nil {
		t.Fatal(err)
	}
	if got := release.Version(); got != releases["."] {
		t.Fatalf("Version() = %q, release manifest = %q", got, releases["."])
	}
}
