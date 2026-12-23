package bootstrap

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/tooling/go/acquire"
	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
)

const ubuntu = "public-ubuntu-24.04-x86_64"

func wantError(t *testing.T, err error, message string) {
	t.Helper()
	if err == nil || err.Error() != message {
		t.Errorf("error = %v, want %q", err, message)
	}
}

func TestSetupPlanAndProofSupport(t *testing.T) {
	plan, err := SetupPlan(checkout, "public-macos-arm64")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Outcome != "not-run" || plan.ReasonCode != "operator-installs-native-prerequisites" || !cmp.Equal(plan.TrustRootRefs, plan.HostTrustRootRefs) {
		t.Errorf("SetupPlan() = %+v", plan)
	}
	if _, err := SetupPlan(checkout, "absent-host"); err == nil {
		t.Error("an unknown host produced a plan")
	}
	for platform, want := range map[string]string{"linux-x86_64": "required", "linux-arm64": "unsupported", "macos-arm64": "unsupported"} {
		if got := ProofSupport(platform); got.ProofSupport != want || got.PlatformID != platform {
			t.Errorf("ProofSupport(%s) = %+v", platform, got)
		}
	}
}

func fakeProbe(t *testing.T, script string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(name, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { // #nosec G306 -- The fake probe must be executable; only the owner has access.
		t.Fatal(err)
	}
	return name
}

func TestInspectSanitizesEachObservation(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, []byte("roots"), 0o600); err != nil {
		t.Fatal(err)
	}
	probes := []nativeProbe{
		{capability: "git", executable: fakeProbe(t, "echo 'git version 2.43.0'")},
		{capability: curlCapability, executable: fakeProbe(t, "echo 'curl 8.3.0'"), minimum: [3]int{8, 4, 0}},
		{capability: "sha256", executable: fakeProbe(t, "exit 3")},
		{capability: "gh-cli", executable: filepath.Join(t.TempDir(), "absent")},
		{capability: "uv", executable: fakeProbe(t, "printf '\\377'")},
		{capability: "cpython", executable: fakeProbe(t, "head -c 9000 /dev/zero | tr '\\0' a")},
		{capability: "generic-tools", executable: fakeProbe(t, "echo none")},
		{capability: "ca-roots", file: file, missing: "ca-store-unavailable"},
		{capability: "base-image", file: filepath.Join(t.TempDir(), "absent"), missing: "font-unavailable"},
		{capability: "native-repository", executable: fakeProbe(t, "echo 'C.utf8'"), expected: "C.utf8"},
	}
	previous := hostPaths
	hostPaths = func(bool) []nativeProbe { return probes }
	t.Cleanup(func() { hostPaths = previous })
	results, err := Inspect(context.Background(), checkout, ubuntu)
	if err != nil {
		t.Fatal(err)
	}
	want := []Capability{
		{CapabilityID: "git", Outcome: "passed", Version: "2.43.0"},
		{CapabilityID: curlCapability, Outcome: "failed", ReasonCode: reasonVersion},
		{CapabilityID: "sha256", Outcome: "failed", ReasonCode: "native-client-exit"},
		{CapabilityID: "gh-cli", Outcome: "failed", ReasonCode: reasonUnavailed},
		{CapabilityID: "uv", Outcome: "failed", ReasonCode: reasonVersion},
		{CapabilityID: "cpython", Outcome: "failed", ReasonCode: "native-client-output-limit"},
		{CapabilityID: "generic-tools", Outcome: "failed", ReasonCode: reasonVersion},
		{CapabilityID: "ca-roots", Outcome: "passed", ObservedIdentity: digest([]byte("roots"))},
		{CapabilityID: "base-image", Outcome: "failed", ReasonCode: "font-unavailable"},
		{CapabilityID: "native-repository", Outcome: "passed", Version: "C.utf8"},
	}
	if diff := cmp.Diff(want, results); diff != "" {
		t.Errorf("Inspect() (-want +got):\n%s", diff)
	}
	if len(hostPathsDefault(true)) == 0 || len(hostPathsDefault(false)) == 0 {
		t.Error("the audited capability map is empty")
	}
}

func hostPathsDefault(linux bool) []nativeProbe {
	previous := hostPaths
	defer func() { hostPaths = previous }()
	return previous(linux)
}

func TestFetchRefusesBeforeAnyTransfer(t *testing.T) {
	kit := t.TempDir()
	if _, err := Fetch(context.Background(), checkout, FetchRequest{HostProfileID: ubuntu, Kit: filepath.Join(kit, "absent"), ArtifactIDs: []string{"uv"}}); err == nil {
		t.Error("a missing kit was admitted")
	}
	tests := map[string]struct {
		request FetchRequest
		want    string
	}{
		"unreviewed": {FetchRequest{HostProfileID: ubuntu, Kit: kit, ArtifactIDs: []string{"mcrl2"}}, "bootstrap fetch must select reviewed payload ids"},
		"empty":      {FetchRequest{HostProfileID: ubuntu, Kit: kit}, "bootstrap fetch must select reviewed payload ids"},
		"locator":    {FetchRequest{HostProfileID: ubuntu, Kit: kit, ArtifactIDs: []string{"uv", "go"}, LocatorRef: "x"}, "bootstrap locator selection requires exactly one artifact"},
		"unapproved": {FetchRequest{HostProfileID: ubuntu, Kit: kit, ArtifactIDs: []string{"uv"}, LocatorRef: "unreviewed"}, "bootstrap locator is not approved by the reviewed lock"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Fetch(context.Background(), checkout, tc.request)
			wantError(t, err, tc.want)
		})
	}
	if _, err := os.Stat(filepath.Join(kit, "archives")); err == nil {
		t.Error("a refused fetch created the archive tree")
	}
	kitArchive(t, kit, "uv", rawName(t, "uv"), []byte("existing"))
	_, err := Fetch(context.Background(), checkout, FetchRequest{HostProfileID: ubuntu, Kit: kit, ArtifactIDs: []string{"uv"}})
	wantError(t, err, "bootstrap uv raw target already exists")
	linked := t.TempDir()
	if linkErr := os.Symlink(t.TempDir(), filepath.Join(linked, "archives")); linkErr != nil {
		t.Fatal(linkErr)
	}
	_, err = Fetch(context.Background(), checkout, FetchRequest{HostProfileID: ubuntu, Kit: linked, ArtifactIDs: []string{"uv"}})
	wantError(t, err, "unsafe uv cache directory")
	oversized := fixtureRepository(t, rebind{artifact: "uv", platform: "linux-x86_64", change: func(_, platform map[string]any) {
		asMap(t, asSlice(t, platform["raw_manifest"])[0])["size"] = 300 * 1024 * 1024
	}})
	_, err = Fetch(context.Background(), oversized, FetchRequest{HostProfileID: ubuntu, Kit: t.TempDir(), ArtifactIDs: []string{"uv"}})
	wantError(t, err, "bootstrap uv lock selection is outside the transfer contract")
}

func useFetch(t *testing.T, write func(path string) error, refused bool) {
	t.Helper()
	previous := fetchFile
	fetchFile = func(_ context.Context, request acquire.Request, destination string) error {
		if refused {
			return errors.Join(failure(request.ArtifactID + " acquisition failed: curl-transfer-failed"))
		}
		return write(destination)
	}
	t.Cleanup(func() { fetchFile = previous })
}

func TestFetchPublishesOnlyVerifiedPayloads(t *testing.T) {
	payload := []byte("uv payload")
	root := fixtureRepository(t, rebind{artifact: "uv", platform: "linux-x86_64", raw: payload})
	kit := t.TempDir()
	useFetch(t, func(path string) error { return os.WriteFile(path, payload, 0o600) }, false)
	got, err := Fetch(context.Background(), root, FetchRequest{HostProfileID: ubuntu, Kit: kit, ArtifactIDs: []string{"uv", "uv"}, LocatorRef: "official-github-release"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Payload{{ArtifactID: "uv", Path: "archives/uv/" + rawName(t, "uv"), SHA256: digest(payload), Size: int64(len(payload))}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Fetch() (-want +got):\n%s", diff)
	}
	entries, err := os.ReadDir(filepath.Join(kit, "archives", "uv"))
	if err != nil || len(entries) != 1 {
		t.Errorf("archive directory = %v, %v; want only the payload", entries, err)
	}
	refusedKit := t.TempDir()
	useFetch(t, nil, true)
	_, err = Fetch(context.Background(), root, FetchRequest{HostProfileID: ubuntu, Kit: refusedKit, ArtifactIDs: []string{"uv"}})
	wantError(t, err, "bootstrap uv raw payload failed exact verification")
	entries, _ = os.ReadDir(filepath.Join(refusedKit, "archives", "uv"))
	if len(entries) != 0 {
		t.Errorf("a refused fetch left %d objects", len(entries))
	}
}

func goArchive(t *testing.T, root string, extra ...tarEntry) []byte {
	t.Helper()
	entries := []tarEntry{{name: root + "/", typeflag: tar.TypeDir}, {name: root + "/bin/tool", body: "tool", mode: 0o4755},
		{name: root + "/lib/data", body: "data", mode: 0o666}, {name: root + "/bin/alias", typeflag: tar.TypeSymlink, link: "tool"}}
	return tarGz(t, append(entries, extra...)...)
}

func TestInstallGoExtractsWithTheDataFilter(t *testing.T) {
	archive := goArchive(t, "go")
	root := fixtureRepository(t, rebind{artifact: "go", platform: "linux-x86_64", raw: archive})
	kit := t.TempDir()
	kitArchive(t, kit, "go", rawName(t, "go"), archive)
	got, err := InstallGo(t.Context(), root, ubuntu, kit, "go")
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "go/go1.27.5" {
		t.Errorf("InstallGo() = %+v", got)
	}
	for name, want := range map[string]os.FileMode{"bin/tool": 0o755, "lib/data": 0o644} {
		info, statErr := os.Lstat(filepath.Join(kit, "go", "go1.27.5", name))
		if statErr != nil {
			t.Fatalf("%s: %v", name, statErr)
		}
		if info.Mode().Perm() != want || info.Mode()&os.ModeSetuid != 0 {
			t.Errorf("%s mode = %v; want %v", name, info.Mode(), want)
		}
	}
	_, err = InstallGo(t.Context(), root, ubuntu, kit, "go")
	wantError(t, err, "bootstrap Go destination must be new")
	_, err = InstallGo(t.Context(), root, ubuntu, kit, "absent")
	wantError(t, err, "bootstrap Go payload is not selected by the host profile")
}

func TestInstallRefusesUnsafeArchives(t *testing.T) {
	tests := map[string]struct {
		archive []byte
		want    string
	}{
		"other root":      {goArchive(t, "golang"), "bootstrap Go archive has an unexpected root"},
		"escaping member": {goArchive(t, "go", tarEntry{name: "go/../../escape", body: "x"}), "bootstrap Go archive could not be extracted safely"},
		"escaping link":   {goArchive(t, "go", tarEntry{name: "go/up", typeflag: tar.TypeSymlink, link: "../.."}), "bootstrap Go archive could not be extracted safely"},
		"absolute link":   {goArchive(t, "go", tarEntry{name: "go/abs", typeflag: tar.TypeSymlink, link: "/etc"}), "bootstrap Go archive could not be extracted safely"},
		"root link escape": {goArchive(t, "go", tarEntry{name: "go/self", typeflag: tar.TypeSymlink, link: ".."},
			tarEntry{name: "go/out", typeflag: tar.TypeSymlink, link: "self/.."}), "bootstrap Go archive could not be extracted safely"},
		"device":            {goArchive(t, "go", tarEntry{name: "go/dev", typeflag: tar.TypeChar}), "bootstrap Go archive could not be extracted safely"},
		"no root directory": {tarGz(t, tarEntry{name: "go", body: "file"}), "bootstrap Go archive omits its payload root"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			root := fixtureRepository(t, rebind{artifact: "go", platform: "linux-x86_64", raw: tc.archive})
			kit := t.TempDir()
			kitArchive(t, kit, "go", rawName(t, "go"), tc.archive)
			_, err := InstallGo(t.Context(), root, ubuntu, kit, "go")
			wantError(t, err, tc.want)
			if _, statErr := os.Lstat(filepath.Join(kit, "go", "go1.27.5")); statErr == nil {
				t.Error("a refused archive left a destination")
			}
		})
	}
	kit := t.TempDir()
	kitArchive(t, kit, "go", rawName(t, "go"), []byte("tampered"))
	_, err := InstallGo(t.Context(), checkout, ubuntu, kit, "go")
	wantError(t, err, "bootstrap Go archive differs from the validated lock")
}

func TestInstallPythonAndUV(t *testing.T) {
	python := goArchive(t, "python")
	uv := tarGz(t, tarEntry{name: "uv-x86_64/", typeflag: tar.TypeDir}, tarEntry{name: "uv-x86_64/uv", body: "uv", mode: 0o644}, tarEntry{name: "uv-x86_64/uvx", body: "uvx", mode: 0o644})
	root := fixtureRepository(t, rebind{artifact: "cpython-3.14", platform: "linux-x86_64", raw: python}, rebind{artifact: "uv", platform: "linux-x86_64", raw: uv})
	kit := t.TempDir()
	kitArchive(t, kit, "cpython-3.14", rawName(t, "cpython-3.14"), python)
	kitArchive(t, kit, "uv", rawName(t, "uv"), uv)
	if got, err := InstallPython(t.Context(), root, ubuntu, kit, "cpython-3.14"); err != nil || got.Path != "python/cpython-3.14.7" {
		t.Errorf("InstallPython() = %+v, %v", got, err)
	}
	got, err := InstallUV(t.Context(), root, ubuntu, kit, "uv")
	if err != nil || got != (KitPath{ArtifactID: "uv", Path: "bin/uv", ExtraPath: "bin/uvx"}) {
		t.Fatalf("InstallUV() = %+v, %v", got, err)
	}
	if info, statErr := os.Stat(filepath.Join(kit, "bin", "uvx")); statErr != nil || info.Mode().Perm()&0o111 != 0o111 {
		t.Errorf("uvx mode = %v, %v", info, statErr)
	}
	_, err = InstallUV(t.Context(), root, ubuntu, kit, "uv")
	wantError(t, err, "bootstrap uv destination uv must be new")
	for name, archive := range map[string][]byte{
		"two roots":   tarGz(t, tarEntry{name: "a/uv", body: "uv"}, tarEntry{name: "b/uvx", body: "uvx"}),
		"symlink":     tarGz(t, tarEntry{name: "a/uv", body: "uv"}, tarEntry{name: "a/uvx", typeflag: tar.TypeSymlink, link: "uv"}),
		"missing uvx": tarGz(t, tarEntry{name: "a/uv", body: "uv"}),
		"dot root":    tarGz(t, tarEntry{name: "./uv", body: "uv"}),
	} {
		t.Run(name, func(t *testing.T) {
			root := fixtureRepository(t, rebind{artifact: "uv", platform: "linux-x86_64", raw: archive})
			kit := t.TempDir()
			kitArchive(t, kit, "uv", rawName(t, "uv"), archive)
			_, err := InstallUV(t.Context(), root, ubuntu, kit, "uv")
			if err == nil || !strings.HasPrefix(err.Error(), "bootstrap uv archive") {
				t.Errorf("InstallUV() error = %v", err)
			}
			if entries, readErr := os.ReadDir(filepath.Join(kit, "bin")); readErr != nil || len(entries) != 0 {
				t.Errorf("kit bin after a failed install = %v, %v; want empty", entries, readErr)
			}
		})
	}
}

func TestUVClientsInstallTogether(t *testing.T) {
	uv := tarGz(t, tarEntry{name: "a/uv", body: "uv"}, tarEntry{name: "a/uvx", body: "uvx"})
	root := fixtureRepository(t, rebind{artifact: "uv", platform: "linux-x86_64", raw: uv})
	occupied := t.TempDir()
	kitArchive(t, occupied, "uv", rawName(t, "uv"), uv)
	if err := os.MkdirAll(filepath.Join(occupied, "bin"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(occupied, "bin", "uvx"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := InstallUV(t.Context(), root, ubuntu, occupied, "uv")
	wantError(t, err, "bootstrap uv destination uvx must be new")
	if _, statErr := os.Lstat(filepath.Join(occupied, "bin", "uv")); statErr == nil {
		t.Error("uv was installed although uvx could not be")
	}
	previous := renameClient
	t.Cleanup(func() { renameClient = previous })
	renameClient = func(kit *os.Root, source, target string) error {
		if filepath.Base(target) == "uvx" {
			return os.ErrPermission
		}
		return kit.Rename(source, target)
	}
	kit := t.TempDir()
	kitArchive(t, kit, "uv", rawName(t, "uv"), uv)
	_, err = InstallUV(t.Context(), root, ubuntu, kit, "uv")
	wantError(t, err, "bootstrap uv payload could not install its uvx client in the kit root")
	if entries, readErr := os.ReadDir(filepath.Join(kit, "bin")); readErr != nil || len(entries) != 0 {
		t.Errorf("kit bin after a failed uvx move = %v, %v; want empty", entries, readErr)
	}
}

func TestUVInstallStaysInsideTheKit(t *testing.T) {
	uv := tarGz(t, tarEntry{name: "a/uv", body: "uv"}, tarEntry{name: "a/uvx", body: "uvx"})
	root := fixtureRepository(t, rebind{artifact: "uv", platform: "linux-x86_64", raw: uv})
	outside := t.TempDir()
	unrelated := filepath.Join(outside, "uv")
	kit := t.TempDir()
	kitArchive(t, kit, "uv", rawName(t, "uv"), uv)
	previous := renameClient
	t.Cleanup(func() { renameClient = previous })
	// The bin directory becomes a link to another directory after uv moved.
	renameClient = func(held *os.Root, source, target string) error {
		if filepath.Base(target) != "uvx" {
			return held.Rename(source, target)
		}
		bin := filepath.Join(kit, "bin")
		return errors.Join(os.Rename(bin, filepath.Join(kit, "moved")), os.WriteFile(unrelated, []byte("unrelated"), 0o600), os.Symlink(outside, bin), os.ErrPermission)
	}
	_, err := InstallUV(t.Context(), root, ubuntu, kit, "uv")
	wantError(t, err, "bootstrap uv payload could not install its uvx client in the kit root")
	if data, readErr := os.ReadFile(unrelated); readErr != nil || string(data) != "unrelated" { // #nosec G304 -- The test owns this temporary path.
		t.Errorf("cleanup changed a file outside the kit: %q, %v", data, readErr)
	}
	// A link that exists before the installation receives no client.
	renameClient = previous
	if err = os.Remove(unrelated); err != nil {
		t.Fatal(err)
	}
	_, err = InstallUV(t.Context(), root, ubuntu, kit, "uv")
	wantError(t, err, "bootstrap uv payload could not install its uv client in the kit root")
	if entries, readErr := os.ReadDir(outside); readErr != nil || len(entries) != 0 {
		t.Errorf("installation wrote outside the kit: %v, %v", entries, readErr)
	}
}

func TestGenericToolsQualification(t *testing.T) {
	ok, failing := fakeProbe(t, "exit 0"), fakeProbe(t, "exit 4")
	previousEnsure, previousHost := ensureTool, genericHostPlatform
	t.Cleanup(func() { ensureTool, genericHostPlatform = previousEnsure, previousHost })
	ensureTool = func(_ context.Context, _, id, _ string) (string, error) {
		switch id {
		case "gitleaks":
			return failing, nil
		case "vale":
			return filepath.Join(t.TempDir(), "absent"), nil
		}
		return ok, nil
	}
	result, err := GenericTools(context.Background(), checkout, "")
	if err != nil {
		t.Fatal(err)
	}
	reasons := map[string]string{}
	for _, item := range result.Results {
		reasons[item.CapabilityID] = item.Outcome + ":" + item.ReasonCode + item.Version
	}
	want := map[string]string{"conftest": "passed:0.68.0", "gitleaks": "failed:native-client-exit", "osv-scanner": "passed:2.7.0", "vale": "failed:native-client-unavailable"}
	if result.Outcome != "failed" || !cmp.Equal(want, reasons) {
		t.Errorf("GenericTools() = %+v", result)
	}
	_, err = GenericTools(context.Background(), checkout, filepath.Join(t.TempDir(), "absent"))
	wantError(t, err, "generic-tool local input root must be a regular directory")
	genericHostPlatform = func() (string, error) { return "macos-x86_64", nil }
	_, err = GenericTools(context.Background(), checkout, t.TempDir())
	wantError(t, err, "generic-tool local inputs do not support this host platform")
	genericHostPlatform = func() (string, error) { return "linux-x86_64", nil }
	paths := map[string]string{}
	ensureTool = func(_ context.Context, _, id, local string) (string, error) {
		paths[id] = local
		return ok, nil
	}
	inputs := t.TempDir()
	if result, err := GenericTools(context.Background(), checkout, inputs); err != nil || result.Outcome != "passed" {
		t.Fatalf("GenericTools(local) = %+v, %v", result, err)
	}
	if paths["vale"] != filepath.Join(inputs, "archives", "vale", rawName(t, "vale")) {
		t.Errorf("vale local input = %s", paths["vale"])
	}
}

func TestDevcontainerImagePlan(t *testing.T) {
	plan, err := DevcontainerImage(checkout, "container-ubuntu-24.04-x86_64")
	if err != nil {
		t.Fatal(err)
	}
	if plan.OCIPlatform != "linux/amd64" || !strings.HasPrefix(plan.BaseImageDigest, "sha256:") || !strings.HasSuffix(plan.BaseImageReference, "@"+plan.BaseImageDigest) {
		t.Errorf("DevcontainerImage() = %+v", plan)
	}
	_, err = DevcontainerImage(checkout, ubuntu)
	wantError(t, err, "host profile must name the reviewed development base image artifact")
	if id, profileErr := containerHostProfile(checkout, "linux-x86_64"); profileErr != nil || id != "container-ubuntu-24.04-x86_64" {
		t.Errorf("containerHostProfile() = %s, %v", id, profileErr)
	}
	_, err = containerHostProfile(checkout, "macos-arm64")
	wantError(t, err, "no reviewed development container profile is qualified for macos-arm64")
}

func TestKitReplacementRestoresThePreviousKit(t *testing.T) {
	base := t.TempDir()
	kit, staging := filepath.Join(base, "raes-bootstrap"), filepath.Join(base, ".raes-bootstrap-staging-1")
	for _, dir := range []string{kit, staging} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "marker"), []byte(filepath.Base(dir)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	previous := renameKit
	renameKit = func(string, string) error { return os.ErrPermission }
	err := replaceKit(staging, kit)
	renameKit = previous
	wantError(t, err, "the bootstrap kit could not be replaced")
	if data, err := os.ReadFile(filepath.Join(kit, "marker")); err != nil || string(data) != "raes-bootstrap" { // #nosec G304 -- A marker in this test's private temporary kit.
		t.Errorf("restored kit marker = %q, %v", data, err)
	}
	if err := replaceKit(staging, kit); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(kit, "marker")); err != nil || !strings.HasPrefix(string(data), ".raes-bootstrap-staging") { // #nosec G304 -- A marker in this test's private temporary kit.
		t.Errorf("replaced kit marker = %q, %v", data, err)
	}
}

func TestContainerHelpers(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/cache")
	if kit, err := DefaultKit(); err != nil || kit != "/cache/raes-bootstrap" {
		t.Errorf("DefaultKit() = %s, %v", kit, err)
	}
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "/home/dev")
	if kit, err := DefaultKit(); err != nil || kit != "/home/dev/.cache/raes-bootstrap" {
		t.Errorf("DefaultKit(home) = %s, %v", kit, err)
	}
	checkRelocated(t)
	if err := runSetup(context.Background(), t.TempDir(), nil, []string{fakeProbe(t, "exit 3"), "a", "b"}); err == nil || !strings.HasSuffix(err.Error(), "failed with exit code 3") {
		t.Errorf("runSetup(exit) error = %v", err)
	}
	if err := runSetup(context.Background(), t.TempDir(), nil, []string{filepath.Join(t.TempDir(), "absent"), "x"}); err == nil || !strings.HasSuffix(err.Error(), "could not run") {
		t.Errorf("runSetup(missing) error = %v", err)
	}
	hooks, err := installHooks(context.Background(), t.TempDir(), t.TempDir())
	if err != nil || !strings.HasPrefix(hooks, "skipped") {
		t.Errorf("installHooks() = %q, %v", hooks, err)
	}
}

func TestPayloadIdentitiesMustBeUnique(t *testing.T) {
	_, artifacts, err := hostSelection(checkout, "container-ubuntu-24.04-x86_64")
	if err != nil {
		t.Fatal(err)
	}
	ids, err := payloadIDs(artifacts)
	if err != nil || ids[1] != "uv" || ids[2] != "go" {
		t.Errorf("payloadIDs() = %v, %v", ids, err)
	}
	delete(artifacts, "go")
	_, err = payloadIDs(artifacts)
	wantError(t, err, "the container host profile must select exactly one CPython, one uv, and one Go payload")
}

func TestInstallTemporal(t *testing.T) {
	binary := "temporal binary"
	archive := tarGz(t, tarEntry{name: "temporal", body: binary}, tarEntry{name: "LICENSE", body: "license"})
	root := fixtureRepository(t, rebind{artifact: "temporal-cli-runtime-test", platform: "linux-x86_64", raw: archive, installed: map[string]string{"temporal": binary}})
	dir := t.TempDir()
	input := filepath.Join(dir, "temporal.tar.gz")
	if err := os.WriteFile(input, archive, 0o600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(dir, "bin", "temporal")
	if err := InstallTemporal(root, input, destination); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(destination); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("destination = %v, %v", info, err)
	}
	if err := os.WriteFile(input, []byte("tampered archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantError(t, InstallTemporal(root, input, destination), "Temporal CLI input does not match its reviewed identity")
	twoMembers := tarGz(t, tarEntry{name: "temporal", body: binary}, tarEntry{name: "./temporal", body: binary})
	root = fixtureRepository(t, rebind{artifact: "temporal-cli-runtime-test", platform: "linux-x86_64", raw: twoMembers, installed: map[string]string{"temporal": binary}})
	if err := os.WriteFile(input, twoMembers, 0o600); err != nil {
		t.Fatal(err)
	}
	wantError(t, InstallTemporal(root, input, destination), "Temporal CLI input has an invalid executable layout")
	wrong := tarGz(t, tarEntry{name: "temporal", body: "temporal BINARY"})
	root = fixtureRepository(t, rebind{artifact: "temporal-cli-runtime-test", platform: "linux-x86_64", raw: wrong, installed: map[string]string{"temporal": binary}})
	if err := os.WriteFile(input, wrong, 0o600); err != nil {
		t.Fatal(err)
	}
	wantError(t, InstallTemporal(root, input, destination), "Temporal CLI executable does not match its reviewed identity")
}

// checkRelocated detects a project environment whose scripts name another
// environment path.
func checkRelocated(t *testing.T) {
	t.Helper()
	venv := filepath.Join(t.TempDir(), ".venv")
	if err := os.MkdirAll(filepath.Join(venv, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(venv, "bin", "tool")
	if err := os.WriteFile(script, []byte("#!"+filepath.Join(venv, "bin", "python")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if relocated(venv) {
		t.Error("a local environment was reported as relocated")
	}
	if err := os.WriteFile(script, []byte("#!/elsewhere/.venv/bin/python\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !relocated(venv) {
		t.Error("a relocated environment was not detected")
	}
	if relocated(filepath.Join(t.TempDir(), "absent")) {
		t.Error("a missing environment was reported as relocated")
	}
}

// containerFixture rebinds the container profile's payloads to synthetic
// archives and serves them through the fetch seam.
func containerFixture(t *testing.T) (string, map[string][]byte) {
	t.Helper()
	uv := tarGz(t, tarEntry{name: "uv-x86_64/", typeflag: tar.TypeDir}, tarEntry{name: "uv-x86_64/uv", body: "#!/bin/sh\necho \"$@\" >> \"$UV_RECORD\"\n"},
		tarEntry{name: "uv-x86_64/uvx", body: "uvx"})
	archives := map[string][]byte{"cpython-3.14": goArchive(t, "python"), "uv": uv, "go": goArchive(t, "go")}
	rebinds := []rebind{}
	for id, data := range archives {
		rebinds = append(rebinds, rebind{artifact: id, platform: "linux-x86_64", raw: data})
	}
	root := fixtureRepository(t, rebinds...)
	previous := fetchFile
	fetchFile = func(_ context.Context, request acquire.Request, destination string) error {
		return os.WriteFile(destination, archives[request.ArtifactID], 0o600)
	}
	t.Cleanup(func() { fetchFile = previous })
	return root, archives
}

func TestPrepareKitBuildsAndReusesTheKit(t *testing.T) {
	root, archives := containerFixture(t)
	kit := filepath.Join(t.TempDir(), "cache", "raes-bootstrap")
	if err := prepareKit(context.Background(), root, "container-ubuntu-24.04-x86_64", kit); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bin/uv", "bin/uvx", "python/current/bin/tool", "go/current/bin/tool"} {
		if _, err := os.Stat(filepath.Join(kit, name)); err != nil {
			t.Errorf("kit lacks %s: %v", name, err)
		}
	}
	fetches := 0
	previous := fetchFile
	fetchFile = func(ctx context.Context, request acquire.Request, destination string) error {
		fetches++
		return previous(ctx, request, destination)
	}
	if err := os.WriteFile(filepath.Join(kit, "archives", "uv", rawName(t, "uv")), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := prepareKit(context.Background(), root, "container-ubuntu-24.04-x86_64", kit); err != nil {
		t.Fatal(err)
	}
	if fetches != 1 {
		t.Errorf("fetches after tampering = %d, want only uv", fetches)
	}
	if data, err := os.ReadFile(filepath.Join(kit, "archives", "uv", rawName(t, "uv"))); /* #nosec G304 -- test-owned kit path. */ err != nil || string(data) != string(archives["uv"]) {
		t.Errorf("refetched uv = %v", err)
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

func TestPrepareContainerRunsEverySetupStep(t *testing.T) {
	if platform, err := genericHostPlatform(); err != nil || platform != "linux-x86_64" {
		t.Skip("the container profile is qualified for Linux x86-64 only")
	}
	root, _ := containerFixture(t)
	record := filepath.Join(t.TempDir(), "uv-record")
	t.Setenv("UV_RECORD", record)
	previous := ensureTool
	tool := fakeProbe(t, "exit 0")
	ensureTool = func(context.Context, string, string, string) (string, error) { return tool, nil }
	t.Cleanup(func() { ensureTool = previous })
	kit := filepath.Join(t.TempDir(), "raes-bootstrap")
	var progress strings.Builder
	if err := PrepareContainer(context.Background(), root, kit, &progress); err != nil {
		t.Fatalf("PrepareContainer() error = %v\n%s", err, progress.String())
	}
	if !strings.Contains(progress.String(), "Ready. Git hooks: skipped") {
		t.Errorf("progress = %q", progress.String())
	}
	data, err := os.ReadFile(record) // #nosec G304 -- test-owned record path.
	if err != nil || strings.Count(string(data), "sync --project") != 2 {
		t.Errorf("uv calls = %q, %v", data, err)
	}
}

func TestArchiveTraversalLimits(t *testing.T) {
	previous := kitLimits
	t.Cleanup(func() { kitLimits = previous })
	archiveData := goArchive(t, "go")
	root := fixtureRepository(t, rebind{artifact: "go", platform: "linux-x86_64", raw: archiveData})
	for name, limits := range map[string]archive.Limits{"members": {Files: 3, Bytes: 1 << 20}, "bytes": {Files: 100, Bytes: 5}} {
		t.Run(name, func(t *testing.T) {
			kitLimits = limits
			kit := t.TempDir()
			kitArchive(t, kit, "go", rawName(t, "go"), archiveData)
			_, err := InstallGo(t.Context(), root, ubuntu, kit, "go")
			wantError(t, err, "bootstrap Go archive could not be extracted safely")
			if _, statErr := os.Lstat(filepath.Join(kit, "go", "go1.27.5")); statErr == nil {
				t.Error("an over-budget archive was published")
			}
		})
	}
	kitLimits = archive.Limits{Files: 1, Bytes: 1 << 20}
	binary := "temporal binary"
	temporal := tarGz(t, tarEntry{name: "LICENSE", body: "license"}, tarEntry{name: "temporal", body: binary})
	root = fixtureRepository(t, rebind{artifact: "temporal-cli-runtime-test", platform: "linux-x86_64", raw: temporal, installed: map[string]string{"temporal": binary}})
	input := filepath.Join(t.TempDir(), "temporal.tar.gz")
	if err := os.WriteFile(input, temporal, 0o600); err != nil {
		t.Fatal(err)
	}
	wantError(t, InstallTemporal(root, input, filepath.Join(t.TempDir(), "temporal")), "Temporal CLI input has an invalid executable layout")
	kitLimits = previous
	wantError(t, InstallTemporal(root, filepath.Join(t.TempDir(), "absent"), filepath.Join(t.TempDir(), "temporal")), "Temporal CLI input could not be read")
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wantError(t, InstallTemporal(root, input, filepath.Join(blocked, "temporal")), "Temporal CLI executable could not be installed")
}

func TestKitReplacementRecoversAnInterruptedSwap(t *testing.T) {
	base := t.TempDir()
	kit, staging := filepath.Join(base, "raes-bootstrap"), filepath.Join(base, ".raes-bootstrap-staging-1")
	previousKit := filepath.Join(base, ".raes-bootstrap-previous")
	for _, dir := range []string{previousKit, staging} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "marker"), []byte(filepath.Base(dir)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	previous := renameKit
	renameKit = func(string, string) error { return os.ErrPermission }
	err := replaceKit(staging, kit)
	renameKit = previous
	wantError(t, err, "the bootstrap kit could not be replaced")
	data, err := os.ReadFile(filepath.Join(kit, "marker")) // #nosec G304 -- The marker inside this test's temporary kit.
	if err != nil || string(data) != ".raes-bootstrap-previous" {
		t.Errorf("recovered kit marker = %q, %v; want the interrupted previous kit", data, err)
	}
}

func TestTemporalKeepsTheSchemaConfigurationError(t *testing.T) {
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
	err = InstallTemporal(root, filepath.Join(t.TempDir(), "absent"), filepath.Join(t.TempDir(), "temporal"))
	if category, known := fault.CategoryOf(err); !known || category != fault.InvalidInput || !strings.Contains(err.Error(), "schema pattern") {
		t.Errorf("InstallTemporal() error = %v, want the schema configuration error", err)
	}
}

func TestPrepareKitRecoversAnInterruptedSwapBeforeAcquisition(t *testing.T) {
	root, _ := containerFixture(t)
	kit := filepath.Join(t.TempDir(), "cache", "raes-bootstrap")
	if err := prepareKit(t.Context(), root, "container-ubuntu-24.04-x86_64", kit); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(kit, previousKit(kit)); err != nil {
		t.Fatal(err)
	}
	previous := fetchFile
	t.Cleanup(func() { fetchFile = previous })
	fetchFile = func(context.Context, acquire.Request, string) error { return errors.New("acquisition is unavailable") }
	if err := prepareKit(t.Context(), root, "container-ubuntu-24.04-x86_64", kit); err != nil {
		t.Fatalf("prepareKit() with only the previous kit error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(kit, "bin", "uv")); err != nil {
		t.Errorf("rebuilt kit lacks uv: %v", err)
	}
}

func TestKitOperationsRequireAPrivateKit(t *testing.T) {
	archiveData := goArchive(t, "go")
	root := fixtureRepository(t, rebind{artifact: "go", platform: "linux-x86_64", raw: archiveData})
	previous := requirePrivateKit
	t.Cleanup(func() { requirePrivateKit = previous })
	checked := []string{}
	requirePrivateKit = func(_ context.Context, dir string) error {
		checked = append(checked, filepath.Base(dir))
		return errors.New("shared")
	}
	kit := t.TempDir()
	kitArchive(t, kit, "go", rawName(t, "go"), archiveData)
	_, err := InstallGo(t.Context(), root, ubuntu, kit, "go")
	wantError(t, err, "bootstrap kit directory must be private to the current user")
	_, err = Fetch(t.Context(), root, FetchRequest{HostProfileID: ubuntu, Kit: kit, ArtifactIDs: []string{"go"}})
	wantError(t, err, "bootstrap kit directory must be private to the current user")
	container, _ := containerFixture(t)
	parent := filepath.Join(t.TempDir(), "cache")
	err = prepareKit(t.Context(), container, "container-ubuntu-24.04-x86_64", filepath.Join(parent, "raes-bootstrap"))
	wantError(t, err, "bootstrap kit directory must be private to the current user")
	if want := []string{filepath.Base(kit), filepath.Base(kit), "cache"}; !cmp.Equal(checked, want) {
		t.Errorf("checked directories = %v, want %v", checked, want)
	}
	requirePrivateKit = previous
	shared := t.TempDir()
	if setupErr := os.Chmod(shared, 0o777); setupErr != nil { // #nosec G302 -- Fixture models a kit that another principal can write.
		t.Fatal(setupErr)
	}
	_, err = Fetch(t.Context(), root, FetchRequest{HostProfileID: ubuntu, Kit: shared, ArtifactIDs: []string{"go"}})
	wantError(t, err, "bootstrap kit directory must be private to the current user")
}

func TestKitExtractionReadsTheVerifiedDescriptor(t *testing.T) {
	archiveData := goArchive(t, "go")
	root := fixtureRepository(t, rebind{artifact: "go", platform: "linux-x86_64", raw: archiveData})
	kit := t.TempDir()
	kitArchive(t, kit, "go", rawName(t, "go"), archiveData)
	_, file, err := lockedArchive(t.Context(), root, ubuntu, kit, "go", "Go")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	replacement := tarGz(t, tarEntry{name: "go/bin/go", body: "replaced"})
	path := filepath.Join(kit, "archives", "go", rawName(t, "go"))
	if setupErr := os.Remove(path); setupErr != nil {
		t.Fatal(setupErr)
	}
	if setupErr := os.WriteFile(path, replacement, 0o600); setupErr != nil {
		t.Fatal(setupErr)
	}
	stage := t.TempDir()
	if setupErr := extractArchive(file, stage, singleRoot("go")); setupErr != nil {
		t.Fatal(setupErr)
	}
	data, err := os.ReadFile(filepath.Join(stage, "go", "bin", "tool")) // #nosec G304 -- Test-owned stage path.
	if err != nil || string(data) != "tool" {
		t.Errorf("extracted tool = %q, %v; want the verified archive content", data, err)
	}
	if _, err := os.Lstat(filepath.Join(stage, "go", "bin", "go")); err == nil {
		t.Error("extraction read the replaced archive path, not the verified descriptor")
	}
}

func TestInstallGoAcceptsARelativeKit(t *testing.T) {
	archiveData := goArchive(t, "go")
	root, err := filepath.Abs(fixtureRepository(t, rebind{artifact: "go", platform: "linux-x86_64", raw: archiveData}))
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	kitArchive(t, filepath.Join(base, "kit"), "go", rawName(t, "go"), archiveData)
	t.Chdir(base)
	got, err := InstallGo(t.Context(), root, ubuntu, "kit", "go")
	if err != nil {
		t.Fatalf("InstallGo() with a relative kit error = %v", err)
	}
	if _, statErr := os.Lstat(filepath.Join(base, "kit", got.Path, "bin", "alias")); statErr != nil {
		t.Errorf("relative kit lacks the confined link: %v", statErr)
	}
}

// gzipPadded compresses a tar stream followed by extra bytes after its end.
func gzipPadded(t *testing.T, entries []tarEntry, extra int) []byte {
	t.Helper()
	var plain bytes.Buffer
	writer := tar.NewWriter(&plain)
	for _, entry := range entries {
		header := entry.header()
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == tar.TypeReg {
			if _, err := writer.Write([]byte(entry.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	plain.Write(make([]byte, extra))
	var compressed bytes.Buffer
	zipper := gzip.NewWriter(&compressed)
	if _, err := zipper.Write(plain.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zipper.Close(); err != nil {
		t.Fatal(err)
	}
	return compressed.Bytes()
}

func TestKitAndTemporalReadersValidateTheGzipStream(t *testing.T) {
	badFooter := goArchive(t, "go")
	badFooter[len(badFooter)-5] ^= 0xff
	oversized := gzipPadded(t, []tarEntry{{name: "go/", typeflag: tar.TypeDir}, {name: "go/bin/tool", body: "tool"}}, 1024*1024+1)
	for name, data := range map[string][]byte{"bad footer": badFooter, "oversized trailer": oversized} {
		t.Run("kit "+name, func(t *testing.T) {
			root := fixtureRepository(t, rebind{artifact: "go", platform: "linux-x86_64", raw: data})
			kit := t.TempDir()
			kitArchive(t, kit, "go", rawName(t, "go"), data)
			_, err := InstallGo(t.Context(), root, ubuntu, kit, "go")
			wantError(t, err, "bootstrap Go archive could not be extracted safely")
			if _, statErr := os.Lstat(filepath.Join(kit, "go")); statErr == nil {
				if entries, _ := os.ReadDir(filepath.Join(kit, "go")); len(entries) != 0 {
					t.Error("an invalid archive was published")
				}
			}
		})
	}
	binary := "temporal binary"
	temporalBad := tarGz(t, tarEntry{name: "temporal", body: binary})
	temporalBad[len(temporalBad)-5] ^= 0xff
	temporalOversized := gzipPadded(t, []tarEntry{{name: "temporal", body: binary}}, 1024*1024+1)
	for name, data := range map[string][]byte{"bad footer": temporalBad, "oversized trailer": temporalOversized} {
		t.Run("temporal "+name, func(t *testing.T) {
			root := fixtureRepository(t, rebind{artifact: "temporal-cli-runtime-test", platform: "linux-x86_64", raw: data, installed: map[string]string{"temporal": binary}})
			input := filepath.Join(t.TempDir(), "temporal.tar.gz")
			if err := os.WriteFile(input, data, 0o600); err != nil {
				t.Fatal(err)
			}
			destination := filepath.Join(t.TempDir(), "temporal")
			wantError(t, InstallTemporal(root, input, destination), "Temporal CLI input has an invalid executable layout")
			if _, err := os.Lstat(destination); err == nil {
				t.Error("an invalid Temporal archive was published")
			}
		})
	}
}

// withoutBlocking fails the test when run does not return promptly.
func withoutBlocking(t *testing.T, run func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		run()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the operation blocked on a FIFO")
	}
}

func TestArchiveReadersRefuseAFIFOWithoutAWriter(t *testing.T) {
	archiveData := goArchive(t, "go")
	root := fixtureRepository(t, rebind{artifact: "go", platform: "linux-x86_64", raw: archiveData})
	kit := t.TempDir()
	fifo := filepath.Join(kit, "archives", "go", rawName(t, "go"))
	if err := os.MkdirAll(filepath.Dir(fifo), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	withoutBlocking(t, func() {
		_, err := InstallGo(t.Context(), root, ubuntu, kit, "go")
		wantError(t, err, "bootstrap Go archive differs from the validated lock")
	})
	binary := "temporal binary"
	temporal := tarGz(t, tarEntry{name: "temporal", body: binary})
	temporalRoot := fixtureRepository(t, rebind{artifact: "temporal-cli-runtime-test", platform: "linux-x86_64", raw: temporal, installed: map[string]string{"temporal": binary}})
	withoutBlocking(t, func() {
		wantError(t, InstallTemporal(temporalRoot, fifo, filepath.Join(t.TempDir(), "temporal")), "Temporal CLI input does not match its reviewed identity")
	})
}

func TestKitVersionsArePortableComponents(t *testing.T) {
	for name, want := range map[string]bool{"go1.27.3": true, "cpython-3.14.7": true, "": false, ".": false, "..": false, "go1/../x": false, `go1\x`: false, "go1\x00": false} {
		if got := portableComponent(name); got != want {
			t.Errorf("portableComponent(%q) = %t, want %t", name, got, want)
		}
	}
	archiveData := goArchive(t, "go")
	root := fixtureRepository(t, rebind{artifact: "go", platform: "linux-x86_64", raw: archiveData, change: func(artifact, _ map[string]any) {
		artifact["version"] = "1/../../../escape"
	}})
	kit := t.TempDir()
	kitArchive(t, kit, "go", rawName(t, "go"), archiveData)
	if _, err := InstallGo(t.Context(), root, ubuntu, kit, "go"); err == nil {
		t.Fatal("a traversing lock version was installed")
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(kit), "escape")); err == nil {
		t.Error("a traversing lock version wrote outside the kit")
	}
}
