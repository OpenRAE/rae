package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"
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

func semanticCompareJSON(t *testing.T, stdout, recorded string) {
	t.Helper()
	var got, want []map[string]string
	if err := json.Unmarshal([]byte(recorded), &want); err != nil {
		t.Fatalf("recorded findings %q: %v", recorded, err)
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout %q: %v", stdout, err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("findings (-want +got):\n%s", diff)
	}
}
