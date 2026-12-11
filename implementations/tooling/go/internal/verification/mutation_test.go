package verification

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMutationWorkerRetainsRepositoryEvidence(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G204 -- Re-execute this test binary with fixed test names in a private worker directory.
	cmd := exec.CommandContext(t.Context(), binary, "-test.run=^Test(GoCodeQLSourceBoundary|CheckoutFreeEvidenceAgainstProduct)$", "-test.timeout=1m", "-test.v")
	cmd.Dir = filepath.Join(t.TempDir(), "copy", "implementations", "tooling", "go", "internal/verification")
	if mkdirErr := os.MkdirAll(cmd.Dir, 0o700); mkdirErr != nil {
		t.Fatal(mkdirErr)
	}
	cmd.Env = append(os.Environ(), "RAES_TEST_SOURCE_ROOT="+root)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("repository evidence from mutation worker: %v\n%s", err, output)
	}
	if !bytes.Contains(output, []byte("--- PASS: TestGoCodeQLSourceBoundary (")) {
		t.Fatalf("mutation worker did not run the required evidence test: %s", output)
	}
	if !bytes.Contains(output, []byte("--- PASS: TestCheckoutFreeEvidenceAgainstProduct (")) {
		t.Fatalf("mutation worker did not run the required evidence test: %s", output)
	}
}

// TestMain keeps repository inputs available when the mutator copies this module.
func TestMain(m *testing.M) {
	if root := os.Getenv("RAES_TEST_SOURCE_ROOT"); root != "" {
		if !filepath.IsAbs(root) || os.Chdir(filepath.Join(root, "implementations/tooling/go/internal/verification")) != nil {
			_, _ = fmt.Fprintln(os.Stderr, "mutation source checkout is unavailable")
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}
