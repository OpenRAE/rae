package verification

import (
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
	cmd := exec.CommandContext(t.Context(), binary, "-test.run=^Test(GoCodeQLSourceBoundary|CheckoutFreeEvidenceAgainstProduct)$", "-test.timeout=1m")
	cmd.Dir = filepath.Join(t.TempDir(), "copy", "implementations", "tooling", "go", "internal/verification")
	if err := os.MkdirAll(cmd.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(os.Environ(), "RAES_TEST_SOURCE_ROOT="+root)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("repository evidence from mutation worker: %v\n%s", err, output)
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
