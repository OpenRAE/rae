package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
