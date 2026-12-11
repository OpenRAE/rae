package researchcapture

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCandidateDirectoryPublicationNeverReplacesExistingEvidence(t *testing.T) {
	root := t.TempDir()
	stage, destination := filepath.Join(root, "stage"), filepath.Join(root, "existing")
	for _, name := range []string{stage, destination} {
		if err := os.Mkdir(name, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(destination, "retained.txt")
	if err := os.WriteFile(marker, []byte("retained evidence"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := publishCandidateDirectory(stage, destination); err == nil {
		t.Fatal("existing evidence was replaced")
	}
	if raw := readCaptureFile(t, destination, "retained.txt"); string(raw) != "retained evidence" {
		t.Fatalf("existing evidence changed: %q", raw)
	}
	empty := filepath.Join(root, "empty")
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := publishCandidateDirectory(stage, empty); err == nil {
		t.Fatal("an existing empty destination was replaced")
	}
	fresh := filepath.Join(root, "fresh")
	if err := publishCandidateDirectory(stage, fresh); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal(err)
	}
}
