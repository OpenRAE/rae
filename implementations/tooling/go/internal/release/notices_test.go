package release

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeNoticesKeepUpstreamLicenseAndNoticeBytes(t *testing.T) {
	dir := t.TempDir()
	license := []byte("exact upstream license\n")
	notice := []byte("exact upstream notice\n")
	writeFixture(t, filepath.Join(dir, "LICENSE"), license)
	writeFixture(t, filepath.Join(dir, "NOTICE.md"), notice)
	writeFixture(t, filepath.Join(dir, "source.go"), []byte("excluded source"))
	data, err := moduleNotices(dir, "example.org/dep@v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, license) || !bytes.Contains(data, notice) || bytes.Contains(data, []byte("excluded source")) {
		t.Errorf("notices did not preserve the selected upstream texts")
	}
	other, err := moduleNotices(dir, "example.org/dep@v1.0.0")
	if err != nil || !bytes.Equal(data, other) {
		t.Errorf("notices are not deterministic: %v", err)
	}
}

func TestNativeNoticesRefuseMissingLinkedOrOversizedLicense(t *testing.T) {
	for _, kind := range []string{"missing", "linked", "oversized"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			switch kind {
			case "linked":
				other := filepath.Join(t.TempDir(), "LICENSE")
				writeFixture(t, other, []byte("outside"))
				if err := os.Symlink(other, filepath.Join(dir, "LICENSE")); err != nil {
					t.Fatal(err)
				}
			case "oversized":
				writeFixture(t, filepath.Join(dir, "LICENSE"), []byte(strings.Repeat("x", evidenceLimit+1)))
			}
			if _, err := moduleNotices(dir, "example.org/dep@v1.0.0"); err == nil {
				t.Error("unsafe or absent license was accepted")
			}
		})
	}
}
