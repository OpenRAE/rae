package governance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// checkoutRoot is the repository that supplies the real tooling authorities.
const checkoutRoot = "../../../.."

// toolingFixture is a copy of the tooling authorities and their consumer
// files. Cases edit it before it becomes a Git repository.
type toolingFixture struct {
	files map[string][]byte
}

func baseToolingPaths(t *testing.T) []string {
	t.Helper()
	paths := []string{licenseSnapshotPath, containerDockerfilePath, devcontainerConfigPath}
	for _, name := range toolingPolicyPaths {
		paths = append(paths, name, toolingSchemas[name])
	}
	paths = append(paths, checkoutWorkflowPaths(t)...)
	paths = append(paths, selectorConsumerPaths(t)...)
	paths = append(paths, licenseEvidencePaths(t)...)
	return append(paths, sourceSnapshotPaths(t)...)
}

// checkoutWorkflowPaths returns the checkout's workflow files.
func checkoutWorkflowPaths(t *testing.T) []string {
	t.Helper()
	workflows, err := filepath.Glob(filepath.Join(checkoutRoot, ".github/workflows/*.y*ml"))
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{}
	for _, name := range workflows {
		relative, err := filepath.Rel(checkoutRoot, name)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, filepath.ToSlash(relative))
	}
	return paths
}

// selectorConsumerPaths returns each consumer file of the selector bindings.
func selectorConsumerPaths(t *testing.T) []string {
	t.Helper()
	var bindings struct {
		Bindings []struct {
			Consumers []struct{ Path string } `json:"consumers"`
		} `json:"bindings"`
	}
	readCheckoutJSON(t, selectorBindingsPath, &bindings)
	paths := []string{}
	for _, binding := range bindings.Bindings {
		for _, consumer := range binding.Consumers {
			paths = append(paths, consumer.Path)
		}
	}
	return paths
}

// licenseEvidencePaths returns the module files and each recorded notice and
// provenance file of the license inventory.
func licenseEvidencePaths(t *testing.T) []string {
	t.Helper()
	var inventory licenseInventory
	readCheckoutJSON(t, licenseInventoryPath, &inventory)
	paths := []string{licenseModulePath, licenseModuleSumPath}
	for _, record := range inventory.Components {
		for _, evidence := range slices.Concat(record.Notices, record.Provenance) {
			paths = append(paths, evidence.Path)
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

// sourceSnapshotPaths returns the installed files of each source snapshot.
func sourceSnapshotPaths(t *testing.T) []string {
	t.Helper()
	var lock struct {
		Artifacts []struct {
			Class     string `json:"artifact_class"`
			Platforms []struct {
				Installed []struct{ Path string } `json:"installed_manifest"`
			} `json:"platforms"`
		} `json:"artifacts"`
	}
	readCheckoutJSON(t, artifactLockPath, &lock)
	paths := []string{}
	for _, artifact := range lock.Artifacts {
		if artifact.Class != "source-snapshot" {
			continue
		}
		for _, platform := range artifact.Platforms {
			for _, entry := range platform.Installed {
				paths = append(paths, entry.Path)
			}
		}
	}
	return paths
}

func readCheckoutJSON(t *testing.T, name string, target any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(checkoutRoot, name)) // #nosec G304 -- Callers name fixed tooling authorities in the trusted checkout.
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatal(err)
	}
}

func newToolingFixture(t *testing.T) *toolingFixture {
	t.Helper()
	fixture := &toolingFixture{files: map[string][]byte{}}
	for _, name := range baseToolingPaths(t) {
		data, err := os.ReadFile(filepath.Join(checkoutRoot, name)) // #nosec G304 -- Fixture paths come from the trusted checkout's own authorities.
		if err != nil {
			t.Fatal(err)
		}
		fixture.files[name] = data
	}
	return fixture
}

// edit decodes one JSON file, applies change and writes it back.
func (f *toolingFixture) edit(t *testing.T, name string, change func(map[string]any)) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(f.files[name]))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		t.Fatal(err)
	}
	applyFixtureChange(t, name, document, change)
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	f.files[name] = append(data, '\n')
}

// write materializes the fixture as a Git repository and returns its root.
func (f *toolingFixture) write(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, data := range f.files {
		testWrite(t, root, name, data)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		command := exec.CommandContext(t.Context(), "git", args...) // #nosec G204 -- The executable and its argument arrays are fixed.
		command.Dir = root
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, output)
		}
	}
	return root
}

// applyFixtureChange runs change on one decoded document. A fixture value of
// an unexpected shape panics in fixtureMap, fixtureList, or fixtureText; the
// panic fails the test.
func applyFixtureChange(t *testing.T, name string, document map[string]any, change func(map[string]any)) {
	t.Helper()
	defer func() {
		if failure := recover(); failure != nil {
			t.Fatalf("%s: %v", name, failure)
		}
	}()
	change(document)
}

// fixtureMap returns a fixture object, and panics on another shape.
func fixtureMap(value any) map[string]any {
	typed, ok := value.(map[string]any)
	if !ok {
		panic(fmt.Sprintf("fixture value %T is not an object", value))
	}
	return typed
}

// fixtureList returns a fixture array, and panics on another shape.
func fixtureList(value any) []any {
	typed, ok := value.([]any)
	if !ok {
		panic(fmt.Sprintf("fixture value %T is not an array", value))
	}
	return typed
}

// fixtureText returns a fixture string, and panics on another shape.
func fixtureText(value any) string {
	typed, ok := value.(string)
	if !ok {
		panic(fmt.Sprintf("fixture value %T is not a string", value))
	}
	return typed
}

func lockArtifact(document map[string]any, id string) map[string]any {
	for _, value := range fixtureList(document["artifacts"]) {
		if artifact := fixtureMap(value); artifact["artifact_id"] == id {
			return artifact
		}
	}
	panic("missing fixture artifact " + id)
}

func firstPlatform(artifact map[string]any) map[string]any {
	return fixtureMap(fixtureList(artifact["platforms"])[0])
}

func hostProfile(document map[string]any, id string) map[string]any {
	for _, value := range fixtureList(document["host_profiles"]) {
		if host := fixtureMap(value); host["host_profile_id"] == id {
			return host
		}
	}
	panic("missing fixture host " + id)
}

func linuxProfileEntry(document map[string]any) map[string]any {
	const id = "public-linux-x86_64"
	for _, value := range fixtureList(document["profiles"]) {
		if profile := fixtureMap(value); profile["profile_id"] == id {
			return profile
		}
	}
	panic("missing fixture profile " + id)
}
