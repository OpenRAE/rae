package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAUTAdmission(t *testing.T) {
	t.Parallel()

	const edge = `(0,"crossing.request",0)`
	validModel := "des (0, 1, 1)\n" + edge + "\n"
	for _, test := range []struct{ name, ending string }{
		{"crlf", "\r\n"}, {"cr", "\r"}, {"lf", "\n"}, {"vt", "\v"},
		{"ff", "\f"}, {"fs", "\x1c"}, {"gs", "\x1d"}, {"rs", "\x1e"}, {"no-final-boundary", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			// A final terminator is optional. Every boundary between records is meaningful.
			separator := test.ending
			if separator == "" {
				separator = "\n"
			}
			model := "des (0, 1, 1)" + separator + edge + test.ending
			if err := validateAUT([]byte(model)); err != nil {
				t.Fatalf("valid model with boundary %q: %v", test.ending, err)
			}
		})
	}

	for _, test := range []struct{ name, model string }{
		{"empty", ""},
		{"oversized", strings.Repeat("x", 65537)},
		{"non-ascii", "des (0, 1, 1)\n(0,\"é\",0)\n"},
		{"header-grammar", "des (0,0,1)\n"},
		{"empty-state-space", "des (0, 0, 0)\n"},
		{"initial-outside", "des (1, 0, 1)\n"},
		{"state-limit", "des (0, 0, 513)\n"},
		{"edge-count", "des (0, 0, 1)\n" + edge + "\n"},
		{"edge-grammar", "des (0, 1, 1)\n(0, \"internal\",0)\n"},
		{"unknown-label", "des (0, 1, 1)\n(0,\"other\",0)\n"},
		{"unprojected-label", "des (0, 1, 1)\n(0,\"internal.validate\",0)\n"},
		{"endpoint-outside", "des (0, 1, 1)\n(0,\"internal\",1)\n"},
		{"duplicate-numeric-edge", "des (0, 2, 1)\n" + edge + "\n(00,\"crossing.request\",00)\n"},
		{"blank-line", validModel + "\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := validateAUT([]byte(test.model)); err == nil {
				t.Fatal("invalid model was admitted")
			}
		})
	}
}

func TestMcrl2DecisionProtocol(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		payload string
		want    bool
	}{
		{"true\n", true},
		{"false\n", false},
	} {
		got, err := parseDecision([]byte(test.payload))
		if err != nil || got != test.want {
			t.Errorf("decision for %q = %t, %v, want %t", test.payload, got, err, test.want)
		}
	}
	for _, payload := range []string{"", "true", "true\r\n", "FALSE\n", "error: false", "true\nfalse\n", "false\n/private/path"} {
		if _, err := parseDecision([]byte(payload)); err == nil {
			t.Errorf("accepted ambiguous output %q", payload)
		}
	}
}

func TestMcrl2SandboxBoundary(t *testing.T) {
	t.Parallel()

	tool := "/fixture/tool"
	input := "/fixture/input"
	output := "/fixture/output"
	argv, err := mcrl2Sandbox(tool, input, output, "branching-bisim", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(argv) == 0 || argv[0] != "/usr/bin/bwrap" {
		t.Fatalf("unexpected sandbox program: %q", argv)
	}
	for _, option := range []string{
		"--unshare-net", "--unshare-pid", "--unshare-ipc", "--unshare-uts",
		"--clearenv", "--die-with-parent", "--new-session", "--tau=internal",
		"--equivalence=branching-bisim", "--in1=aut", "--in2=aut", "--counter-example",
		"--counter-example-file=/output/witness.mcf",
	} {
		if !slices.Contains(argv, option) {
			t.Errorf("missing required sandbox argument %q", option)
		}
	}

	assertModelMounts(t, argv, tool, input, output)
	for _, mode := range []string{"trace", "--help", "dpbranching-bisim", "weak-bisim"} {
		if _, modeErr := mcrl2Sandbox(tool, input, output, mode, true); modeErr == nil {
			t.Errorf("accepted formula request with mode %q", mode)
		}
	}
	argv, err = mcrl2Sandbox(tool, input, output, "dpbranching-bisim", false)
	if err != nil || slices.Contains(argv, "--counter-example") {
		t.Fatalf("decision-only mode added a formula request: %q, %v", argv, err)
	}
}

func assertModelMounts(t *testing.T, argv []string, tool, input, output string) {
	t.Helper()

	want := map[string]string{
		tool: "--ro-bind", input: "--ro-bind", output: "--bind",
	}
	for index, option := range argv {
		if option != "--ro-bind" && option != "--bind" {
			continue
		}
		if index+2 >= len(argv) {
			t.Fatalf("incomplete mount option %q", option)
		}
		checkModelMount(t, want, option, argv[index+1])
	}
	if len(want) != 0 {
		t.Errorf("missing required mounts: %v", want)
	}
}

func checkModelMount(t *testing.T, want map[string]string, option, source string) {
	t.Helper()
	if source == "/" || source == "/home" || strings.HasPrefix(source, "/home/") {
		t.Errorf("sandbox mounts host directory %q", source)
	}
	expected, known := want[source]
	if known && option != expected {
		t.Errorf("mount of %q uses %q, want %q", source, option, expected)
	}
	if !known && option == "--bind" {
		t.Errorf("unexpected writable mount of %q", source)
	}
	delete(want, source)
}

func TestMcrl2ComparisonOutputAdmission(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, decision, output string
		formula, accepted      bool
	}{
		{name: "negative-decision-only", decision: "false\n", accepted: true},
		{name: "positive-with-formula-request", decision: "true\n", formula: true, accepted: true},
		{name: "negative-witness", decision: "false\n", output: "file", formula: true, accepted: true},
		{name: "malformed-decision", decision: "fatal: false"},
		{name: "missing-witness", decision: "false\n", formula: true},
		{name: "unexpected-witness", decision: "true\n", output: "file", formula: true},
		{name: "unrequested-witness", decision: "false\n", output: "file"},
		{name: "linked-witness", decision: "false\n", output: "link", formula: true},
		{name: "non-regular-witness", decision: "false\n", output: "directory", formula: true},
		{name: "oversized-witness", decision: "false\n", output: "oversized", formula: true},
		{name: "extra-output", decision: "false\n", output: "extra", formula: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			output := filepath.Join(root, "output")
			if err := os.Mkdir(output, 0o700); err != nil {
				t.Fatal(err)
			}
			prepareModelOutput(t, root, output, test.output)
			if _, err := readComparison([]byte(test.decision), output, test.formula); (err == nil) != test.accepted {
				t.Fatalf("output accepted = %t, want %t; error: %v", err == nil, test.accepted, err)
			}
		})
	}
}

func prepareModelOutput(t *testing.T, root, output, kind string) {
	t.Helper()

	witness := filepath.Join(output, "witness.mcf")
	var err error
	switch kind {
	case "":
		return
	case "file":
		err = os.WriteFile(witness, []byte("true"), 0o600)
	case "directory":
		err = os.Mkdir(witness, 0o700)
	case "oversized":
		err = os.WriteFile(witness, bytes.Repeat([]byte("x"), 65537), 0o600)
	case "link":
		outside := filepath.Join(root, "outside")
		if writeErr := os.WriteFile(outside, []byte("true"), 0o600); writeErr != nil {
			t.Fatal(writeErr)
		}
		err = os.Symlink(outside, witness)
	case "extra":
		if writeErr := os.WriteFile(witness, []byte("true"), 0o600); writeErr != nil {
			t.Fatal(writeErr)
		}
		err = os.WriteFile(filepath.Join(output, "extra"), []byte("unexpected"), 0o600)
	default:
		t.Fatalf("unknown fixture kind %q", kind)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestMcrl2ComparisonRefusesUnsafeInputsBeforeToolExecution(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	valid := filepath.Join(root, "valid.aut")
	invalid := filepath.Join(root, "invalid.aut")
	alias := filepath.Join(root, "alias.aut")
	if err := os.WriteFile(valid, []byte("des (0, 0, 1)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(invalid, []byte("not an AUT model\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(valid, alias); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ input, want string }{
		{invalid, "invalid AUT header"},
		{alias, "missing, unsafe, or oversized AUT input"},
		{root, "missing, unsafe, or oversized AUT input"},
	} {
		status, out, stderr := testProofCommand(t, root, "mcrl2", "compare", "--mode=bisim", "--left", valid, "--right", test.input)
		if status != 1 || out != "" || !strings.Contains(stderr, test.want) {
			t.Errorf("compare returned %d and %q, %q; want refusal containing %q", status, out, stderr, test.want)
		}
	}
}
