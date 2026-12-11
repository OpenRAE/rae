package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const claimCLITool = "behavioral-relation-claims"
const claimCLICatalog = "contracts/concept-authority/behavioral-relations-v1.json"
const claimCLIEvidence = "contracts/fixtures/formal-analysis/participant-opacity-model-check-evidence-v1/valid/opaque-transition-model.json"
const claimCLIProse = "The two systems are trace equivalent."
const claimCLIGuide = "docs/conformance/example.md"
const claimCLIExceptions = "tools/policy/exceptions.yaml"
const claimCLIUnbound = "behavioral-relation-unbound-positive-claim"
const claimCLIDiagnostic = "positive phrase 'are trace equivalent' must bind relation identity (trace-equivalence) and an evidence boundary, or be stated as an explicit weaker nonclaim"

func claimCLIRead(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("../../../../..", path)) // #nosec G304 -- Callers select fixed repository fixtures.
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func claimCLIRun(root, observer, digest string, options ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	args := []string{"--tool", claimCLITool, "--repo-root", root, "--observer-path", observer, "--observer-sha256", digest}
	code := run(append(args, options...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

type claimCLIStreamCase struct {
	name, prose, exception, wantText, wantErr string
	mode                                      []string
	wantCode                                  int
}

func TestBehavioralClaimsCLIStreams(t *testing.T) {
	observer := filepath.Join(t.TempDir(), "observer")
	contents := []byte("#!/bin/sh\n/bin/cat >/dev/null || exit 99\n" +
		`printf '%s\n' '{"version":1,"operation":"check-relation-catalog","result":{}}'` + "\n")
	if err := os.WriteFile(observer, contents, 0o700); err != nil { // #nosec G306 -- The fixture is a private executable required by the observer protocol.
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(contents))
	for _, tc := range []claimCLIStreamCase{
		{name: "empty-array-on-success", mode: []string{"--json"}, wantText: "[]\n"},
		{name: "silent-text-success"},
		{name: "text-finding-on-stdout", prose: claimCLIProse, wantCode: 1, wantText: "[" + claimCLIUnbound + "] " + claimCLIGuide + ": " + claimCLIDiagnostic + "\n"},
		{name: "json-finding-on-stdout", prose: claimCLIProse, wantCode: 1, mode: []string{"--json"}},
		{name: "matching-waiver", prose: claimCLIProse, mode: []string{"--json"}, wantText: "[]\n",
			exception: "exceptions:\n  - rule_id: " + claimCLIUnbound + "\n    paths:\n      - " + claimCLIGuide + "\n"},
		{name: "invalid-waiver", prose: claimCLIProse, mode: []string{"--json"}, wantCode: 1,
			exception: "exceptions:\n  - rule_id: " + claimCLIUnbound + "\n    expires_at: not-a-date\n",
			wantErr:   "behavioral-relation-claims: policy exception expires_at must be an ISO date\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			semanticCLISeed(t, root, claimCLICatalog, string(claimCLIRead(t, claimCLICatalog)))
			semanticCLISeed(t, root, claimCLIGuide, tc.prose)
			if tc.exception != "" {
				semanticCLISeed(t, root, claimCLIExceptions, tc.exception)
			}
			checkClaimCLIStreams(t, root, observer, digest, tc)
		})
	}
}

func checkClaimCLIStreams(t *testing.T, root, observer, digest string, tc claimCLIStreamCase) {
	t.Helper()
	code, stdout, stderr := claimCLIRun(root, observer, digest, tc.mode...)
	if code != tc.wantCode || stderr != tc.wantErr {
		t.Errorf("CLI exit %d and stderr %q, want exit %d and stderr %q", code, stderr, tc.wantCode, tc.wantErr)
	}
	if tc.name != "json-finding-on-stdout" {
		if stdout != tc.wantText {
			t.Errorf("CLI stdout %q, want %q", stdout, tc.wantText)
		}
		return
	}
	var got []map[string]string
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("CLI stdout %q: %v", stdout, err)
	}
	want := []map[string]string{{"rule_id": claimCLIUnbound, "path": claimCLIGuide, "message": claimCLIDiagnostic}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("findings (-reference +Go):\n%s", diff)
	}
}

// Invoke the unchanged Python entry point with its repository root set to the
// same temporary fixture tree as the Go checker.
const claimCLIPython = `import sys
from pathlib import Path
from tools import check_behavioral_relation_claims as reference
reference.REPO_ROOT = Path(sys.argv.pop(1))
raise SystemExit(reference.main())
`

func TestBehavioralClaimsCLILiveReference(t *testing.T) {
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter == "" {
		t.Skip("comparison requires the explicit frozen reference interpreter")
	}
	if !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
	}
	repoRoot, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	observer := filepath.Join(t.TempDir(), "researchobserve")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", observer, "./cmd/researchobserve") // #nosec G204 G702 -- Fixed product command and private output path.
	build.Dir, build.Env = filepath.Join(repoRoot, "implementations/go"), append(os.Environ(), "GOWORK=off")
	if output, buildErr := build.CombinedOutput(); buildErr != nil {
		t.Fatalf("build the Go observer: %v\n%s", buildErr, output)
	}
	if modeErr := os.Chmod(observer, 0o700); modeErr != nil { // #nosec G302 -- Only this test process's user can execute the built observer.
		t.Fatal(modeErr)
	}
	contents, err := os.ReadFile(observer) // #nosec G304 -- The caller built the observer in this test's private directory.
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(contents))
	catalog := string(claimCLIRead(t, claimCLICatalog))
	evidence := string(claimCLIRead(t, claimCLIEvidence))
	for _, tc := range []struct {
		name, catalog, evidence, prose string
		wantCode                       int
	}{
		{"accepted", catalog, evidence, "", 0},
		{"unbound", catalog, evidence, claimCLIProse, 1},
		{"missing-catalog", "", evidence, claimCLIProse, 1},
		{"unknown-relation", catalog, strings.Replace(evidence, "\"relation_id\": \"participant-predicate-opacity\",\n    \"subject\"", "\"relation_id\": \"unknown-relation\",\n    \"subject\"", 1), "", 1},
		{"finite-evidence-under-universal-quantifier", catalog, strings.Replace(evidence, `"evidence_scope": "model-check"`, `"evidence_scope": "finite"`, 1), "", 1},
		{"checkout-only-revision", strings.Replace(catalog, `"taxonomy_revision": "rev14"`, `"taxonomy_revision": "rev999"`, 1), strings.ReplaceAll(evidence, `"taxonomy_revision": "rev8"`, `"taxonomy_revision": "rev999"`), "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.catalog != "" {
				semanticCLISeed(t, root, claimCLICatalog, tc.catalog)
			}
			semanticCLISeed(t, root, claimCLIEvidence, tc.evidence)
			semanticCLISeed(t, root, claimCLIGuide, tc.prose)
			semanticCLISeed(t, root, claimCLIExceptions, "exceptions: []\n")
			compareClaimCLIReference(t, interpreter, repoRoot, root, claimCLIObserver{observer, digest}, true, tc.wantCode)
			if tc.name == "unbound" {
				compareClaimCLIReference(t, interpreter, repoRoot, root, claimCLIObserver{observer, digest}, false, tc.wantCode)
			}
		})
	}
}

type claimCLIObserver struct{ path, digest string }

func compareClaimCLIReference(t *testing.T, interpreter, repoRoot, root string, observer claimCLIObserver, asJSON bool, expectedCode int) {
	t.Helper()
	var options []string
	if asJSON {
		options = []string{"--json"}
	}
	args := append([]string{"-B", "-c", claimCLIPython, root}, options...)
	cmd := exec.CommandContext(t.Context(), interpreter, args...) // #nosec G204 G702 -- Frozen interpreter, fixed reference module and temporary input root.
	cmd.Dir = repoRoot
	var wantOut, wantErr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &wantOut, &wantErr
	var wantCode int
	if err := cmd.Run(); err != nil {
		var exited *exec.ExitError
		if !errors.As(err, &exited) {
			t.Fatal(err)
		}
		wantCode = exited.ExitCode()
	}
	if wantCode != expectedCode || wantErr.Len() > 0 {
		t.Fatalf("reference fixture exit %d and stderr %q, want exit %d with no stderr", wantCode, wantErr.String(), expectedCode)
	}
	code, stdout, stderr := claimCLIRun(root, observer.path, observer.digest, options...)
	if code != wantCode || stderr != wantErr.String() {
		t.Errorf("Go exit %d and stderr %q, Python exit %d and stderr %q", code, stderr, wantCode, wantErr.String())
	}
	if asJSON {
		semanticCompareJSON(t, stdout, wantOut.String())
		return
	}
	if stdout != wantOut.String() {
		t.Errorf("Go stdout %q, Python stdout %q", stdout, wantOut.String())
	}
}
