package governance

import (
	"crypto/sha256"
	"encoding/hex"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// The record replaces the removed source, so it must match the source in Git.
func TestRetiredSourceRecordMatchesHistory(t *testing.T) {
	record, err := loadRetiredSources()
	if err != nil {
		t.Fatal(err)
	}
	if record.Schema != "raes-retired-sources/v1" || record.Repository != "https://github.com/OpenRAE/sdl" ||
		!regexp.MustCompile("^[0-9a-f]{40}$").MatchString(record.Revision) || len(record.Files) == 0 || len(record.Directories) == 0 {
		t.Fatalf("retired source record is incomplete: %+v", record)
	}
	for name, file := range record.Files {
		source := retiredGit(t, "cat-file", "blob", record.Revision+":"+name)
		sum := sha256.Sum256([]byte(source))
		if got := hex.EncodeToString(sum[:]); got != file.SHA256 {
			t.Errorf("%s digest is %s, want %s", name, got, file.SHA256)
		}
		for _, test := range file.Tests {
			if !strings.Contains("\n"+source, "\ndef "+test+"(") {
				t.Errorf("%s does not define %s", name, test)
			}
		}
	}
	for name, tree := range record.Directories {
		if got := strings.TrimSpace(retiredGit(t, "rev-parse", "--verify", record.Revision+":"+name)); got != tree {
			t.Errorf("%s tree is %s, want %s", name, got, tree)
		}
	}
}

func retiredGit(t *testing.T, args ...string) string {
	t.Helper()
	output, err := exec.CommandContext(t.Context(), "git", args...).Output() // #nosec G204 -- Fixed Git operations on the embedded record.
	if err != nil {
		t.Fatalf("git %s: %v", args[0], err)
	}
	return string(output)
}
