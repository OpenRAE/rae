package release

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestNativeVerifierMatchesFrozenPythonReference(t *testing.T) {
	python := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if python == "" {
		t.Skip("requires the explicit frozen reference interpreter")
	}
	python, err := filepath.Abs(python)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	valid := string(verifierPayload(t, validCertificate()))
	cases := []string{valid, "[]", "{}", "null", "\"text\"", "not json", "[{},{}]", "[{}]", "[{\"n\":" + strings.Repeat("1", 4301) + "}]"}
	for _, field := range []string{"issuer", "sourceRepositoryURI", "buildSignerURI"} {
		cert := validCertificate()
		cert[field] = 5
		cases = append(cases, string(verifierPayload(t, cert)))
	}
	input, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	script := `import json,sys
from tools.release_evidence_verifier import parse_verifier_output,VerifierError
results=[]
for value in json.load(sys.stdin):
 try:
  p=parse_verifier_output(value)
  results.append({"code":"","producer":{"issuer":p.issuer,"repository":p.repository,"workflow_ref":p.workflow_ref}})
 except VerifierError as e:
  results.append({"code":e.code,"producer":None})
print(json.dumps(results))
`
	cmd := exec.CommandContext(t.Context(), python, "-c", script) // #nosec G204 G702 -- Explicit frozen reference interpreter; fixed test-only script, no shell.
	cmd.Dir = root
	cmd.Env = append(releaseEnvironment(false), "PYTHONPATH="+root)
	cmd.Stdin = bytes.NewReader(input)
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		Code     string    `json:"code"`
		Producer *producer `json:"producer"`
	}
	var reference []result
	if checkErr := json.Unmarshal(output, &reference); checkErr != nil {
		t.Fatal(checkErr)
	}
	actual := []result{}
	for _, input := range cases {
		p, err := parseVerifier([]byte(input))
		entry := result{Code: failureCode(err)}
		if err == nil {
			entry.Producer = &p
		}
		actual = append(actual, entry)
	}
	if diff := cmp.Diff(reference, actual); diff != "" {
		t.Errorf("reference differs (-want +got):\n%s", diff)
	}
}
