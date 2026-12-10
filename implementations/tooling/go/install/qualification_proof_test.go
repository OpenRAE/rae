package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/tooling/go/acquire"
	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
)

const (
	proofQualificationTool = "RAES_GO_PROOF_TOOL"
	proofQualificationRoot = "RAES_GO_PROOF_REPO"
	egressQualification    = "T11-egress-denied-admission"
)

func (run qualificationRun) proofCases(t *testing.T, cases map[string]float64, report map[string]any) {
	t.Helper()
	tool := os.Getenv(proofQualificationTool)
	if !filepath.IsAbs(tool) || !filepath.IsAbs(os.Getenv(proofQualificationRoot)) {
		t.Fatal("proof qualification requires the absolute proof binary and repository paths")
	}
	measureQualification(t, cases, "T13-corrupt-local-input", run.corruptCarrier)
	measureQualification(t, cases, "T13-malicious-archive", run.unsafeArchive)
	measureQualification(t, cases, "T13-missing-native-closure", missingClosure)
	notRun := map[string]string{}
	if runtime.GOOS != "linux" || exec.CommandContext(t.Context(), "/usr/bin/bwrap", "--unshare-net",
		"--dev-bind", "/", "/", "--die-with-parent", "/usr/bin/true").Run() != nil {
		notRun[egressQualification] = "bubblewrap-network-namespace-unavailable"
	} else {
		measureQualification(t, cases, egressQualification, run.egress)
	}
	report["not_run_cases"] = notRun
	report["passed_cases"] = qualificationNames(cases)
	report["tree_lock_timeout_seconds"] = treeLockTimeout.Seconds()
	report["real_proof_closure"] = verifyRealClosure(t, tool)
}

func (run qualificationRun) corruptCarrier(t *testing.T) {
	t.Helper()
	input := filepath.Join(t.TempDir(), "corrupt")
	writeQualificationFile(t, input, append(bytes.Clone(run.fixture.Raw), 'x'))
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(input, link); err != nil {
		t.Fatal(err)
	}
	raw := run.fixture.selection().Raw()[0]
	for _, file := range []string{input, link} {
		root := privateCheckout(t)
		request := acquire.Request{ArtifactID: "qualification", LocalInput: file, SHA256: raw.SHA256, Size: raw.Size,
			Budget: acquire.Large}
		_, err := Tree(t.Context(), root, run.fixture.selection(), func(ctx context.Context, target string) error {
			return acquire.File(ctx, request, target)
		}, TreeLegacy{})
		if err == nil || present(run.layout(t, root).target) {
			t.Fatal("corrupt local input became installed")
		}
	}
}

func (run qualificationRun) unsafeArchive(t *testing.T) {
	t.Helper()
	for _, member := range []tar.Header{
		{Name: "prover/escape", Typeflag: tar.TypeSymlink, Linkname: "/outside"},
		{Name: "prover/escape", Typeflag: tar.TypeSymlink, Linkname: "../../outside"},
		{Name: "prover/alias", Typeflag: tar.TypeLink, Linkname: "prover/bin/prove"},
		{Name: "prover/device", Typeflag: tar.TypeChar},
		{Name: "prover/../outside", Typeflag: tar.TypeReg},
	} {
		fixture := run.fixture
		fixture.Raw = appendArchiveMember(t, run.fixture.Raw, &member)
		descriptor := *fixture.Descriptor
		switch member.Typeflag {
		case tar.TypeSymlink:
			descriptor.SymlinkCount++
		case tar.TypeReg:
			descriptor.FileCount++
		}
		fixture.Descriptor = &descriptor
		root := privateCheckout(t)
		if _, err := fixture.ensure(t.Context(), root, noAcquisitionRecord); !errors.Is(err, archive.ErrUnsafeMember) {
			t.Fatalf("unsafe archive member %q: %v", member.Name, err)
		}
		probe := qualificationRun{fixture: fixture}
		if present(probe.layout(t, root).target) {
			t.Fatal("an unsafe archive was installed")
		}
	}
}

func appendArchiveMember(t *testing.T, data []byte, extra *tar.Header) []byte {
	t.Helper()
	base, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = base.Close() }()
	var output bytes.Buffer
	compressed := gzip.NewWriter(&output)
	writer := tar.NewWriter(compressed)
	reader := tar.NewReader(base)
	for {
		item, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteHeader(item); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(writer, io.LimitReader(reader, 4096)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.WriteHeader(extra); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(writer.Close(), compressed.Close()); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func missingClosure(t *testing.T) {
	t.Helper()
	root := privateCheckout(t)
	tool := os.Getenv(proofQualificationTool)
	repo := os.Getenv(proofQualificationRoot)
	// No host probe or proof executable is available in this filesystem.
	args := []string{"--unshare-net", "--die-with-parent", "--clearenv", "--bind", root, "/checkout",
		"--ro-bind", tool, "/prooftool", "--chdir", "/checkout"}
	for _, name := range []string{
		"artifacts.lock.json", "profiles/development-profiles.json", "admission-policy.json", "selector-bindings.json",
		"schemas/artifact-lock.schema.json", "schemas/profiles.schema.json", "schemas/admission-policy.schema.json",
		"schemas/selector-bindings.schema.json",
	} {
		relative := filepath.Join("implementations", "tooling", name)
		args = append(args, "--ro-bind", filepath.Join(repo, relative), filepath.Join("/checkout", relative))
	}
	args = append(args, "/prooftool", "--repo-root", "/checkout", "isabelle", "preflight")
	cmd := exec.CommandContext(t.Context(), "/usr/bin/bwrap", args...) // #nosec G204 G702 -- Bind only the verified proof binary and reviewed policy inputs.
	output, err := cmd.Output()
	exit, failed := errors.AsType[*exec.ExitError](err)
	if !failed || exit.ExitCode() != 1 || len(exit.Stderr) != 0 {
		t.Fatalf("isolated proof preflight did not report a prerequisite failure: %v: %s", err, output)
	}
	var result struct {
		Outcome  string   `json:"outcome"`
		Platform string   `json:"platform_boundary"`
		Missing  []string `json:"missing"`
	}
	expected := []string{"bubblewrap", "fontconfig", "fonts", "locale-c-utf-8", "isabelle-installation"}
	if err := json.Unmarshal(output, &result); err != nil || result.Outcome != "failed" ||
		result.Platform != "linux-x86_64" || !slices.Equal(result.Missing, expected) {
		t.Fatalf("isolated preflight did not report the complete ordered closure: %s: %v", output, err)
	}
	if !present(installationRoot(root)) {
		t.Fatal("isolated preflight did not reach installation admission")
	}
}

func verifyRealClosure(t *testing.T, tool string) map[string]any {
	t.Helper()
	root := os.Getenv(proofQualificationRoot)
	command := exec.CommandContext(t.Context(), tool, "--repo-root", root, "isabelle", "qualification-closure") // #nosec G204 G702 -- The workflow supplies the proven proof executable.
	output, err := command.Output()
	if err != nil {
		t.Fatalf("real proof preflight: %v: %s", err, output)
	}
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil {
		t.Fatalf("invalid real proof preflight report: %v: %s", err, output)
	}
	preflight, ok := result["preflight"].(map[string]any)
	if !ok || preflight["outcome"] != "passed" || preflight["platform_boundary"] != "linux-x86_64" {
		t.Fatalf("real proof installation did not pass preflight: %s", output)
	}
	return result
}

func (run qualificationRun) egress(t *testing.T) {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	address := listener.Addr().String()
	link, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp4", address)
	if err != nil {
		t.Fatalf("the parent could not reach its egress oracle: %v", err)
	}
	_ = link.Close()
	bounded, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	executable, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	root := privateCheckout(t)
	worker := run.worker(bounded, root, workerNetwork+"="+address)
	args := []string{"--unshare-net", "--dev-bind", "/", "/", "--die-with-parent", executable}
	cmd := exec.CommandContext(bounded, "/usr/bin/bwrap", slices.Concat(args, worker.Args[1:])...) // #nosec G204 G702 -- Fixed test sandbox and the current test executable.
	cmd.Env = worker.Env
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated local proof input admission: %v: %s", err, output)
	}
}

func probeQualificationNetwork(t *testing.T) {
	t.Helper()
	address := os.Getenv(workerNetwork)
	if address == "" {
		return
	}
	link, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp4", address)
	if err == nil {
		_ = link.Close()
		t.Fatal("proof installer could connect to the host egress oracle")
	}
}
