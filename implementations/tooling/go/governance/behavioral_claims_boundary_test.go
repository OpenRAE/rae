package governance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func TestBehavioralClaimsObserverOutputLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	bounded := observationOutput{limit: 4, cancel: cancel}
	// This reader exposes no optimized copy method. If the destination embeds
	// bytes.Buffer, io.Copy can call ReadFrom and bypass the bounded Write.
	source := struct{ io.Reader }{Reader: strings.NewReader("five!")}
	_, err := io.Copy(&bounded, source)
	if err == nil || !bounded.overflow || ctx.Err() == nil || bounded.buffer.Len() > bounded.limit {
		t.Fatalf("copy returned %v, overflow %v, cancellation %v, received %d bytes", err, bounded.overflow, ctx.Err(), bounded.buffer.Len())
	}
}

const claimTestBinding = `{"taxonomy_id":"raes-behavioral-relations","taxonomy_revision":"rev8",` +
	`"relation_id":"bounded-probe-success","subject":"Named backend fixture cases",` +
	`"left_carrier_ref":"backend-target:stub","right_carrier_ref":"backend-profile:provisioning-only",` +
	`"observation_projection_ref":"backend-conformance-case-report","observation_projection_revision":"rev1",` +
	`"quantifier_scope":"finite-cases","evidence_scope":"finite","evidence_boundary":"Only the two named fixture cases.",` +
	`"assurance_status":"tested","evidence_refs":["conformance-case:manifest:valid"],` +
	`"limitations":["Unexecuted inputs are outside the evidence boundary."],` +
	`"explicit_non_claims":["Does not establish trace equivalence or bisimulation."]}`

const claimTestBindRefusal = `printf '%s\n' "{\"version\":1,\"operation\":\"check-claim-binding\",\"refusal\":{\"code\":\"behavioral-claim-mismatch\",\"message\":\"binding does not resolve\",\"diagnostics\":[]}}"`

const claimTestBindAccepted = `printf '%s\n' '{"version":1,"operation":"check-claim-binding","result":{}}'`

func claimTestBothOperations(reply string) string {
	return `case "$request" in` + "\n" +
		`  *'"check-relation-catalog"'*) ` + claimTestAcceptCatalog + " ;;\n" +
		`  *'"check-claim-binding"'*) ` + reply + " ;;\n" +
		"  *) exit 98 ;;\nesac"
}

func TestBehavioralClaimsStructuredReference(t *testing.T) {
	const validPath = "contracts/fixtures/formal-analysis/example/valid/reference.json"
	const invalidPath = "contracts/fixtures/formal-analysis/example/invalid/negative.json"
	const profile = `{"schema_version":"behavioral-relation-profile/v1",`
	const analysis = `{"schema_version":"participant-opacity-analysis-evidence/v1",`
	const model = `{"schema_version":"participant-opacity-model-check-evidence/v1",`
	const coordinates = `"taxonomy_id":"raes-behavioral-relations","taxonomy_revision":"rev8","relation_id":"participant-predicate-opacity",`
	for _, tc := range []struct {
		name, path, text, bindingReply string
		want                           bool
	}{
		{"valid", validPath, `{"claim":` + claimTestBinding + `}`, claimTestBindAccepted, false},
		{"invalid-fixture-not-a-claim", invalidPath, claimTestBinding, claimTestBindRefusal, false},
		{"valid-fixture-is-a-claim", validPath, claimTestBinding, claimTestBindRefusal, true},
		{"profile-envelope", validPath, profile + coordinates + `"claim":` + claimTestBinding + `}`, claimTestBindRefusal, true},
		{"analysis-envelope", validPath, analysis + coordinates + `"claim":` + claimTestBinding + `}`, claimTestBindRefusal, true},
		{"model-envelope", validPath, model + coordinates + `"claim":` + claimTestBinding + `}`, claimTestBindRefusal, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := claimTestRequest(t, claimTestBothOperations(tc.bindingReply))
			testWrite(t, request.Root, tc.path, []byte(tc.text))
			if tc.want {
				checkClaimTestReport(t, request, claimTestFinding(tc.path, claimTestBadClaim, "behavioral claim binding is invalid: binding does not resolve"))
				return
			}
			checkClaimTestReport(t, request)
		})
	}
}

// Matches test_issue_1678_sweep_t.py's undecodable JSON regression.
func TestBehavioralClaimsJSONLimitsReference(t *testing.T) {
	const path = "docs/evidence.json"
	for _, tc := range []struct{ name, document string }{
		{"digit-limit", `{"claim":` + claimTestBinding + `,"schema_version":` + strings.Repeat("1", 5000) + `}`},
		{"nesting", `{"claim":` + claimTestBinding + `,"value":` + strings.Repeat("[", 100_000) + strings.Repeat("]", 100_000) + `}`},
		{"syntax-keeps-text-scan", `{"claim":` + claimTestBinding + `, "prose":"The systems are trace equivalent."`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := claimTestRequest(t, claimTestBothOperations("exit 95"))
			testWrite(t, request.Root, path, []byte(tc.document))
			if tc.name == "syntax-keeps-text-scan" {
				checkClaimTestReport(t, request, claimTestPositive(path, "are trace equivalent", "trace-equivalence"))
				return
			}
			checkClaimTestReport(t, request)
		})
	}
}

// Exercises the numbered depth-first walker regression at the checker boundary.
func TestBehavioralClaimsJSONWalkerReference(t *testing.T) {
	log := filepath.Join(t.TempDir(), "requests")
	observer := `printf '%s\n' "$request" >> '` + strings.ReplaceAll(log, "'", "'\"'\"'") + "'\n" + claimTestBothOperations(claimTestBindAccepted)
	request := claimTestRequest(t, observer)
	binding := func(subject, tail string) string {
		return strings.TrimSuffix(strings.Replace(claimTestBinding, "Named backend fixture cases", subject, 1), "}") + tail + "}"
	}
	child := binding("Child", "")
	otherwise := binding("Otherwise", "")
	parent := binding("Parent", `,"nested":[`+child+`]`)
	deep := strings.Repeat(`{"child":`, 5000) + binding("Deep", "") + strings.Repeat("}", 5000)
	document := `{"z":[` + parent + `,` + deep + `],"a":` + otherwise + `}`
	testWrite(t, request.Root, "docs/evidence.json", []byte(document))
	checkClaimTestReport(t, request)
	if diff := cmp.Diff([]string{"Parent", "Child", "Deep", "Otherwise"}, claimObserverSubjects(t, log)); diff != "" {
		t.Errorf("depth-first input order (-want +got):\n%s", diff)
	}
}

func claimObserverSubjects(t *testing.T, log string) []string {
	t.Helper()
	file, err := os.Open(log) // #nosec G304 -- The observer writes the log in this test's private directory.
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	decoder := json.NewDecoder(file)
	var subjects []string
	for decoder.More() {
		var observed struct {
			Operation string `json:"operation"`
			Input     struct {
				Document []byte `json:"document"`
			} `json:"input"`
		}
		if decodeErr := decoder.Decode(&observed); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		if observed.Operation != "check-claim-binding" {
			continue
		}
		var claim struct {
			Subject string `json:"subject"`
		}
		if decodeErr := json.Unmarshal(observed.Input.Document, &claim); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		subjects = append(subjects, claim.Subject)
	}
	return subjects
}

func TestBehavioralClaimsCatalogFailureReference(t *testing.T) {
	t.Run("unreadable-catalog-stops-scan", func(t *testing.T) {
		request := claimTestRequest(t, "exit 97")
		path := filepath.Join(request.Root, claimTestCatalog)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		testWrite(t, request.Root, claimTestTextPath, []byte("The systems are trace equivalent."))
		message := fmt.Sprintf("cannot load governed catalog: [Errno 2] No such file or directory: '%s'", path)
		checkClaimTestReport(t, request, claimTestFinding(claimTestCatalog, claimTestBadCatalog, message))
	})
	t.Run("catalog-refusal-stops-scan", func(t *testing.T) {
		observer := `printf '%s\n' '{"version":1,"operation":"check-relation-catalog","refusal":{"code":"invalid-input","message":"the catalog is invalid","diagnostics":[]}}'`
		request := claimTestRequest(t, observer)
		testWrite(t, request.Root, claimTestTextPath, []byte("The systems are trace equivalent."))
		checkClaimTestReport(t, request, claimTestFinding(claimTestCatalog, claimTestBadCatalog, "cannot load governed catalog: the catalog is invalid"))
	})
	t.Run("catalog-loader-defect-is-operational", func(t *testing.T) {
		request := claimTestRequest(t, "exit 97")
		report, err := CheckResearch(t.Context(), request)
		if err == nil || len(report.Findings) != 0 {
			t.Errorf("catalog loader failure yielded report %+v and error %v", report, err)
		}
	})
	t.Run("fifo-refused-without-blocking", func(t *testing.T) {
		request := claimTestRequest(t, "exit 97")
		path := filepath.Join(request.Root, claimTestCatalog)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		report, err := CheckResearch(ctx, request)
		if ctx.Err() != nil || err != nil || len(report.Findings) != 1 || report.Findings[0].RuleID != claimTestBadCatalog {
			t.Errorf("FIFO refusal = report %+v, error %v, context %v", report, err, ctx.Err())
		}
	})
}

func TestBehavioralClaimsObserverFailure(t *testing.T) {
	for _, tc := range []struct{ name, response string }{
		{"wrong-version", `{"version":2,"operation":"check-relation-catalog","result":{}}`},
		{"wrong-operation", `{"version":1,"operation":"check-claim-binding","result":{}}`},
		{"duplicate-member", `{"version":1,"version":1,"operation":"check-relation-catalog","result":{}}`},
		{"unknown-member", `{"version":1,"operation":"check-relation-catalog","result":{},"unexpected":{}}`},
		{"missing-result", `{"version":1,"operation":"check-relation-catalog"}`},
		{"truncated-value", `{"version":1,"operation":"check-relation-catalog","result":`},
		{"trailing-value", `{"version":1,"operation":"check-relation-catalog","result":{}} {}`},
		{"both-outcomes", `{"version":1,"operation":"check-relation-catalog","result":{},"refusal":{"code":"refused","message":"refused","diagnostics":[]}}`},
		{"invalid-refusal", `{"version":1,"operation":"check-relation-catalog","refusal":{"code":"refused","message":"refused","diagnostics":null}}`},
		{"unexpected-result-field", `{"version":1,"operation":"check-relation-catalog","result":{"extra":true}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := claimTestRequest(t, `printf '%s\n' '`+tc.response+`'`)
			if report, err := CheckResearch(t.Context(), request); err == nil || len(report.Findings) > 0 {
				t.Errorf("invalid observer response yielded report %+v and error %v", report, err)
			}
		})
	}
	t.Run("stderr", func(t *testing.T) {
		request := claimTestRequest(t, claimTestAcceptCatalog+"\nprintf '%s\\n' unexpected >&2")
		if report, err := CheckResearch(t.Context(), request); err == nil || len(report.Findings) != 0 {
			t.Errorf("observer stderr yielded report %+v and error %v", report, err)
		}
	})
	t.Run("digest-mismatch", func(t *testing.T) {
		request := claimTestRequest(t, claimTestAcceptCatalog)
		request.ObserverSHA256 = strings.Repeat("0", 64)
		if report, err := CheckResearch(t.Context(), request); err == nil || len(report.Findings) != 0 {
			t.Errorf("observer digest mismatch yielded report %+v and error %v", report, err)
		}
	})
	t.Run("cleared-environment", func(t *testing.T) {
		t.Setenv("RAES_TEST_OBSERVER_SENTINEL", "caller-only")
		request := claimTestRequest(t, `test -z "${RAES_TEST_OBSERVER_SENTINEL-}" || exit 96`+"\n"+claimTestAcceptCatalog)
		checkClaimTestReport(t, request)
	})
	t.Run("cancel-process", func(t *testing.T) {
		request := claimTestRequest(t, "exec /bin/sleep 600")
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		if _, err := CheckResearch(ctx, request); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("cancelled observer = %v, want context deadline exceeded", err)
		}
	})
}
