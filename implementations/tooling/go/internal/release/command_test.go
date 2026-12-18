package release

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestNativeCommandRefusalsHaveNoUsableOutput(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"verify"}, {"build"}} {
		var stdout, stderr bytes.Buffer
		if code := Run(t.Context(), args, &stdout, &stderr); code == 0 || stdout.Len() != 0 {
			t.Errorf("Run(%v)=%d, stdout=%q", args, code, stdout.String())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var stdout, stderr bytes.Buffer
	if code := Run(ctx, []string{"build"}, &stdout, &stderr); code == 0 || stdout.Len() != 0 {
		t.Errorf("cancelled Run=%d, %q", code, stdout.String())
	}
}

func TestNativeVerifierProcessCannotTurnFailureIntoAdmission(t *testing.T) {
	for _, tc := range []struct{ name, body, code string }{
		{"rejected", "exit 1", "verifier-rejected"},
		{"empty", "exit 0", ""},
		{"oversized", "i=0; while [ $i -lt 20000 ]; do printf '%0100d' 0; i=$((i+1)); done", "verifier-output-oversized"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "gh")
			writeFixture(t, file, []byte("#!/bin/sh\n"+tc.body+"\n"))
			if checkErr := os.Chmod(file, 0o700); checkErr != nil { // #nosec G302 -- This private verifier fixture must be executable.
				t.Fatal(checkErr)
			}
			_, err := runVerifierProcess(t.Context(), file, nil)
			if got := failureCode(err); got != tc.code {
				t.Errorf("code=%q; want %q", got, tc.code)
			}
		})
	}
}

func TestNativeIdentityReadsOnlyNamedContext(t *testing.T) {
	f := nativeFixture(t)
	env := map[string]string{"GITHUB_REPOSITORY": f.identity.Repository, "GITHUB_WORKFLOW_REF": f.identity.WorkflowRef, "GITHUB_WORKFLOW_SHA": f.identity.WorkflowSHA, "GITHUB_RUN_ID": "42", "GITHUB_RUN_ATTEMPT": "1", "GITHUB_SHA": strings.Repeat("d", 40), "GH_TOKEN": "private-sentinel"}
	read := func(name string) string { return env[name] }
	got, err := identityFromEnvironment(read, f.identity.SourceSHA, f.identity.Tag)
	if err != nil || got != f.identity {
		t.Fatalf("identity=%v, %v; want %v", got, err, f.identity)
	}
	for _, name := range []string{"GITHUB_REPOSITORY", "GITHUB_WORKFLOW_REF", "GITHUB_WORKFLOW_SHA", "GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT"} {
		value := env[name]
		delete(env, name)
		if _, checkErr := identityFromEnvironment(read, f.identity.SourceSHA, f.identity.Tag); failureCode(checkErr) != "release-identity-incomplete" {
			t.Errorf("missing %s: %v", name, checkErr)
		}
		env[name] = value
	}
}

func TestNativeVerifierReapsChildrenAfterSuccessfulExit(t *testing.T) {
	file := filepath.Join(t.TempDir(), "gh")
	writeFixture(t, file, []byte("#!/bin/sh\n/bin/sleep 30 >/dev/null 2>&1 &\nprintf '%s\\n' \"$!\"\n"))
	if checkErr := os.Chmod(file, 0o700); checkErr != nil {
		t.Fatal(checkErr)
	} // #nosec G302 -- This private process fixture must execute.
	data, err := runVerifierProcess(t.Context(), file, nil)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid < 2 {
		t.Fatalf("invalid fixture PID: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		stat, readErr := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat") // #nosec G304 -- Linux process state for the integer PID of this test's own child.
		if os.IsNotExist(readErr) {
			return
		}
		if fields := strings.Fields(string(stat)); len(fields) > 2 && fields[2] == "Z" {
			return
		}
		select {
		case <-deadline.C:
			t.Fatal("verifier left a running child")
		case <-tick.C:
		}
	}
}

func fixtureVerifiedReply(t *testing.T, f *releaseFixture, filename string) []byte {
	t.Helper()
	root := f.dist
	if strings.HasSuffix(filename, ".json") {
		root = f.evidence
	}
	data, err := os.ReadFile(filepath.Join(root, filename)) // #nosec G304 -- Fixture-selected basename under this test's own directories.
	if err != nil {
		t.Fatal(err)
	}
	statement := map[string]any{"predicateType": "https://slsa.dev/provenance/v1", "subject": []any{map[string]any{"name": filename, "digest": map[string]string{"sha256": digestBytes(data)}}}, "predicate": map[string]any{"buildDefinition": map[string]any{"resolvedDependencies": []any{map[string]any{"uri": "git+https://github.com/" + f.identity.Repository, "digest": map[string]string{"gitCommit": f.identity.SourceSHA}}}}, "runDetails": map[string]any{"metadata": map[string]string{"invocationId": "https://github.com/" + f.identity.Repository + "/actions/runs/42/attempts/1"}}}}
	result, err := json.Marshal([]any{map[string]any{"verificationResult": map[string]any{"signature": map[string]any{"certificate": validCertificate()}, "statement": statement}}})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestNativeVerifyCommandWritesOnlyACompletelyAdmittedHandoff(t *testing.T) {
	for _, mode := range []string{"complete", "missing-attestation", "stale-sink", "unwritable-sink", "cancelled"} {
		t.Run(mode, func(t *testing.T) { verifyCommandCase(t, mode) })
	}
}

func verifyCommandCase(t *testing.T, mode string) {
	t.Helper()
	f := nativeFixture(t)
	opts := options{dist: f.dist, evidence: f.evidence, sink: filepath.Join(t.TempDir(), "handoff")}
	if mode == "stale-sink" {
		writeFixture(t, opts.sink, []byte("original"))
	}
	if mode == "unwritable-sink" {
		opts.sink = filepath.Join(opts.sink, "absent", "handoff")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if mode == "cancelled" {
		cancel()
	}
	count := 0
	err := verifyReleaseUsing(ctx, opts, f.identity, f.profile, f.policy, func(_ context.Context, args []string) ([]byte, error) {
		count++
		if mode == "missing-attestation" && count == 6 {
			return nil, refuse("verifier-no-attestation")
		}
		return fixtureVerifiedReply(t, f, filepath.Base(args[2])), nil
	})
	if mode == "complete" {
		if err != nil || count != 6 {
			t.Fatalf("verify calls=%d, error=%v", count, err)
		}
		data, readErr := os.ReadFile(opts.sink) // #nosec G304 -- Test-owned handoff path.
		if readErr != nil || !bytes.HasPrefix(data, []byte("assets=")) {
			t.Fatalf("handoff=%q, %v", data, readErr)
		}
		return
	}
	if err == nil {
		t.Fatal("unsafe handoff accepted")
	}
	checkFailedHandoff(t, opts.sink, mode)
}

func checkFailedHandoff(t *testing.T, sink, mode string) {
	t.Helper()
	data, err := os.ReadFile(sink) // #nosec G304 -- Test-owned output path.
	if mode == "stale-sink" {
		if err != nil || string(data) != "original" {
			t.Fatalf("existing handoff replaced: %q, %v", data, err)
		}
	} else if !os.IsNotExist(err) {
		t.Fatalf("failure left handoff: %q, %v", data, err)
	}
}

type failedReleaseWriter struct{}

func (failedReleaseWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestNativeCommandSeparatesRefusalsDefectsAndWriteErrors(t *testing.T) {
	args := []string{"verify", "--source-sha", strings.Repeat("a", 40), "--release-tag", "implementations/go/v0.1.0", "--distribution-dir", "dist", "--evidence-dir", "evidence"}
	for _, tc := range []struct {
		name string
		err  error
		code int
	}{{"refusal", refuse("release-output-unavailable"), 1}, {"defect", errors.New("private diagnostic sentinel"), 70}, {"success", nil, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), args, &stdout, &stderr, func(context.Context, options) (string, error) { return "admitted", tc.err })
			if code != tc.code || tc.err != nil && stdout.Len() != 0 || strings.Contains(stderr.String(), "private diagnostic sentinel") {
				t.Fatalf("status=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
		})
	}
	if code := run(t.Context(), args, failedReleaseWriter{}, io.Discard, func(context.Context, options) (string, error) { return "admitted", nil }); code != 1 {
		t.Errorf("write failure status=%d", code)
	}
}
