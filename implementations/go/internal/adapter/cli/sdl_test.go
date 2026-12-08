package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	moduleChild = "name: shared\nversion: 1.2.3\nmodule:\n  id: acme/shared\n  version: 1.2.3\n  exports:\n    nodes: [vm]\n    infrastructure: [vm]\nnodes:\n  vm:\n    type: compute\n    os: linux\n    resources: {ram: 1 gib, cpu: 1}\ninfrastructure:\n  vm: 1\n"
	moduleRoot  = "name: importing-root\nmodule:\n  id: acme/root\n  version: 1.0.0\nimports:\n  - source: local:child.yaml\n    namespace: child\n"
)

// TestFormatWritesChecksAndPrints covers stdout, --check and --write.
func TestFormatWritesChecksAndPrints(t *testing.T) {
	host := newWorkspace(t, map[string]string{"input.yaml": minimal})
	printed := run(t, host, []string{"sdl", "format", "input.yaml"}, "")
	if printed.code != 0 || !strings.Contains(printed.stdout, "name: example") {
		t.Fatalf("format = %+v", printed)
	}
	if got := run(t, host, []string{"sdl", "format", "--check", "input.yaml"}, ""); got.code != 1 || got.stderr != "input.yaml: not canonical\n" {
		t.Fatalf("check = %+v", got)
	}
	if got := run(t, host, []string{"sdl", "format", "--write", "input.yaml"}, ""); got.code != 0 || got.stdout != "input.yaml\n" {
		t.Fatalf("write = %+v", got)
	}
	written, err := os.ReadFile(filepath.Join(host.Dir, "input.yaml"))
	if err != nil || string(written) != printed.stdout {
		t.Fatalf("written = %q, %v", written, err)
	}
	if got := run(t, host, []string{"sdl", "format", "--check", "input.yaml"}, ""); got.code != 0 {
		t.Fatalf("check after write = %+v", got)
	}
}

// TestFormatNewlinesAndRefusals keeps the reference newline handling and the
// split between usage errors (2) and refusals (1).
func TestFormatNewlinesAndRefusals(t *testing.T) {
	for _, c := range []struct {
		name, source string
		args         []string
		code         int
	}{
		{"crlf", "name: a\r\n", []string{"--check", "input.yaml"}, 0},
		{"cr", "name: a\r", []string{"input.yaml", "--check"}, 0},
		{"migration", "Name: a\r\n", []string{"--check", "input.yaml"}, 1},
		{"utf8", "\xff", []string{"input.yaml"}, 2},
		{"model", "name: a\nunknown: true\n", []string{"input.yaml"}, 2},
		{"exclusive", "name: a\n", []string{"input.yaml", "--check", "--write"}, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			host := newWorkspace(t, map[string]string{"input.yaml": c.source})
			got := run(t, host, append([]string{"sdl", "format"}, c.args...), "")
			if got.code != c.code {
				t.Fatalf("status %d, want %d: %s", got.code, c.code, got.stderr)
			}
		})
	}
}

// TestModuleCommandsResolveVerifyAndPublish covers the lockfile, the
// verification and the immutable layout.
func TestModuleCommandsResolveVerifyAndPublish(t *testing.T) {
	host := newWorkspace(t, map[string]string{"mod/root.yaml": moduleRoot, "mod/child.yaml": moduleChild})
	if got := run(t, host, []string{"sdl", "verify-imports", "mod/root.yaml"}, ""); got.code != 2 || !strings.Contains(got.stderr, "raes sdl resolve") {
		t.Fatalf("verify without lock = %+v", got)
	}
	resolved := run(t, host, []string{"sdl", "resolve", "mod/root.yaml"}, "")
	if resolved.code != 0 || resolved.stdout != "mod/raes.lock.json\n" {
		t.Fatalf("resolve = %+v", resolved)
	}
	raw, err := os.ReadFile(filepath.Join(host.Dir, "mod", "raes.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), host.Dir) || !strings.HasSuffix(string(raw), "}\n") {
		t.Fatalf("lockfile is not checkout-independent: %s", raw)
	}
	if got := run(t, host, []string{"sdl", "verify-imports", "mod/root.yaml"}, ""); got.code != 0 || got.stdout != "imports verified\n" {
		t.Fatalf("verify = %+v", got)
	}
	if err = os.WriteFile(filepath.Join(host.Dir, "mod", "child.yaml"), []byte(strings.Replace(moduleChild, "cpu: 1", "cpu: 2", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := run(t, host, []string{"sdl", "verify-imports", "mod/root.yaml"}, ""); got.code != 2 || !strings.Contains(got.stderr, "stale") {
		t.Fatalf("verify stale = %+v", got)
	}
	checkPublication(t, host)
}

// checkPublication publishes the child module and checks the relative layout.
func checkPublication(t *testing.T, host Host) {
	t.Helper()
	published := run(t, host, []string{"sdl", "publish", "mod/child.yaml", "--output-dir", "out"}, "")
	var publication map[string]string
	if published.code != 0 || json.Unmarshal([]byte(published.stdout), &publication) != nil {
		t.Fatalf("publish = %+v", published)
	}
	if layout := publication["layout_dir"]; !strings.HasPrefix(layout, "out/") || filepath.IsAbs(layout) {
		t.Fatalf("layout_dir = %q", layout)
	}
	if _, err := os.Stat(filepath.Join(host.Dir, publication["layout_dir"], "index.json")); err != nil {
		t.Fatal(err)
	}
}

// TestModuleRefusalsAreOneValueFreeLine keeps refusals on standard error and
// writes no lockfile for a malformed import declaration.
func TestModuleRefusalsAreOneValueFreeLine(t *testing.T) {
	host := newWorkspace(t, map[string]string{"root.yaml": "name: root\nimports:\n  - source: https://user:" + sentinel + "@example.invalid/x\n"})
	got := run(t, host, []string{"sdl", "resolve", "root.yaml"}, "")
	if got.code != 1 || got.stdout != "" || strings.Count(got.stderr, "\n") != 1 || strings.Contains(got.stderr, sentinel) || !strings.Contains(got.stderr, "the input was rejected") {
		t.Fatalf("resolve = %+v", got)
	}
	if _, err := os.Stat(filepath.Join(host.Dir, "raes.lock.json")); !os.IsNotExist(err) {
		t.Fatal("a refused resolve wrote a lockfile")
	}
	refused := run(t, host, []string{"sdl", "publish", "root.yaml", "--output-dir", "out"}, "")
	if refused.code != 1 || refused.stdout != "" || strings.Contains(refused.stderr, sentinel) {
		t.Fatalf("publish = %+v", refused)
	}
}

// TestFormatWriteKeepsAnOversizedSource refuses a source whose read prefix
// fits the limit only after newline normalization. The file stays intact.
func TestFormatWriteKeepsAnOversizedSource(t *testing.T) {
	oversized := "name: example\r\n" + strings.Repeat("#\r\n", 8<<20)
	host := newWorkspace(t, map[string]string{"input.yaml": oversized})
	if got := run(t, host, []string{"sdl", "format", "--write", "input.yaml"}, ""); got.code == 0 || got.stdout != "" {
		t.Fatalf("write = %+v", got)
	}
	if written, err := os.ReadFile(filepath.Join(host.Dir, "input.yaml")); err != nil || string(written) != oversized {
		t.Fatalf("the source changed: %d bytes, %v", len(written), err)
	}
}

// TestPublishRefusesAnEmptySigningKey treats a supplied empty key file as a
// supplied key: without a signer the pair is incomplete, and no layout is
// written.
func TestPublishRefusesAnEmptySigningKey(t *testing.T) {
	for _, extra := range [][]string{nil, {"--signer-id", "operator"}} {
		host := newWorkspace(t, map[string]string{"child.yaml": moduleChild, "empty.pem": ""})
		args := append([]string{"sdl", "publish", "child.yaml", "--output-dir", "out", "--private-key", "empty.pem"}, extra...)
		got := run(t, host, args, "")
		if got.code != 1 || got.stdout != "" {
			t.Fatalf("%v: publish = %+v", extra, got)
		}
		if _, err := os.Stat(filepath.Join(host.Dir, "out")); !os.IsNotExist(err) {
			t.Fatalf("%v: a refused publish wrote a layout: %v", extra, err)
		}
	}
}

// TestFormatSemanticRefusals keeps semantic failures as refusals (status 1),
// with the independent formatter reference inputs.
func TestFormatSemanticRefusals(t *testing.T) {
	raw, err := os.ReadFile("../../sdl/authoring/testdata/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"cases"`
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	selected := map[string]bool{"materialized-undefined-feature": false, "materialized-stateful-orphan": false, "materialized-behavior-missing-mode": false}
	for _, row := range fixture.Cases {
		if _, needed := selected[row.Name]; !needed {
			continue
		}
		selected[row.Name] = true
		host := newWorkspace(t, map[string]string{"input.yaml": row.Source})
		if got := run(t, host, []string{"sdl", "format", "input.yaml"}, ""); got.code != 1 || got.stdout != "" || strings.Count(got.stderr, "\n") != 1 {
			t.Errorf("%s: %+v", row.Name, got)
		}
	}
	for name, found := range selected {
		if !found {
			t.Errorf("missing independent input %s", name)
		}
	}
}
