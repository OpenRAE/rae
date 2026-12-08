package cli

import (
	"strings"
	"testing"
)

// TestSemanticJSONResultsAndStatuses covers the semantic exit taxonomy and
// the value-free result envelope.
func TestSemanticJSONResultsAndStatuses(t *testing.T) {
	host := newWorkspace(t, map[string]string{"input.yaml": minimal, "bad.yaml": "name: [" + sentinel + "\n", sentinel + ".yaml": "name: [x\n"})
	ok := run(t, host, []string{"semantic", "parse", "--output", "json", "input.yaml"}, "")
	result := decode(t, ok.stdout)
	if ok.code != 0 || ok.stderr != "" || !strings.HasSuffix(ok.stdout, "\n") || result["contract_id"] != "sdl-yaml/v1" || result["migration_policy"] != "reject" {
		t.Fatalf("parse = %+v", ok)
	}
	if again := run(t, host, []string{"semantic", "parse", "--output", "json", "input.yaml"}, ""); again.stdout != ok.stdout {
		t.Fatal("output is not deterministic")
	}
	stdin := run(t, host, []string{"semantic", "parse", "--output", "json", "-"}, minimal)
	if decode(t, stdin.stdout)["payload"] == nil || stdin.code != 0 {
		t.Fatalf("stdin = %+v", stdin)
	}
	for _, c := range []struct {
		args []string
		code int
	}{
		{[]string{"semantic", "validate", "--output", "json", "bad.yaml"}, 1},
		{[]string{"semantic", "validate", "--output", "json", sentinel + ".yaml"}, 1},
		{[]string{"semantic", "validate", "--output", "json", "--contract", sentinel, "input.yaml"}, 2},
		{[]string{"semantic", "conformance", "--output", "json", "input.yaml"}, 3},
		{[]string{"semantic", "validate", "--output", "json", "absent.yaml"}, 4},
	} {
		got := run(t, host, c.args, "")
		if got.code != c.code {
			t.Errorf("%v: status %d, want %d", c.args, got.code, c.code)
		}
		if strings.Contains(got.stdout+got.stderr, sentinel) || strings.Contains(got.stderr, "Traceback") {
			t.Errorf("%v: output contains an authored value", c.args)
		}
	}
	if got := run(t, host, []string{"semantic", "validate", "--output", "json", "absent.yaml"}, ""); decode(t, got.stdout)["status"] != "operational" {
		t.Errorf("absent input = %+v", got)
	}
}

// TestSemanticOptionsAreClosed checks the closed option values and the
// required transform profile.
func TestSemanticOptionsAreClosed(t *testing.T) {
	host := newWorkspace(t, map[string]string{"input.yaml": minimal})
	for _, args := range [][]string{
		{"semantic", "parse", "--output", "yaml", "input.yaml"},
		{"semantic", "parse", "--migration-policy", "maybe", "input.yaml"},
		{"semantic", "transform", "input.yaml"},
		{"semantic", "transform", "--transform", "other", "input.yaml"},
		{"semantic", "parse", "--transform", "canonical", "input.yaml"},
	} {
		if got := run(t, host, args, ""); got.code != 2 {
			t.Errorf("%v: status %d", args, got.code)
		}
	}
	got := run(t, host, []string{"semantic", "transform", "--transform", "canonical", "--output", "json", "--migration-policy", "accept", "input.yaml"}, "")
	if result := decode(t, got.stdout); got.code != 0 || result["migration_policy"] != "accept" {
		t.Fatalf("transform = %+v", got)
	}
}

// TestSemanticHumanOutput writes the content or the status line.
func TestSemanticHumanOutput(t *testing.T) {
	host := newWorkspace(t, map[string]string{"input.yaml": minimal})
	if got := run(t, host, []string{"semantic", "validate", "input.yaml"}, ""); got.code != 0 || got.stdout != "validate: success\n" {
		t.Fatalf("validate = %+v", got)
	}
	got := run(t, host, []string{"semantic", "transform", "--transform", "format", "input.yaml"}, "")
	if got.code != 0 || !strings.Contains(got.stdout, "name: example") || !strings.HasSuffix(got.stdout, "\n") {
		t.Fatalf("transform = %+v", got)
	}
}
