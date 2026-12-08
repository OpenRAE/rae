package cli

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

type findings struct {
	code string
	rows []diagnostic.Diagnostic
}

func (f findings) Error() string                        { return "findings" }
func (f findings) Code() string                         { return f.code }
func (f findings) Category() fault.Category             { return fault.InvalidInput }
func (f findings) Diagnostics() []diagnostic.Diagnostic { return f.rows }
func (f findings) Unwrap() error                        { return nil }

// TestCompileDetailIsValueFree covers each detail form of an SDL refusal.
func TestCompileDetailIsValueFree(t *testing.T) {
	parse := make([]diagnostic.Diagnostic, 12)
	for i := range parse {
		parse[i] = diagnostic.Diagnostic{Code: "sdl.yaml", Stage: "parse", Message: sentinel, Range: &diagnostic.Range{StartLine: i + 1, StartColumn: 2}}
	}
	cases := map[string]struct {
		err  error
		want string
	}{
		"parse":          {findings{code: "sdl.parse", rows: parse}, "SDL parse failed [sdl.yaml@1:2, sdl.yaml@2:2, sdl.yaml@3:2, sdl.yaml@4:2, sdl.yaml@5:2, sdl.yaml@6:2, sdl.yaml@7:2, sdl.yaml@8:2, sdl.yaml@9:2, sdl.yaml@10:2]"},
		"validation":     {findings{code: "v", rows: []diagnostic.Diagnostic{{Stage: "semantic_validation"}, {Stage: "semantic_validation"}}}, "2 SDL validation errors"},
		"one validation": {findings{code: "v", rows: []diagnostic.Diagnostic{{Stage: "validation"}}}, "1 SDL validation error"},
		"instantiation":  {findings{code: "i", rows: []diagnostic.Diagnostic{{Stage: "instantiation"}}}, "1 SDL instantiation error"},
		"other stage":    {findings{code: "sdl.compile", rows: []diagnostic.Diagnostic{{Stage: "compile"}}}, "SDL compilation failed (sdl.compile)"},
		"no rows":        {findings{code: "sdl.compile"}, "SDL compilation failed (sdl.compile)"},
		"plain":          {fault.New(fault.InvalidInput, "plan-refused", nil), "SDL compilation failed (plan-refused)"},
		"operational":    {fault.New(fault.Operational, "registry-fetch", nil), "an SDL module import could not be fetched or cached (registry-fetch)"},
	}
	for name, c := range cases {
		if got := compileDetail(c.err); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if failureName(errors.New(sentinel)) != "error" {
		t.Error("an unclassified failure has a name")
	}
}

// TestReadLimitedRefusesALargerFile checks the exact read bound.
func TestReadLimitedRefusesALargerFile(t *testing.T) {
	dir := t.TempDir()
	four, five := filepath.Join(dir, "four"), filepath.Join(dir, "five")
	if err := os.WriteFile(four, []byte("1234"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(five, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := readLimited(four, 4); err != nil || string(data) != "1234" {
		t.Fatalf("readLimited(four) = %q, %v", data, err)
	}
	if _, err := readLimited(five, 4); err == nil {
		t.Fatal("a larger file was read")
	}
	if _, err := readLimited(filepath.Join(dir, "absent"), 4); err == nil {
		t.Fatal("an absent file was read")
	}
}

// TestRelativeKeepsTheOperatorForm checks the reported layout path.
func TestRelativeKeepsTheOperatorForm(t *testing.T) {
	dir := t.TempDir()
	c := call{host: Host{Dir: dir}}
	if got := c.relative(filepath.Join(dir, "out", "layout")); got != "out/layout" {
		t.Fatalf("relative = %q", got)
	}
	if got := (call{}).path("x.yaml"); got != "x.yaml" {
		t.Fatalf("path without a directory = %q", got)
	}
	if got := c.path("/abs/x.yaml"); got != "/abs/x.yaml" {
		t.Fatalf("absolute path = %q", got)
	}
}

// TestExploitPathStatuses covers a completed and a typed unsupported result.
func TestExploitPathStatuses(t *testing.T) {
	supported, err := os.ReadFile("../../app/processing/testdata/exploit-path-supported.json")
	if err != nil {
		t.Fatal(err)
	}
	unsupported, err := os.ReadFile("../../app/processing/testdata/exploit-path-unsupported.json")
	if err != nil {
		t.Fatal(err)
	}
	host := newWorkspace(t, map[string]string{"supported.json": string(supported), "unsupported.json": string(unsupported)})
	if got := run(t, host, []string{"processor", "exploit-path", "supported.json"}, ""); got.code != 0 || decode(t, got.stdout)["outcome"] == nil {
		t.Fatalf("supported = %+v", got)
	}
	if got := run(t, host, []string{"processor", "exploit-path", "unsupported.json", "--profile", "raes-exploit-path-analysis-v1"}, ""); got.code != 2 || got.stderr != "" || decode(t, got.stdout)["outcome"] != "unsupported" {
		t.Fatalf("unsupported = %+v", got)
	}
	if got := run(t, host, []string{"processor", "exploit-path", "absent.json"}, ""); got.code != 2 {
		t.Fatalf("absent = %+v", got)
	}
}

// TestPublishSignsWithAPrivateKey covers the key option and its checks.
func TestPublishSignsWithAPrivateKey(t *testing.T) {
	seed := sha256.Sum256([]byte("cli-test"))
	encoded, err := x509.MarshalPKCS8PrivateKey(ed25519.NewKeyFromSeed(seed[:]))
	if err != nil {
		t.Fatal(err)
	}
	key := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded}))
	host := newWorkspace(t, map[string]string{"child.yaml": moduleChild, "key.pem": key, "bad.pem": "not a private key\n"})
	got := run(t, host, []string{"sdl", "publish", "child.yaml", "--signer-id", "tester", "--private-key", "key.pem"}, "")
	if got.code != 0 || decode(t, got.stdout)["signer_id"] != "tester" {
		t.Fatalf("signed = %+v", got)
	}
	if got = run(t, host, []string{"sdl", "publish", "child.yaml", "--private-key", "absent.pem"}, ""); got.code != 2 {
		t.Fatalf("absent key = %+v", got)
	}
	if got = run(t, host, []string{"sdl", "publish", "child.yaml", "--signer-id", "tester", "--private-key", "bad.pem", "--output-dir", "other"}, ""); got.code != 1 || got.stdout != "" {
		t.Fatalf("invalid key = %+v", got)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New(sentinel) }

// TestLostOutputIsAnUnexpectedFailure keeps a failed write from reporting
// success.
func TestLostOutputIsAnUnexpectedFailure(t *testing.T) {
	host := newWorkspace(t, map[string]string{"input.yaml": minimal})
	for _, args := range [][]string{
		{"sdl", "format", "input.yaml"},
		{"semantic", "validate", "input.yaml"},
		{"semantic", "validate", "--output", "json", "input.yaml"},
		{"processor", "manifest"},
	} {
		for _, leaf := range Leaves(host) {
			if len(args) < len(leaf.Path) || leaf.Path[0] != args[0] || leaf.Path[1] != args[1] {
				continue
			}
			if code := leaf.Run(t.Context(), args[2:], Streams{Out: failingWriter{}, Err: failingWriter{}}); code != UnexpectedStatus {
				t.Errorf("%v: status %d", args, code)
			}
		}
	}
}
