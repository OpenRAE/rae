package authoring_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/base/release"
)

// TestCommandsAreFreshRecords checks that a host cannot change the registry
// of another host, and that each record keeps its leaf behavior.
func TestCommandsAreFreshRecords(t *testing.T) {
	first := authoring.Commands()
	if len(first) != 18 {
		t.Fatalf("commands = %d, want 18", len(first))
	}
	first[0].Path[0] = "changed"
	first[0].Summary = "changed"
	second := authoring.Commands()
	if second[0].Path[0] != "sdl" || second[0].Summary == "changed" {
		t.Fatalf("a record was shared: %+v", second[0])
	}
	for _, command := range second {
		if strings.Join(command.Path, " ") != "processor manifest" {
			continue
		}
		var out, errOut bytes.Buffer
		if code := command.Run(t.Context(), nil, authoring.Streams{In: strings.NewReader(""), Out: &out, Err: &errOut}); code != 0 || !strings.Contains(out.String(), `"`+release.Version()+`"`) || errOut.Len() != 0 {
			t.Fatalf("processor manifest: status %d, stdout %.80q, stderr %q", code, out.String(), errOut.String())
		}
		return
	}
	t.Fatal("processor manifest is missing")
}
