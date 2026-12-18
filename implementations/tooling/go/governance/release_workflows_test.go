package governance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestReleaseWorkflowInputsUseClosedParserAndFollowCalls(t *testing.T) {
	root := t.TempDir()
	write := func(name, value string) {
		t.Helper()
		name = filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pin := strings.Repeat("a", 40)
	write(".github/workflows/release.yml", "jobs:\n  local:\n    uses: ./.github/workflows/build.yml\n  action:\n    steps:\n      - uses: actions/checkout@"+pin+"\n")
	write(".github/workflows/build.yml", "jobs:\n  cycle:\n    uses: ./.github/workflows/release.yml\n  action:\n    steps:\n      - uses: actions/checkout@"+pin+"\n")
	got, err := ReleaseWorkflowActions(root, ".github/workflows/release.yml")
	want := []map[string]string{{"action": "actions/checkout", "commit": pin}}
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("actions differ (-want +got): %s; %v", diff, err)
	}
	for _, bad := range []string{"jobs: {a: {steps: [{uses: actions/checkout@main}]}}", "jobs: {}\njobs: {}", "jobs: &a {}\nother: *a", "jobs: {a: {uses: ./.github/workflows/missing.yml}}"} {
		write(".github/workflows/release.yml", bad)
		if _, err := ReleaseWorkflowActions(root, ".github/workflows/release.yml"); err == nil {
			t.Errorf("unsafe workflow accepted: %q", bad)
		}
	}
	if _, err := ReleaseWorkflowActions(root, "../outside.yml"); err == nil {
		t.Error("uncontained workflow accepted")
	}
}
