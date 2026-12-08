package acquire

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

const fakeHeader = "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then\n"

// fakeCurl installs a fake client. version is the --version script body;
// transfer is the transfer script body, run with "$out" set to the output path.
func fakeCurl(t *testing.T, version, transfer string) string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "record")
	script := fakeHeader + version + "\nfi\n" +
		"out=''\nprev=''\nfor a in \"$@\"; do if [ \"$prev\" = \"--output\" ]; then out=\"$a\"; fi; prev=\"$a\"; done\n" +
		"printf '%s\\n' \"$@\" > " + record + ".argv\nenv > " + record + ".env\ncat > " + record + ".stdin\n" +
		transfer + "\n"
	path := filepath.Join(dir, "curl")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { // #nosec G306 -- The fake client must be executable; only the owner has access.
		t.Fatal(err)
	}
	previous := curlExecutable
	curlExecutable = path
	t.Cleanup(func() { curlExecutable = previous })
	return record
}

const goodVersion = "echo 'curl 8.5.0 (x86_64-pc-linux-gnu)'; exit 0"

func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestArgumentsAreFixedAndBounded(t *testing.T) {
	args, deadline, err := transferSpec{url: "https://example.test/a", output: "/tmp/o", maxBytes: 10, budget: Generic}.arguments()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--disable", "--silent", "--show-error", "--fail", "--location", "--proto", "=https", "--proto-redir", "=https",
		"--http1.1", "--max-redirs", "5", "--retry", "2", "--retry-delay", "1", "--retry-max-time", "15", "--connect-timeout", "5",
		"--max-time", "30", "--max-filesize", "10", "--output", "/tmp/o", "https://example.test/a"}
	if diff := cmp.Diff(want, args); diff != "" {
		t.Errorf("generic arguments (-want +got):\n%s", diff)
	}
	if deadline != 30 {
		t.Errorf("deadline = %d, want 30", deadline)
	}
	for _, forbidden := range []string{"--insecure", "-k", "--location-trusted", "--retry-all-errors", "--http2"} {
		if strings.Contains(strings.Join(args, " "), forbidden+" ") {
			t.Errorf("arguments contain %s", forbidden)
		}
	}
}

func TestLargeArgumentsUseTheLargeBudget(t *testing.T) {
	args, deadline, err := transferSpec{url: "https://example.test/a", output: "o", maxBytes: maxLargeBytes, budget: Large, caCert: "ca.pem"}.arguments()
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, part := range []string{"--retry-delay 5", "--retry-max-time 120", "--connect-timeout 15", "--max-time 3600",
		"--max-filesize 2147483648", "--speed-limit 65536 --speed-time 120", "--cacert ca.pem --output o"} {
		if !strings.Contains(joined, part) {
			t.Errorf("large arguments %q lack %q", joined, part)
		}
	}
	if deadline != 3600 {
		t.Errorf("deadline = %d, want 3600", deadline)
	}
	if limits := budgetLimits(Large); limits.maxTime+limits.wallGrace != 3750 || limits.wallGrace <= limits.retryMaxTime {
		t.Errorf("large wall budget = %+v, want 3750 seconds with grace above the retry window", limits)
	}
}

func TestArgumentsRefuseOutOfContractRequests(t *testing.T) {
	tests := map[string]struct {
		spec transferSpec
		want string
	}{
		"http":       {transferSpec{url: "http://example.test/a", maxBytes: 1}, "curl transfer requires a credential-free HTTPS URL"},
		"userinfo":   {transferSpec{url: "https://user:pw@example.test/a", maxBytes: 1}, "curl transfer requires a credential-free HTTPS URL"}, // #nosec G101 -- A fake credential that the refusal test needs.
		"file":       {transferSpec{url: "file:///etc/passwd", maxBytes: 1}, "curl transfer requires a credential-free HTTPS URL"},
		"no host":    {transferSpec{url: "https:///a", maxBytes: 1}, "curl transfer requires a credential-free HTTPS URL"},
		"zero bytes": {transferSpec{url: "https://example.test/a", maxBytes: 0}, "curl transfer size limit is outside the generic artifact budget"},
		"too large":  {transferSpec{url: "https://example.test/a", maxBytes: maxGenericBytes + 1}, "curl transfer size limit is outside the generic artifact budget"},
		"deadline":   {transferSpec{url: "https://example.test/a", maxBytes: 1, deadline: 31}, "curl transfer deadline must be between 1 and 30 seconds"},
		"negative":   {transferSpec{url: "https://example.test/a", maxBytes: 1, deadline: -1}, "curl transfer deadline must be between 1 and 30 seconds"},
		"large size": {transferSpec{url: "https://example.test/a", maxBytes: maxLargeBytes + 1, budget: Large}, "curl transfer size limit is outside the large-object artifact budget"},
		"large time": {transferSpec{url: "https://example.test/a", maxBytes: 1, deadline: 3601, budget: Large}, "curl transfer deadline must be between 1 and 3600 seconds"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, _, err := tc.spec.arguments()
			if err == nil || err.Error() != tc.want {
				t.Fatalf("arguments() error = %v, want %q", err, tc.want)
			}
			if category, _ := fault.CategoryOf(err); category != fault.InvalidInput {
				t.Errorf("category = %v, want invalid input", category)
			}
		})
	}
}

func TestExitCodesHaveStableReasons(t *testing.T) {
	tests := map[int]string{63: "curl-size-limit-enforced", 60: "curl-tls-rejected", 35: "curl-tls-rejected", 91: "curl-tls-rejected",
		28: "curl-transfer-deadline", 1: "curl-transfer-failed", 56: "curl-transfer-failed"}
	for code, want := range tests {
		if got := exitReason(code); got != want {
			t.Errorf("exitReason(%d) = %q, want %q", code, got, want)
		}
	}
}

func TestVersionFloor(t *testing.T) {
	tests := map[string]bool{"curl 8.3.0": false, "curl 8.4.0": true, "curl 8.5.0-2ubuntu": true, "curl 9.0.0": true,
		"curl 7.99.99": false, "garbage": false, "curl 8.4": false}
	for banner, want := range tests {
		if got := supportedVersion(banner); got != want {
			t.Errorf("supportedVersion(%q) = %v, want %v", banner, got, want)
		}
	}
}

func TestTransferOutcomesRemoveFailedOutput(t *testing.T) {
	tests := map[string]struct {
		script string
		want   string
	}{
		"qualified":     {"printf abc > \"$out\"; exit 0", reasonQualified},
		"size enforced": {"printf abc > \"$out\"; exit 63", "curl-size-limit-enforced"},
		"tls":           {"printf abc > \"$out\"; exit 60", "curl-tls-rejected"},
		"deadline":      {"exit 28", "curl-transfer-deadline"},
		"failed":        {"printf abc > \"$out\"; exit 7", "curl-transfer-failed"},
		"bypassed":      {"printf abcdef > \"$out\"; exit 0", "curl-size-limit-bypassed"},
		"symlink":       {"ln -s /etc/hostname \"$out\"; exit 0", "curl-size-limit-bypassed"},
		"missing":       {"exit 0", "curl-size-limit-bypassed"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			fakeCurl(t, goodVersion, tc.script)
			output := filepath.Join(t.TempDir(), "raw")
			got, err := transfer(context.Background(), transferSpec{url: "https://example.test/a", output: output, maxBytes: 3, budget: Generic})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("transfer() = %q, want %q", got, tc.want)
			}
			_, statErr := os.Lstat(output)
			if exists := statErr == nil; exists != (tc.want == reasonQualified) {
				t.Errorf("output exists = %v after %q", exists, got)
			}
		})
	}
}

func TestTransferUsesClosedInputAndMinimalEnvironment(t *testing.T) {
	record := fakeCurl(t, goodVersion, "printf abc > \"$out\"")
	output := filepath.Join(t.TempDir(), "raw")
	if _, err := transfer(context.Background(), transferSpec{url: "https://example.test/a", output: output, maxBytes: 3, budget: Generic}); err != nil {
		t.Fatal(err)
	}
	stdin, err := os.ReadFile(record + ".stdin") // #nosec G304 -- The fake client's record in this test's private temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	if len(stdin) != 0 {
		t.Errorf("stdin = %q, want closed input", stdin)
	}
	env, err := os.ReadFile(record + ".env") // #nosec G304 -- The fake client's record in this test's private temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(env)), "\n") {
		name, _, _ := strings.Cut(line, "=")
		if name != "LC_ALL" && name != "LANG" && name != "PATH" && name != "PWD" && name != "SHLVL" && name != "_" {
			t.Errorf("environment leaks %s", name)
		}
	}
}

func TestTransferWallDeadline(t *testing.T) {
	fakeCurl(t, goodVersion, "sleep 5")
	output := filepath.Join(t.TempDir(), "raw")
	got, err := transfer(context.Background(), transferSpec{url: "https://example.test/a", output: output, maxBytes: 3, budget: Generic, wall: 100 * time.Millisecond})
	if err != nil || got != "curl-wall-deadline" {
		t.Errorf("transfer() = %q, %v; want curl-wall-deadline", got, err)
	}
}

func TestTransferUnavailableClient(t *testing.T) {
	previous := curlExecutable
	curlExecutable = filepath.Join(t.TempDir(), "absent")
	t.Cleanup(func() { curlExecutable = previous })
	got, err := transfer(context.Background(), transferSpec{url: "https://example.test/a", output: filepath.Join(t.TempDir(), "o"), maxBytes: 3, budget: Generic})
	if err != nil || got != reasonUnavailable {
		t.Errorf("transfer() = %q, %v; want %s", got, err, reasonUnavailable)
	}
}

func TestPreflightFailures(t *testing.T) {
	tests := map[string]struct {
		version string
		want    string
	}{
		"exit":                {"echo 'curl 8.5.0'; exit 2", reasonUnavailable},
		"old":                 {"echo 'curl 8.3.0'; exit 0", "curl-version-inadequate"},
		"not text":            {"printf 'curl 8.5.0 \\377\\n'; exit 0", "curl-version-inadequate"},
		"not text and failed": {"printf '\\377'; exit 3", "curl-version-inadequate"},
		"stderr only":         {"echo 'curl 8.5.0' >&2; exit 0", "curl-version-inadequate"},
		"too long":            {"echo 'curl 8.5.0'; head -c 9000 /dev/zero | tr '\\0' a; exit 0", "curl-version-inadequate"},
		"ok":                  {goodVersion, ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			fakeCurl(t, tc.version, "exit 0")
			got, err := preflight(context.Background())
			if err != nil || got != tc.want {
				t.Errorf("preflight() = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestBytesAdmitsALocalInputWithoutTheNetwork(t *testing.T) {
	previous := curlExecutable
	curlExecutable = filepath.Join(t.TempDir(), "absent")
	t.Cleanup(func() { curlExecutable = previous })
	data := []byte("reviewed bytes")
	local := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(local, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Bytes(context.Background(), Request{ArtifactID: "tool", URL: "https://example.test/a", SHA256: digestOf(data), Size: int64(len(data)), LocalInput: local})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Errorf("Bytes() = %q, want %q", got, data)
	}
}

func TestBytesLocalInputFailuresAreTerminal(t *testing.T) {
	previous := curlExecutable
	curlExecutable = filepath.Join(t.TempDir(), "absent")
	t.Cleanup(func() { curlExecutable = previous })
	dir := t.TempDir()
	data := []byte("reviewed bytes")
	wrong := filepath.Join(dir, "wrong")
	link := filepath.Join(dir, "link")
	right := filepath.Join(dir, "right")
	for name, content := range map[string][]byte{wrong: []byte("reviewed bytez"), right: data} {
		if err := os.WriteFile(name, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(right, link); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{wrong, link, filepath.Join(dir, "absent"), dir} {
		_, err := Bytes(context.Background(), Request{ArtifactID: "tool", URL: "https://example.test/a", SHA256: digestOf(data), Size: int64(len(data)), LocalInput: input})
		if err == nil || err.Error() != "tool local input failed locked identity validation" {
			t.Errorf("Bytes(%s) error = %v", filepath.Base(input), err)
		}
		if err != nil && strings.Contains(err.Error(), dir) {
			t.Errorf("error %q echoes the input path", err)
		}
	}
}

func TestBytesRefusesAnOutOfBudgetLock(t *testing.T) {
	for _, size := range []int64{0, maxGenericBytes + 1} {
		_, err := Bytes(context.Background(), Request{ArtifactID: "tool", Size: size})
		if err == nil || err.Error() != "tool locked raw size is outside the generic artifact budget" {
			t.Errorf("Bytes(size %d) error = %v", size, err)
		}
	}
}

func TestBytesAdmitsOnlyLockedNetworkBytes(t *testing.T) {
	data := []byte("abc")
	tests := map[string]struct {
		script string
		want   string
	}{
		"admitted":  {"printf abc > \"$out\"", ""},
		"different": {"printf abd > \"$out\"", "tool acquired bytes differ from the reviewed lock"},
		"refused":   {"exit 63", "tool acquisition failed: curl-size-limit-enforced"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			fakeCurl(t, goodVersion, tc.script)
			got, err := Bytes(context.Background(), Request{ArtifactID: "tool", URL: "https://example.test/a?x", SHA256: digestOf(data), Size: 3})
			checkNetworkBytes(t, got, err, tc.want)
		})
	}
}

// checkNetworkBytes checks one Bytes outcome. An empty want expects admission.
func checkNetworkBytes(t *testing.T, got []byte, err error, want string) {
	t.Helper()
	if want == "" {
		if err != nil || string(got) != "abc" {
			t.Fatalf("Bytes() = %q, %v", got, err)
		}
		return
	}
	if err == nil || err.Error() != want {
		t.Fatalf("Bytes() error = %v, want %q", err, want)
	}
	if strings.Contains(err.Error(), "example.test") {
		t.Errorf("error %q echoes the locator", err)
	}
}

func TestBytesPropagatesContractErrors(t *testing.T) {
	_, err := Bytes(context.Background(), Request{ArtifactID: "tool", URL: "http://example.test/a", SHA256: digestOf([]byte("a")), Size: 1})
	if _, ok := errors.AsType[boundsError](err); !ok {
		t.Errorf("Bytes() error = %v, want a contract error", err)
	}
}

func TestBytesStopsOnCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Bytes(ctx, Request{ArtifactID: "tool", Size: 1}); !errors.Is(err, context.Canceled) {
		t.Errorf("Bytes() error = %v, want cancellation", err)
	}
	if err := File(ctx, Request{ArtifactID: "tool", Size: 1}, "x"); !errors.Is(err, context.Canceled) {
		t.Errorf("File() error = %v, want cancellation", err)
	}
}

func TestFileCopiesALocalInputIntoTheStagingFile(t *testing.T) {
	dir := t.TempDir()
	data := []byte("large object")
	local := filepath.Join(dir, "input")
	staging := filepath.Join(dir, "staging")
	if err := os.WriteFile(local, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staging, []byte("old content that is longer"), 0o600); err != nil {
		t.Fatal(err)
	}
	request := Request{ArtifactID: "proof", SHA256: digestOf(data), Size: int64(len(data)), LocalInput: local, Budget: Large}
	if err := File(context.Background(), request, staging); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(staging) // #nosec G304 -- A staging file in this test's private temporary directory.
	if err != nil || string(got) != string(data) {
		t.Errorf("staging = %q, %v; want %q", got, err, data)
	}
	missing := filepath.Join(dir, "missing")
	if err := File(context.Background(), request, missing); err == nil || err.Error() != "proof local input failed locked identity validation" {
		t.Errorf("File(missing destination) error = %v", err)
	}
	request.SHA256 = digestOf([]byte("other"))
	if err := File(context.Background(), request, staging); err == nil || err.Error() != "proof local input failed locked identity validation" {
		t.Errorf("File(wrong digest) error = %v", err)
	}
	request.Size++
	if err := File(context.Background(), request, staging); err == nil {
		t.Error("File(wrong size) succeeded")
	}
}

func TestFileBudgetsAndNetworkAdmission(t *testing.T) {
	if err := File(context.Background(), Request{ArtifactID: "proof", Size: maxLargeBytes + 1}, "x"); err == nil ||
		err.Error() != "proof locked raw size is outside the large-object artifact budget" {
		t.Errorf("File(large) error = %v", err)
	}
	if err := File(context.Background(), Request{ArtifactID: "tool", Size: maxGenericBytes + 1, Budget: Generic}, "x"); err == nil ||
		err.Error() != "tool locked raw size is outside the generic artifact budget" {
		t.Errorf("File(generic) error = %v", err)
	}
	data := []byte("abc")
	for name, tc := range map[string]struct{ script, want string }{
		"admitted":  {"printf abc > \"$out\"", ""},
		"different": {"printf abd > \"$out\"", "proof acquired bytes differ from the reviewed lock"},
		"failed":    {"exit 7", "proof acquisition failed: curl-transfer-failed"},
	} {
		t.Run(name, func(t *testing.T) {
			fakeCurl(t, goodVersion, tc.script)
			staging := filepath.Join(t.TempDir(), "staging")
			if err := os.WriteFile(staging, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			err := File(context.Background(), Request{ArtifactID: "proof", URL: "https://example.test/a", SHA256: digestOf(data), Size: 3}, staging)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || err.Error() != tc.want) {
				t.Errorf("File() error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestReadBoundedRefusesOversizedAndChangedInputs(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "f")
	if err := os.WriteFile(name, []byte("abcd"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readBounded(name, 3); err == nil {
		t.Error("readBounded accepted an oversized file")
	}
	if got, err := readBounded(name, 4); err != nil || string(got) != "abcd" {
		t.Errorf("readBounded() = %q, %v", got, err)
	}
	if _, _, err := openRegular(dir); err == nil {
		t.Error("openRegular accepted a directory")
	}
	if ok, err := fileMatches(filepath.Join(dir, "absent"), Request{Size: 1}); ok || err == nil {
		t.Errorf("fileMatches(absent) = %v, %v", ok, err)
	}
	if ok, err := fileMatches(name, Request{Size: 5}); ok || err != nil {
		t.Errorf("fileMatches(wrong size) = %v, %v", ok, err)
	}
}

// TestCurlReference replays the Python-recorded curl versions and arguments.
// Go matches ASCII digits only, so two Unicode-digit banners that Python
// admits are refused here: the Go check is stricter, never weaker.
func TestCurlReference(t *testing.T) {
	encoded, err := os.ReadFile(filepath.Join("testdata", "curl-reference.hex"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hex.DecodeString(strings.TrimSpace(string(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Versions []struct {
			Text      string `json:"Text"`
			Supported bool   `json:"Supported"`
		} `json:"Versions"`
		Arguments []string `json:"Arguments"`
	}
	if decodeErr := json.Unmarshal(raw, &reference); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	for _, version := range reference.Versions {
		want := version.Supported
		if version.Text == "curl ٠٨.٠٤.٠٠" || version.Text == "curl 8.٤.0" {
			want = false
		}
		if got := supportedVersion(version.Text); got != want {
			t.Errorf("supportedVersion(%q) = %v, want %v", version.Text, got, want)
		}
	}
	args, _, err := transferSpec{url: "https://example.invalid/source?x=1", output: "/private/raw", maxBytes: 123, budget: Generic}.arguments()
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(reference.Arguments, args); diff != "" {
		t.Errorf("arguments differ from the reference (-want +got):\n%s", diff)
	}
}
