package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLocalImportsStayInTheRootDirectory covers the workspace boundary: a
// local import cannot leave the root source's directory through "..", nor
// through a symlink, and an inside symlink still resolves.
func TestLocalImportsStayInTheRootDirectory(t *testing.T) {
	host := newWorkspace(t, map[string]string{
		"outside/child.yaml":   strings.Replace(moduleChild, "name: shared", "name: "+sentinel, 1),
		"space/sub/child.yaml": moduleChild,
		"space/escape.yaml":    strings.Replace(moduleRoot, "local:child.yaml", "local:link/child.yaml", 1),
		"space/dotdot.yaml":    strings.Replace(moduleRoot, "local:child.yaml", "local:../outside/child.yaml", 1),
		"space/inside.yaml":    strings.Replace(moduleRoot, "local:child.yaml", "local:inner/child.yaml", 1),
	})
	if err := os.Symlink(filepath.Join("..", "outside"), filepath.Join(host.Dir, "space", "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub", filepath.Join(host.Dir, "space", "inner")); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{"space/escape.yaml", "space/dotdot.yaml"} {
		for _, args := range [][]string{
			{"sdl", "resolve", root},
			{"sdl", "verify-imports", root},
			{"processor", "plan", root, "--format", "json"},
		} {
			got := run(t, host, args, "")
			if got.code == 0 || strings.Contains(got.stdout+got.stderr, sentinel) {
				t.Errorf("%v: %+v", args, got)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(host.Dir, "space", "raes.lock.json")); !os.IsNotExist(err) {
		t.Fatal("an escaping import wrote a lockfile")
	}
	if got := run(t, host, []string{"sdl", "resolve", "space/inside.yaml"}, ""); got.code != 0 {
		t.Fatalf("inside symlink = %+v", got)
	}
	if got := run(t, host, []string{"sdl", "verify-imports", "space/inside.yaml"}, ""); got.code != 0 {
		t.Fatalf("verify inside symlink = %+v", got)
	}
}
