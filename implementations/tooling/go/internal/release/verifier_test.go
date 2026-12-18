package release

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func tContext() context.Context { return context.Background() }

func verifierPayload(t *testing.T, cert map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal([]any{map[string]any{"verificationResult": map[string]any{"signature": map[string]any{"certificate": cert}}}})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func validCertificate() map[string]any {
	return map[string]any{"issuer": "https://token.actions.githubusercontent.com", "sourceRepositoryURI": "https://github.com/OpenRAE/rae", "buildSignerURI": "https://github.com/OpenRAE/rae/.github/workflows/go-release.yml@refs/heads/go-cutover"}
}

func TestNativeVerifiedStatementBindsCandidateRunAndSubject(t *testing.T) {
	f := nativeFixture(t)
	record := f.index.Subjects[0].File
	statement := map[string]any{"predicateType": "https://slsa.dev/provenance/v1", "subject": []any{map[string]any{"name": record.Filename, "digest": map[string]string{"sha256": record.SHA256}}}, "predicate": map[string]any{"buildDefinition": map[string]any{"resolvedDependencies": []any{map[string]any{"uri": "git+https://github.com/" + f.identity.Repository, "digest": map[string]string{"gitCommit": f.identity.SourceSHA}}}}, "runDetails": map[string]any{"metadata": map[string]string{"invocationId": "https://github.com/" + f.identity.Repository + "/actions/runs/42/attempts/1"}}}}
	encode := func() []byte {
		t.Helper()
		data, err := json.Marshal([]any{map[string]any{"verificationResult": map[string]any{"statement": statement}}})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if checkErr := verifyStatement(encode(), f.identity, record); checkErr != nil {
		t.Fatal(checkErr)
	}
	for _, field := range []string{"source", "attempt", "subject"} {
		t.Run(field, func(t *testing.T) {
			expected := f.identity
			asset := record
			switch field {
			case "source":
				expected.SourceSHA = strings.Repeat("d", 40)
			case "attempt":
				expected.RunAttempt = "2"
			case "subject":
				asset.SHA256 = strings.Repeat("d", 64)
			}
			if checkErr := verifyStatement(encode(), expected, asset); checkErr == nil {
				t.Error("foreign statement accepted")
			}
		})
	}
}

func TestNativeVerifierRefusalCodes(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		data       []byte
	}{
		{"empty", "verifier-no-attestation", []byte(`[]`)},
		{"malformed", "verifier-output-unparsable", []byte(`not json`)},
		{"multiple", "verifier-ambiguous-attestation", []byte(`[{},{}]`)},
		{"certificate", "verifier-identity-absent", []byte(`[{}]`)},
		{"large", "verifier-output-oversized", []byte(strings.Repeat(" ", 1024*1024+1))},
		{"integer", "verifier-output-unparsable", []byte(`[{"n":` + strings.Repeat("1", 4301) + `}]`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseVerifier(tc.data)
			if got := failureCode(err); got != tc.code {
				t.Errorf("code=%q; want %q", got, tc.code)
			}
		})
	}
	cert := validCertificate()
	p, err := parseVerifier(verifierPayload(t, cert))
	if err != nil || p.Repository != "OpenRAE/rae" {
		t.Fatalf("producer=%v, %v", p, err)
	}
	cert["sourceRepositoryURI"] = "https://foreign.example/OpenRAE/rae"
	_, err = parseVerifier(verifierPayload(t, cert))
	if got := failureCode(err); got != "verifier-identity-untrusted-host" {
		t.Errorf("code=%q", got)
	}
}

func TestNativeVerifierPinsSourceAndSigner(t *testing.T) {
	f := nativeFixture(t)
	args := verifyArguments("/tmp/a b;unused", f.identity, "OpenRAE/rae/.github/workflows/go-release.yml")
	want := []string{"attestation", "verify", "/tmp/a b;unused", "--repo", "OpenRAE/rae", "--signer-workflow", "OpenRAE/rae/.github/workflows/go-release.yml", "--source-digest", f.identity.WorkflowSHA, "--signer-digest", f.identity.WorkflowSHA, "--format", "json"}
	if diff := cmp.Diff(want, args); diff != "" {
		t.Errorf("arguments differ (-want +got):\n%s", diff)
	}
}
