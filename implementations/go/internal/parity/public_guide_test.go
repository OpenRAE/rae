package parity

import (
	"os"
	"strings"
	"testing"
)

func TestPublicGuideGoCheckoutCommands(t *testing.T) {
	lines := goCheckoutGuideCommands(t)
	if len(lines) < 2 || lines[0] != "go -C implementations/go build -o ../../.cache/raes ./cmd/raes" {
		t.Fatalf("guide must build the composed executable before running examples: %v", lines)
	}
	for _, line := range lines[1:] {
		arguments, ok := strings.CutPrefix(line, "./.cache/raes ")
		if !ok {
			t.Fatalf("uncovered checkout example: %q", line)
		}
		code, output, err := runComposedConsole(t.Context(), t.TempDir(), strings.Fields(arguments), nil)
		if err != nil || code != 0 || len(output) == 0 {
			t.Fatalf("guide example %q: exit=%d output=%q error=%v", line, code, output, err)
		}
	}
}

func goCheckoutGuideCommands(t *testing.T) []string {
	t.Helper()
	page, err := os.ReadFile("../../../../docs/public/guides/cli.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(page), "## Check the Go port in a checkout\n")
	if !found {
		t.Fatal("Go checkout guide section is missing")
	}
	_, block, found := strings.Cut(section, "```console\n")
	if !found {
		t.Fatal("Go checkout console examples are missing")
	}
	block, _, found = strings.Cut(block, "\n```")
	if !found {
		t.Fatal("Go checkout console fence is incomplete")
	}
	return strings.Split(strings.TrimSpace(block), "\n")
}
