package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const catalogCLITool = "sdl-catalog-parity"
const catalogCLISections = "specs/sdl/sections.md"
const catalogCLIExceptions = "tools/policy/exceptions.yaml"

func catalogCLIOtherAuthorities() []string {
	return []string{
		"specs/sdl/references.md", "specs/sdl/runtime-inventory.md", "specs/sdl/document-model.md",
		"specs/sdl/variables-and-instantiation.md", "specs/sdl/diagnostics.md", "specs/formal/sdl-phases/README.md",
		"contracts/schemas/sdl/sdl-authoring-input-v1.json",
	}
}

func catalogCLIRun(root string, options ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	args := append([]string{"--tool", catalogCLITool, "--repo-root", root}, options...)
	code := run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestSDLCatalogParityCLIStreams(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, exception, wantJSON string
		wantCode                  int
	}{
		{name: "missing-authority", wantCode: 1, wantJSON: `[{"rule_id":"sdl-catalog-missing","path":"specs/sdl/sections.md","message":"required catalog authority is missing: specs/sdl/sections.md"}]`},
		{name: "waived-authority", exception: "exceptions:\n  - rule_id: sdl-catalog-missing\n    paths:\n      - specs/sdl/sections.md\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, path := range catalogCLIOtherAuthorities() {
				semanticCLISeed(t, root, path, "")
			}
			if tc.exception != "" {
				semanticCLISeed(t, root, catalogCLIExceptions, tc.exception)
			}
			checkCatalogCLIJSON(t, root, tc.wantJSON, tc.wantCode)
			checkCatalogCLIText(t, root, tc.wantCode)
		})
	}
}

func TestSDLCatalogParityCLILiveReference(t *testing.T) {
	t.Parallel()
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter == "" {
		t.Skip("comparison requires the explicit frozen reference interpreter")
	}
	if !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
	}
	repo, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(repo, "tools/check_sdl_catalog_parity.py")
	observer := filepath.Join(t.TempDir(), "researchobserve")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", observer, "./cmd/researchobserve") // #nosec G204 G702 -- Fixed product command and private test output path.
	build.Dir, build.Env = filepath.Join(repo, "implementations/go"), append(os.Environ(), "GOWORK=off")
	if output, buildErr := build.CombinedOutput(); buildErr != nil {
		t.Fatalf("build the Go observer: %v\n%s", buildErr, output)
	}
	binary, err := os.ReadFile(observer) // #nosec G304 -- This test built the executable at a private path.
	if err != nil {
		t.Fatal(err)
	}
	options := []string{"--observer-path", observer, "--observer-sha256", fmt.Sprintf("%x", sha256.Sum256(binary))}
	t.Run("accepted", func(t *testing.T) { catalogCLICompareReference(t, interpreter, script, repo, options, true, 0) })
	missing := t.TempDir()
	t.Run("missing-json", func(t *testing.T) { catalogCLICompareReference(t, interpreter, script, missing, options, true, 1) })
	t.Run("missing-text", func(t *testing.T) { catalogCLICompareReference(t, interpreter, script, missing, options, false, 1) })

	changed := t.TempDir()
	for _, path := range catalogCLIOtherAuthorities() {
		semanticCLISeed(t, changed, path, string(claimCLIRead(t, path)))
	}
	sections := string(claimCLIRead(t, catalogCLISections))
	stale := strings.Replace(sections, "sections=42", "sections=40", 1)
	if stale == sections {
		t.Fatal("could not produce a stale catalog summary")
	}
	semanticCLISeed(t, changed, catalogCLISections, stale)
	t.Run("stale-summary", func(t *testing.T) { catalogCLICompareReference(t, interpreter, script, changed, options, true, 1) })

	semanticCLISeed(t, changed, catalogCLISections, "\xff\xfe not utf-8")
	code, stdout, stderr := catalogCLIRun(changed, options...)
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, catalogCLITool+": ") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("unreadable catalog: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func catalogCLICompareReference(t *testing.T, interpreter, script, root string, observerOptions []string, asJSON bool, expectedCode int) {
	t.Helper()
	var args []string
	if asJSON {
		args = []string{"--json"}
	}
	wantCode, wantOut, wantErr := semanticRunPython(t, interpreter, script, root, args)
	code, stdout, stderr := catalogCLIRun(root, append(args, observerOptions...)...)
	if code != wantCode || wantCode != expectedCode || stderr != wantErr {
		t.Errorf("Go exit %d and stderr %q, Python exit %d and stderr %q, wanted exit %d", code, stderr, wantCode, wantErr, expectedCode)
	}
	if asJSON && strings.TrimSpace(wantOut) != "" {
		semanticCompareJSON(t, stdout, wantOut)
	} else if stdout != wantOut {
		t.Errorf("Go stdout %q, Python stdout %q", stdout, wantOut)
	}
}

func checkCatalogCLIJSON(t *testing.T, root, wantJSON string, wantCode int) {
	t.Helper()
	code, stdout, stderr := catalogCLIRun(root, "--json")
	if code != wantCode || stderr != "" {
		t.Errorf("JSON exit %d and stderr %q, want exit %d and empty stderr", code, stderr, wantCode)
	}
	if wantJSON != "" {
		semanticCompareJSON(t, stdout, wantJSON)
	} else if stdout != "" {
		t.Errorf("expected no JSON with zero findings, got %q", stdout)
	}
}

func checkCatalogCLIText(t *testing.T, root string, wantCode int) {
	t.Helper()
	code, stdout, stderr := catalogCLIRun(root)
	wantStderr := ""
	if wantCode == 1 {
		wantStderr = "[sdl-catalog-missing] " + catalogCLISections + ": required catalog authority is missing: " + catalogCLISections + "\n"
	}
	if code != wantCode || stdout != "" || stderr != wantStderr {
		t.Errorf("text exit %d, stdout %q and stderr %q, want exit %d, empty stdout and stderr %q", code, stdout, stderr, wantCode, wantStderr)
	}
}
