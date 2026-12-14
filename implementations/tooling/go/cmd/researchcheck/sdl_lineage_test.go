package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const lineageCLITool = "sdl-lineage"
const lineageCLILedger = "contracts/provenance/sdl-lineage-ledger-v2.json"
const lineageCLIMissing = "ledger validation failed: missing or unsafe repository artifact '" + lineageCLILedger + "'"
const lineageCLISchema = "contracts/schemas/sdl/sdl-authoring-input-v1.json"
const lineageCLIInvalidSchema = "'" + lineageCLISchema + "' contains an integer beyond the digit limit"

const lineageCLIPython = `import sys
from pathlib import Path
from tools import check_sdl_lineage as reference
reference.evaluate.__defaults__ = (Path(sys.argv.pop(1)),)
raise SystemExit(reference.main())
`

func TestSDLLineageCLIReference(t *testing.T) {
	repoRoot, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter != "" && !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
	}
	observer, digest := buildCompletenessCLIObserver(t, repoRoot)
	t.Setenv("PATH", t.TempDir())
	invalidCatalog := t.TempDir()
	semanticCLISeed(t, invalidCatalog, lineageCLILedger, string(claimCLIRead(t, lineageCLILedger)))
	semanticCLISeed(t, invalidCatalog, lineageCLISchema, `{"number":`+strings.Repeat("1", 4301)+`}`)
	for _, tc := range []struct {
		name, root, option, stdout string
		code                       int
	}{
		{"accepted-text", repoRoot, "", "", 0},
		{"accepted-json", repoRoot, "--json", "[]\n", 0},
		{"rejected-text", t.TempDir(), "", "[lineage-ledger-invalid] " + lineageCLILedger + ": " + lineageCLIMissing + "\n", 1},
		{"rejected-json", t.TempDir(), "--json", "[\n  {\n    \"rule_id\": \"lineage-ledger-invalid\",\n    \"message\": \"" + lineageCLIMissing + "\",\n    \"path\": \"" + lineageCLILedger + "\",\n    \"waivable\": true\n  }\n]\n", 1},
		{"canonical-schema-invalid", invalidCatalog, "", "[lineage-canonical-catalog-invalid] " + lineageCLILedger + ": " + lineageCLIInvalidSchema + "\n", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := []string{"--tool", lineageCLITool, "--repo-root", tc.root, "--observer-path", observer, "--observer-sha256", digest}
			if tc.option != "" {
				args = append(args, tc.option)
			}
			code := run(args, &stdout, &stderr)
			if code != tc.code || stdout.String() != tc.stdout || stderr.Len() != 0 {
				t.Errorf("Go exit %d, stdout %q, stderr %q; want exit %d, stdout %q, empty stderr", code, stdout.String(), stderr.String(), tc.code, tc.stdout)
			}
			if interpreter != "" {
				compareLineageCLIReference(t, interpreter, repoRoot, tc.root, tc.option, tc.stdout, tc.code)
			}
		})
	}
}

func compareLineageCLIReference(t *testing.T, interpreter, repoRoot, root, option, wantOutput string, wantCode int) {
	t.Helper()
	args := []string{"-B", "-c", lineageCLIPython, root}
	if option != "" {
		args = append(args, option)
	}
	cmd := exec.CommandContext(t.Context(), interpreter, args...) // #nosec G204 G702 -- Frozen interpreter and fixed reference entry point with a test root.
	cmd.Dir = repoRoot
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	var code int
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	if code != wantCode || stdout.String() != wantOutput || stderr.Len() != 0 {
		t.Errorf("Python exit %d, stdout %q, stderr %q; want exit %d, stdout %q, empty stderr", code, stdout.String(), stderr.String(), wantCode, wantOutput)
	}
}
