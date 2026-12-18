package verification

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQualificationRefusesMissingReportDespitePassingTest(t *testing.T) {
	root := ciFixture(t)
	bin := t.TempDir()
	write(t, bin, "go", "#!/bin/sh\nprintf '%s\\n' '{\"Action\":\"run\",\"Package\":\"fixture/install\",\"Test\":\"TestLocalInstallationQualification\"}' '{\"Action\":\"pass\",\"Package\":\"fixture/install\",\"Test\":\"TestLocalInstallationQualification\"}'\n")
	if err := os.Chmod(filepath.Join(bin, "go"), 0o700); err != nil { // #nosec G302 -- This isolated test command must be owner-executable.
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	got := invokeArgs(t, []string{laneQualifyInstall, "-repo-root", root, "-output-dir", t.TempDir()})
	stage := expectStageAny(t, got, laneQualifyInstall)
	if stage.ExitCode == 0 || got.ExitCode != 1 {
		t.Fatal("qualification passed without its retained report")
	}
}

func TestProofLaneRetainsNativeMachineReport(t *testing.T) {
	for _, outcome := range []string{"report", "missing", "invalid"} {
		t.Run(outcome, func(t *testing.T) { checkProofReport(t, outcome) })
	}
}

func checkProofReport(t *testing.T, outcome string) {
	t.Helper()
	root := ciFixture(t)
	bin := t.TempDir()
	report := "{\"build\":{},\"result\":{\"outcome\":\"passed\"}}\n"
	action := "printf '%s' '" + report + "' > \"$output\"\n"
	if outcome == "missing" {
		action = ""
	}
	if outcome == "invalid" {
		action = "printf '{' > \"$output\"\n"
	}
	write(t, bin, "go", `#!/bin/sh
set -eu
[ "$1" = build ] && [ "$2" = -o ]
cat > "${3}prooftool" <<'PROOF'
#!/bin/sh
set -eu
[ "$1" = --repo-root ]; shift 2
[ "$1" = proof ] && [ "$2" = check ]; shift 2
[ "$1" = --build-record ] && [ "$2" = fixture.json ]; shift 2
[ "$1" = --build-record-sha256 ] && [ "${#2}" = 64 ]; shift 2
[ "$1" = --output ]; output="$2"; shift 2
[ "$#" = 0 ]
`+action+`printf '%s\n' 'participant-opacity-proof: verified'
PROOF
chmod 700 "${3}prooftool"
`)
	if err := os.Chmod(filepath.Join(bin, "go"), 0o700); err != nil { // #nosec G302 -- This private build fixture models the real stdout/file contract.
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	got := invokeArgs(t, []string{laneOpacityProof, "-repo-root", root, "-output-dir", t.TempDir(), "--", "--build-record", "fixture.json", "--build-record-sha256", strings.Repeat("a", 64)})
	if outcome != "report" {
		expectStage(t, got, "prooftool", statusError)
		return
	}
	stage := expectStage(t, got, "prooftool", statusPassed)
	if len(stage.Artifacts) != 1 {
		t.Fatal("native machine report was discarded")
	}
	data, err := os.ReadFile(stage.Artifacts[0]) // #nosec G304 G703 -- The graph returned the private synthetic report requested by this test.
	if err != nil || string(data) != report {
		t.Fatal("native report bytes changed", err)
	}
}

func TestProofQualificationRequiresCompleteEvidenceDespitePassingTest(t *testing.T) {
	for _, defect := range []string{"none", "skipped case", "failed preflight", "missing egress", "empty report", "null cases", "wrong key case"} {
		t.Run(defect, func(t *testing.T) { checkProofQualificationEvidence(t, defect) })
	}
}

func checkProofQualificationEvidence(t *testing.T, defect string) {
	t.Helper()
	root := ciFixture(t)
	record := map[string]any{
		"not_run_cases":      map[string]string{},
		"real_proof_closure": map[string]any{"preflight": map[string]string{"outcome": statusPassed}},
		"passed_cases":       []string{"T11-egress-denied-admission"},
	}
	switch defect {
	case "skipped case":
		record["not_run_cases"] = map[string]string{"T11-egress-denied-admission": "namespace unavailable"}
	case "failed preflight":
		record["real_proof_closure"] = map[string]any{"preflight": map[string]string{"outcome": statusFailed}}
	case "missing egress":
		record["passed_cases"] = []string{"another-case"}
	case "empty report":
		record = map[string]any{}
	case "null cases":
		record["not_run_cases"] = nil
	case "wrong key case":
		record["REAL_PROOF_CLOSURE"] = record["real_proof_closure"]
		delete(record, "real_proof_closure")
	}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	write(t, bin, "go.report", string(data))
	write(t, bin, "go", `#!/bin/sh
set -eu
if [ "$1" = build ]; then exit 0; fi
cp -- "$0.report" "$RAES_GO_QUALIFICATION_OUTPUT"
printf '%s\n' '{"Action":"run","Package":"fixture/install","Test":"TestProofInputQualification"}' '{"Action":"pass","Package":"fixture/install","Test":"TestProofInputQualification"}'
`)
	if modeErr := os.Chmod(filepath.Join(bin, "go"), 0o700); modeErr != nil { // #nosec G302 -- This private test command models a passed qualification with controlled report contents.
		t.Fatal(modeErr)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	got := invokeArgs(t, []string{laneQualifyProof, "-repo-root", root, "-output-dir", t.TempDir()})
	want := statusFailed
	if defect == "none" {
		want = statusPassed
	}
	stage := expectStage(t, got, laneQualifyProof, want)
	if (got.ExitCode == 0) != (defect == "none") {
		t.Fatal("qualification verdict ignored completion evidence")
	}
	if len(stage.Artifacts) != 1 {
		t.Fatal("qualification discarded the report needed to explain its verdict")
	}
	retained, err := os.ReadFile(stage.Artifacts[0]) // #nosec G304 G703 -- The graph returned the private synthetic report produced by this fixture.
	if err != nil || !bytes.Equal(retained, data) {
		t.Fatal("qualification report bytes changed", err)
	}
}
