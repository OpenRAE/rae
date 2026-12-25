package verification

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const installGoScript = "implementations/tooling/install-go.sh"

func goArchive(t *testing.T, entries []tar.Header, content string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(compressed)
	for _, header := range entries {
		if header.Typeflag == tar.TypeReg {
			header.Size = int64(len(content))
		}
		if err := archive.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == tar.TypeReg {
			if _, err := archive.Write([]byte(content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

type installGoFixture struct {
	served, locked []byte
	profile        string
	url            string
	exists         bool
	limit          string
}

// limited lowers the expansion limit of the script for one case.
func (f installGoFixture) limited(t *testing.T, script []byte) []byte {
	t.Helper()
	if f.limit == "" {
		return script
	}
	const setting = "expanded_limit=1073741824"
	if !bytes.Contains(script, []byte(setting)) {
		t.Fatal("the script has no expansion limit")
	}
	return bytes.Replace(script, []byte(setting), []byte("expanded_limit="+f.limit), 1)
}

// run executes the script against one lock and one served archive.
func (f installGoFixture) run(t *testing.T) (destination, output string, err error) {
	t.Helper()
	root := t.TempDir()
	script, err := os.ReadFile(filepath.Join("../../../../..", installGoScript))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(f.locked)
	lock, err := json.Marshal(map[string]any{"artifacts": []any{
		map[string]any{"artifact_id": "other", "version": "1", "platforms": []any{}},
		map[string]any{"artifact_id": "go", "version": "1.27.5", "platforms": []any{map[string]any{
			"source_urls": []string{f.url}, "host_profile_ids": []string{"public-host"},
			"raw_manifest": []any{map[string]any{"path": "go.tar.gz", "sha256": hex.EncodeToString(digest[:]), "size": len(f.locked)}},
		}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, "bin")
	for name, file := range map[string]struct {
		data []byte
		mode os.FileMode
	}{
		installGoScript: {f.limited(t, script), 0o700},
		"implementations/tooling/artifacts.lock.json": {lock, 0o600},
		"served":   {f.served, 0o600},
		"bin/curl": {[]byte("#!/bin/sh\nwhile [ \"$1\" != --output ]; do shift; done\ncp \"" + filepath.Join(root, "served") + "\" \"$2\"\n"), 0o700},
	} {
		target := filepath.Join(root, name)
		if err = os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(target, file.data, file.mode); err != nil {
			t.Fatal(err)
		}
	}
	destination = filepath.Join(root, "kit")
	if f.exists {
		if err = os.Mkdir(destination, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.CommandContext(t.Context(), "bash", filepath.Join(root, installGoScript), f.profile, destination) // #nosec G204 -- The script is a fixed checkout file and the arguments are test data.
	command.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	data, err := command.CombinedOutput()
	return destination, string(data), err
}

func validGoFixture(t *testing.T) installGoFixture {
	t.Helper()
	data := goArchive(t, []tar.Header{
		{Name: "go/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "go/bin/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "go/bin/go", Typeflag: tar.TypeReg, Mode: 0o755},
	}, "#!/bin/sh\necho go version go1.27.5 host/arch\n")
	return installGoFixture{served: data, locked: data, profile: "public-host", url: "https://dl.google.com/go/go.tar.gz"}
}

func TestInstallGoUsesLockedArchive(t *testing.T) {
	t.Parallel()
	destination, output, err := validGoFixture(t).run(t)
	if err != nil {
		t.Fatalf("%v %s", err, output)
	}
	if want := filepath.Join(destination, "go", "bin"); strings.TrimSpace(output) != want {
		t.Errorf("output = %q, want %q", output, want)
	}
	if info, err := os.Stat(filepath.Join(destination, "go", "bin", "go")); err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("compiler = %v, %v; want an executable file", info, err)
	}
}

// TestInstallGoBoundsTransfer covers the options that limit a slow transfer.
// HTTP/1.1 is necessary because macOS curl does not retry a 503 over HTTP/2.
func TestInstallGoBoundsTransfer(t *testing.T) {
	t.Parallel()
	script, err := os.ReadFile(filepath.Join("../../../../..", installGoScript))
	if err != nil {
		t.Fatal(err)
	}
	for _, option := range []string{"--http1.1", "--retry 2", "--retry-max-time 60", "--max-time 120"} {
		if !strings.Contains(string(script), " "+option+" ") {
			t.Errorf("the transfer has no %s option", option)
		}
	}
}

func TestInstallGoPermitsRetryAfterRefusal(t *testing.T) {
	t.Parallel()
	fixture := validGoFixture(t)
	fixture.served = fixture.served[:len(fixture.served)-1]
	destination, output, err := fixture.run(t)
	if err == nil || !strings.Contains(output, "archive differs from the lock") {
		t.Fatalf("the truncated archive was accepted: %s", output)
	}
	if _, err = os.Stat(destination); !os.IsNotExist(err) {
		t.Errorf("a refused installation left its destination: %v", err)
	}
	root := filepath.Dir(destination)
	if err = os.WriteFile(filepath.Join(root, "served"), fixture.locked, 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), "bash", filepath.Join(root, installGoScript), fixture.profile, destination) // #nosec G204 -- Retry the fixed script with the same fixture arguments.
	command.Env = append(os.Environ(), "PATH="+filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	data, err := command.CombinedOutput()
	if err != nil || strings.TrimSpace(string(data)) != filepath.Join(destination, "go", "bin") {
		t.Fatalf("same-destination retry = %v, %s", err, data)
	}
}

func TestInstallGoKeepsForeignDestination(t *testing.T) {
	t.Parallel()
	fixture := validGoFixture(t)
	fixture.exists = true
	destination, output, err := fixture.run(t)
	if err == nil {
		t.Fatalf("the existing destination was accepted: %s", output)
	}
	if info, err := os.Stat(destination); err != nil || !info.IsDir() {
		t.Errorf("a refusal removed a directory that it did not create: %v", err)
	}
}

func TestInstallGoRefusals(t *testing.T) {
	t.Parallel()
	relocked := func(entries []tar.Header, content string) func(*testing.T, *installGoFixture) {
		return func(t *testing.T, f *installGoFixture) {
			t.Helper()
			f.served = goArchive(t, entries, content)
			f.locked = f.served
		}
	}
	for name, mutate := range map[string]func(*testing.T, *installGoFixture){
		"changed bytes": func(_ *testing.T, f *installGoFixture) {
			f.served = bytes.Clone(f.served)
			f.served[len(f.served)-1] ^= 1
		},
		"truncated archive": func(_ *testing.T, f *installGoFixture) { f.served = f.served[:len(f.served)-1] },
		"unlisted host":     func(_ *testing.T, f *installGoFixture) { f.profile = "other-host" },
		"insecure locator":  func(_ *testing.T, f *installGoFixture) { f.url = "http://dl.google.com/go/go.tar.gz" },
		"existing target":   func(_ *testing.T, f *installGoFixture) { f.exists = true },
		"member outside the root": relocked([]tar.Header{
			{Name: "go/bin/go", Typeflag: tar.TypeReg, Mode: 0o755}, {Name: "other/file", Typeflag: tar.TypeReg, Mode: 0o644}}, "x"),
		"linked member": relocked([]tar.Header{
			{Name: "go/bin/go", Typeflag: tar.TypeSymlink, Linkname: "/bin/true"}}, ""),
		"hard linked member": relocked([]tar.Header{
			{Name: "go/bin/go", Typeflag: tar.TypeReg, Mode: 0o755}, {Name: "go/bin/gofmt", Typeflag: tar.TypeLink, Linkname: "go/bin/go"}},
			"#!/bin/sh\necho go version go1.27.5 host/arch\n"),
		"excessive expansion": func(t *testing.T, f *installGoFixture) {
			t.Helper()
			f.limit = "1024"
		},
		"other compiler version": relocked([]tar.Header{
			{Name: "go/bin/go", Typeflag: tar.TypeReg, Mode: 0o755}}, "#!/bin/sh\necho go version go1.27.4 host/arch\n"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fixture := validGoFixture(t)
			mutate(t, &fixture)
			destination, output, err := fixture.run(t)
			if err == nil {
				t.Fatalf("the installation was accepted: %s", output)
			}
			if _, err := os.Stat(filepath.Join(destination, "go")); !os.IsNotExist(err) {
				t.Errorf("a refused installation left a compiler: %v", err)
			}
		})
	}
}
