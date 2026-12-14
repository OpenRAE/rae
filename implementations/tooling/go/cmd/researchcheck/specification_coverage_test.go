package main

import (
	"bytes"
	"testing"
)

func TestSpecificationCoverageCLIRefusalStreams(t *testing.T) {
	t.Parallel()
	const index = "docs/research/specification-coverage/bundle-manifest.json"
	const message = "missing or unsafe repository artifact '" + index + "'"
	const rendered = "[specification-coverage-bundle-invalid] " + index + ": " + message + "\n"
	const findings = `[{"rule_id":"specification-coverage-bundle-invalid","message":"` + message + `","path":"` + index + `"}]`
	for _, option := range []string{"", "--json"} {
		t.Run(option, func(t *testing.T) {
			args := []string{"--tool", "specification-coverage", "--repo-root", t.TempDir()}
			if option != "" {
				args = append(args, option)
			}
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr); code != 1 || stderr.Len() != 0 {
				t.Fatalf("exit %d, stderr %q", code, stderr.String())
			}
			if option == "--json" {
				semanticCompareJSON(t, stdout.String(), findings)
			} else if stdout.String() != rendered {
				t.Fatalf("stdout %q; want %q", stdout.String(), rendered)
			}
		})
	}
}
