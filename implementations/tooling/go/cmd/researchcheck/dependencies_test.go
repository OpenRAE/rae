package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestFormalValidationCLIRejectsMissingInventory(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--tool", "formal-semantic-validation", "--repo-root", t.TempDir()}, &stdout, &stderr)
	if code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "[formal-validation-bundle-load]") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}
