package release

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func commandContextFixture(t *testing.T, f *releaseFixture) options {
	t.Helper()
	for key, value := range map[string]string{"GITHUB_REPOSITORY": f.identity.Repository, "GITHUB_WORKFLOW_REF": f.identity.WorkflowRef, "GITHUB_WORKFLOW_SHA": f.identity.WorkflowSHA, "GITHUB_RUN_ID": f.identity.RunID, "GITHUB_RUN_ATTEMPT": f.identity.RunAttempt} {
		t.Setenv(key, value)
	}
	checkout, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	f.identity.Repository = "OpenRAE/sdl"
	f.identity.WorkflowRef = "OpenRAE/sdl/.github/workflows/go-release.yml@refs/heads/go-cutover"
	f.profile.Repository = "OpenRAE/sdl"
	f.profile.Producers = []producer{{Issuer: "https://token.actions.githubusercontent.com", Repository: "OpenRAE/sdl", WorkflowRef: f.identity.WorkflowRef}}
	t.Setenv("GITHUB_REPOSITORY", f.identity.Repository)
	t.Setenv("GITHUB_WORKFLOW_REF", f.identity.WorkflowRef)
	return options{command: "verify", repo: checkout, sourceSHA: f.identity.SourceSHA, tag: f.identity.Tag, dist: f.dist, evidence: f.evidence}
}

func TestNativeCommandRefusesInvalidAuthorityBeforePublication(t *testing.T) {
	for _, kind := range []string{"identity", "release-id", "root", "profile", "repository", "tag", "policy", "build-sink", "build-source", "verify-index"} {
		t.Run(kind, func(t *testing.T) {
			f := nativeFixture(t)
			opts := commandContextFixture(t, f)
			want := invalidAuthorityCase(t, kind, f, &opts)
			status, err := operate(t.Context(), opts)
			if status != "" || failureCode(err) != want {
				t.Fatalf("status=%q, error=%v; want %s", status, err, want)
			}
		})
	}
}

func invalidAuthorityCase(t *testing.T, kind string, f *releaseFixture, opts *options) string {
	t.Helper()
	switch kind {
	case "identity":
		t.Setenv("GITHUB_WORKFLOW_SHA", "")
		return "release-identity-incomplete"
	case "release-id":
		opts.releaseID = "0"
		return "release-identity-incomplete"
	case "root":
		opts.repo = filepath.Join(t.TempDir(), "absent")
		return "release-path-unsafe"
	case "profile":
		opts.repo = t.TempDir()
		return "release-path-unsafe"
	case "repository":
		t.Setenv("GITHUB_REPOSITORY", "example/other")
		return "admission-run-identity-mismatch"
	case "tag":
		opts.tag = "v0.1.0"
		return "admission-release-tag-malformed"
	case "policy":
		opts.repo = t.TempDir()
		fixtureJSON(t, filepath.Join(opts.repo, profilePath), f.profile)
		return "release-policy-unavailable"
	case "build-sink":
		opts.command, opts.sink = buildOperation, filepath.Join(t.TempDir(), "handoff")
		return "admission-publication-output-unsafe"
	case "build-source":
		opts.command, opts.candidate = buildOperation, t.TempDir()
		opts.dist, opts.evidence = filepath.Join(t.TempDir(), "dist"), filepath.Join(t.TempDir(), "evidence")
		return "release-source-unavailable"
	default:
		writeFixture(t, filepath.Join(opts.evidence, indexFilename), []byte("{}"))
		return "admission-index-unsupported"
	}
}

func TestNativeCancelledCommandAndInvalidFlagsEmitNoAdmission(t *testing.T) {
	args := []string{"verify", "--source-sha", strings.Repeat("a", 40), "--release-tag", "implementations/go/v0.1.0", "--distribution-dir", "dist", "--evidence-dir", "evidence"}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var stdout, stderr bytes.Buffer
	if code := Run(ctx, args, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "cancelled") {
		t.Fatalf("cancelled command: status=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if code := Run(t.Context(), []string{"verify", "--unknown"}, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
		t.Fatalf("invalid flags: status=%d stdout=%q", code, stdout.String())
	}
}

func TestNativeProfileRefusesInvalidProducer(t *testing.T) {
	for _, kind := range []string{"schema", "producer"} {
		t.Run(kind, func(t *testing.T) {
			f := nativeFixture(t)
			if kind == "schema" {
				f.profile.Schema = "unknown"
			} else {
				f.profile.Producers[0].Issuer = "https://example.invalid"
			}
			dir := t.TempDir()
			fixtureJSON(t, filepath.Join(dir, profilePath), f.profile)
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			if _, checkErr := loadProfile(root); failureCode(checkErr) != "release-profile-invalid" {
				t.Fatalf("invalid profile accepted: %v", checkErr)
			}
		})
	}
}
