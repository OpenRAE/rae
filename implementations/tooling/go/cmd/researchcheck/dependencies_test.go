package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestResearchRequiresCaptureOwner(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"specification-coverage", "formal-semantic-validation"} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			exit := run([]string{"--tool", name, "--repo-root", t.TempDir(), "--json"}, &stdout, &stderr)
			if exit != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "#2084") {
				t.Fatalf("exit = %d, stdout = %q, stderr = %q", exit, stdout.String(), stderr.String())
			}
		})
	}
}
