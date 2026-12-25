package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/tooling/go/acquire"
)

const containerHost = "container-ubuntu-24.04-x86_64"

func TestContainerSelectsOneGoPayload(t *testing.T) {
	_, artifacts, err := hostSelection(checkout, containerHost)
	if err != nil {
		t.Fatal(err)
	}
	if id, payloadErr := goPayload(artifacts); payloadErr != nil || id != "go" {
		t.Errorf("goPayload() = %q, %v", id, payloadErr)
	}
	delete(artifacts, "go")
	_, err = goPayload(artifacts)
	wantError(t, err, "the container host profile must select exactly one Go payload")
}

// containerFixture rebinds the container profile's Go payload to a synthetic
// archive and serves it through the fetch seam. Its go command records each
// call and writes the requested build output.
func containerFixture(t *testing.T) (string, []byte) {
	t.Helper()
	const command = "#!/bin/sh\necho \"$@\" >> \"$GO_RECORD\"\nwhile [ $# -gt 0 ]; do\n  if [ \"$1\" = -o ]; then echo verifier > \"$2\"; fi\n  shift\ndone\n"
	data := tarGz(t, tarEntry{name: "go/bin/go", body: command}, tarEntry{name: "go/bin/tool", body: "tool"})
	root := fixtureRepository(t, rebind{artifact: "go", platform: "linux-x86_64", raw: data})
	previous := fetchFile
	fetchFile = func(_ context.Context, _ acquire.Request, destination string) error {
		return os.WriteFile(destination, data, 0o600)
	}
	t.Cleanup(func() { fetchFile = previous })
	return root, data
}

func TestPrepareKitBuildsAndReusesTheKit(t *testing.T) {
	root, data := containerFixture(t)
	kit := filepath.Join(t.TempDir(), "cache", "raes-bootstrap")
	if err := prepareKit(t.Context(), root, containerHost, kit); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(kit, "go", "current", "bin", "tool")); err != nil {
		t.Errorf("kit lacks the current Go toolchain: %v", err)
	}
	fetches := 0
	previous := fetchFile
	fetchFile = func(ctx context.Context, request acquire.Request, destination string) error {
		fetches++
		return previous(ctx, request, destination)
	}
	cached := filepath.Join(kit, "archives", "go", rawName(t, "go"))
	valid, err := os.ReadFile(cached) // #nosec G304 -- test-owned kit path.
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range [][]byte{valid, []byte("tampered")} {
		tampered := !bytes.Equal(content, valid)
		// #nosec G703 -- The test owns the kit in its private temporary directory.
		if writeErr := os.WriteFile(cached, content, 0o600); writeErr != nil {
			t.Fatal(writeErr)
		}
		if kitErr := prepareKit(t.Context(), root, containerHost, kit); kitErr != nil {
			t.Fatal(kitErr)
		}
		if tampered != (fetches == 1) {
			t.Errorf("fetches = %d with tampered = %t", fetches, tampered)
		}
	}
	if got, readErr := os.ReadFile(cached); /* #nosec G304 -- test-owned kit path. */ readErr != nil || string(got) != string(data) {
		t.Errorf("refetched Go archive differs: %v", readErr)
	}
	entries, err := os.ReadDir(filepath.Dir(kit))
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if err != nil || strings.Join(names, ",") != ".raes-bootstrap.lock,raes-bootstrap" {
		t.Errorf("kit parent = %v, %v; want only the kit and its replacement lock", names, err)
	}
}

// preparedContainer runs the complete setup in a checkout.
func preparedContainer(t *testing.T, arrange func(root string)) (string, string, string) {
	t.Helper()
	if platform, err := genericHostPlatform(); err != nil || platform != "linux-x86_64" {
		t.Skip("the container profile is qualified for Linux x86-64 only")
	}
	root, _ := containerFixture(t)
	t.Setenv("GO_RECORD", filepath.Join(t.TempDir(), "go-record"))
	tool := fakeProbe(t, "exit 0")
	previous := ensureTool
	ensureTool = func(context.Context, string, string, string) (string, error) { return tool, nil }
	t.Cleanup(func() { ensureTool = previous })
	arrange(root)
	kit := filepath.Join(t.TempDir(), "raes-bootstrap")
	var progress strings.Builder
	if err := PrepareContainer(t.Context(), root, kit, &progress); err != nil {
		t.Fatalf("PrepareContainer() error = %v\n%s", err, progress.String())
	}
	return root, kit, progress.String()
}

func hookCheckout(t *testing.T, root string) {
	t.Helper()
	git(t, root, "init", "--quiet")
	for name, content := range map[string]string{".gitleaks.toml": "title = \"rules\"\n", hookSource: "#!/bin/sh\nexit 0\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func git(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), gitExecutable, args...) // #nosec G204 -- Fixed client and test arguments.
	command.Dir = root
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestPrepareContainerInstallsTheNativeHook(t *testing.T) {
	root, kit, progress := preparedContainer(t, func(root string) { hookCheckout(t, root) })
	if !strings.Contains(progress, "Ready. Git hooks: installed.") {
		t.Errorf("progress = %q", progress)
	}
	for _, name := range []string{filepath.Join(kit, "bin", "goverify"), filepath.Join(kit, "bin", "gitleaks"), filepath.Join(root, ".git", "hooks", "pre-commit")} {
		if info, err := os.Lstat(name); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o100 == 0 {
			t.Errorf("%s is not an executable regular file: %v, %v", name, info, err)
		}
	}
	if got := git(t, root, "config", "--local", "--get", "raes.hookGitleaksBinary"); got != filepath.Join(kit, "bin", "gitleaks") {
		t.Errorf("scanner setting = %q", got)
	}
	config := git(t, root, "config", "--local", "--get", "raes.hookGitleaksConfig")
	data, err := fs.ReadFile(os.DirFS(kit), strings.TrimPrefix(config, kit+"/"))
	if err != nil || !strings.HasPrefix(config, kit) || string(data) != "title = \"rules\"\n" {
		t.Errorf("scanner configuration %q = %q, %v", config, data, err)
	}
	record, err := os.ReadFile(os.Getenv("GO_RECORD")) // #nosec G304 G703 -- The fixture owns the record of its Go command.
	if err != nil || strings.Count(string(record), "mod download") != 2 || strings.Count(string(record), "mod verify") != 2 || strings.Count(string(record), "./cmd/goverify") != 1 {
		t.Errorf("go calls = %q, %v", record, err)
	}
}

func TestPrepareContainerKeepsTheUsersHooks(t *testing.T) {
	const user = "#!/bin/sh\necho user\n"
	for name, arrange := range map[string]func(root string){
		"hook": func(root string) {
			if err := os.WriteFile(filepath.Join(root, ".git", "hooks", "pre-commit"), []byte(user), 0o700); err != nil { // #nosec G306 -- A Git hook must be executable.
				t.Fatal(err)
			}
		},
		"hooks path": func(root string) { git(t, root, "config", "--local", "core.hooksPath", "/elsewhere") },
	} {
		t.Run(name, func(t *testing.T) {
			root, _, progress := preparedContainer(t, func(root string) {
				hookCheckout(t, root)
				if err := os.MkdirAll(filepath.Join(root, ".git", "hooks"), 0o750); err != nil {
					t.Fatal(err)
				}
				arrange(root)
			})
			if !strings.Contains(progress, "Git hooks: skipped") {
				t.Errorf("progress = %q", progress)
			}
			want := map[string]string{"hook": user}[name]
			data, err := os.ReadFile(filepath.Join(root, ".git", "hooks", "pre-commit")) // #nosec G304 -- test-owned checkout.
			if string(data) != want || (err == nil) != (want != "") {
				t.Errorf("pre-commit hook = %q, %v", data, err)
			}
		})
	}
}

func TestPrepareContainerSkipsAnUnavailableGitDirectory(t *testing.T) {
	_, _, progress := preparedContainer(t, func(string) {})
	if !strings.Contains(progress, "Ready. Git hooks: skipped") {
		t.Errorf("progress = %q", progress)
	}
}

func TestFetchKeepsTheSchemaConfigurationError(t *testing.T) {
	root := fixtureRepository(t)
	name := filepath.Join(root, "implementations/tooling/schemas/artifact-lock.schema.json")
	data, err := os.ReadFile(name) // #nosec G304 -- The schema copy in this test's private repository.
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if setupErr := json.Unmarshal(data, &schema); setupErr != nil {
		t.Fatal(setupErr)
	}
	schema["pattern"] = "(?<=x)"
	if data, err = json.Marshal(schema); err != nil {
		t.Fatal(err)
	}
	if setupErr := os.WriteFile(name, data, 0o600); setupErr != nil {
		t.Fatal(setupErr)
	}
	_, err = Fetch(t.Context(), root, FetchRequest{HostProfileID: ubuntu, Kit: t.TempDir(), ArtifactIDs: []string{"go"}})
	if category, known := fault.CategoryOf(err); !known || category != fault.InvalidInput || !strings.Contains(err.Error(), "schema pattern") {
		t.Errorf("Fetch() error = %v, want the schema configuration error", err)
	}
}
