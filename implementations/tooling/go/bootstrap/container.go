package bootstrap

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/OpenRAE/rae/implementations/tooling/go/devtool"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const (
	baseImageArtifact = "devcontainer-base-image"
	digestPrefix      = "sha256:"
	setupTimeout      = 1800 * time.Second
	shebangLimit      = 512
	toolingProject    = "implementations/tooling/python"
	currentLink       = "current"
	frozenFlag        = "--frozen"
)

var containerOCIPlatforms = map[string]string{platformLinuxX8664: "linux/amd64"} //nolint:gochecknoglobals // Fixed OCI platform table.

// ImagePlan names the exact reviewed inputs of a development image build.
type ImagePlan struct {
	HostProfileID        string `json:"host_profile_id"`
	PlatformID           string `json:"platform_id"`
	OCIPlatform          string `json:"oci_platform"`
	BaseImageReference   string `json:"base_image_reference"`
	BaseImageIndexDigest string `json:"base_image_index_digest"`
	BaseImageDigest      string `json:"base_image_digest"`
}

// DevcontainerImage returns the image build plan of a container host profile.
func DevcontainerImage(root, hostProfileID string) (ImagePlan, error) {
	selection, err := governance.BindHost(root, hostProfileID)
	if err != nil {
		return ImagePlan{}, err
	}
	profile := selection.Profile()
	if profile.BaseImageArtifactRef != baseImageArtifact {
		return ImagePlan{}, failure("host profile must name the reviewed development base image artifact")
	}
	platform, known := containerOCIPlatforms[profile.PlatformID]
	if !known {
		return ImagePlan{}, failure("container host profile names a platform without an OCI platform mapping")
	}
	reference := profile.BaseImageIdentity
	if index := strings.LastIndex(reference, ":"); index >= 0 {
		reference = reference[:index]
	}
	version, err := governance.LockedVersion(root, baseImageArtifact)
	if err != nil {
		return ImagePlan{}, err
	}
	image, err := governance.Bind(root, governance.ArtifactRequest{ArtifactID: baseImageArtifact, Version: version, PlatformID: profile.PlatformID, ProfileID: "public-" + profile.PlatformID})
	if err != nil {
		return ImagePlan{}, err
	}
	raws := image.Raw()
	if len(raws) != 1 || !strings.HasPrefix(image.Release(), digestPrefix) {
		return ImagePlan{}, failure("development base image selection must pin one index and one platform manifest")
	}
	return ImagePlan{HostProfileID: hostProfileID, PlatformID: profile.PlatformID, OCIPlatform: platform,
		BaseImageReference: reference + "@" + digestPrefix + raws[0].SHA256, BaseImageIndexDigest: image.Release(), BaseImageDigest: digestPrefix + raws[0].SHA256}, nil
}

// containerHostProfile returns the one container host profile for a platform.
func containerHostProfile(root, platform string) (string, error) {
	matches, err := governance.ContainerHostProfiles(root, platform)
	if err != nil {
		return "", err
	}
	if len(matches) != 1 {
		return "", failure("no reviewed development container profile is qualified for " + platform)
	}
	return matches[0], nil
}

// DefaultKit returns the bootstrap kit under the user cache directory.
func DefaultKit() (string, error) {
	cache := os.Getenv("XDG_CACHE_HOME")
	if cache == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", failure("the user cache directory could not be determined")
		}
		cache = filepath.Join(home, ".cache")
	}
	return filepath.Join(cache, "raes-bootstrap"), nil
}

// PrepareContainer runs the development container setup: the verified kit,
// the locked project environments, the reviewed tools and the git hooks.
func PrepareContainer(ctx context.Context, root, kit string, progress io.Writer) error {
	platform, err := devtool.HostPlatform()
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(progress, "RAES development container setup (%s)\n", platform)
	_, _ = fmt.Fprintln(progress, "==> Resolving the reviewed container profile")
	host, err := containerHostProfile(root, platform)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(progress, "==> Verifying locked uv, CPython, and Go")
	if kitErr := prepareKit(ctx, root, host, kit); kitErr != nil {
		return kitErr
	}
	_, _ = fmt.Fprintln(progress, "==> Syncing the locked project environments")
	if syncErr := syncProjects(ctx, root, kit); syncErr != nil {
		return syncErr
	}
	_, _ = fmt.Fprintln(progress, "==> Verifying locked Conftest, Gitleaks, OSV-Scanner, and Vale")
	qualification, err := GenericTools(ctx, root, "")
	if err != nil {
		return err
	}
	if qualification.Outcome != outcomePassed {
		return failure("a reviewed generic tool did not run")
	}
	_, _ = fmt.Fprintln(progress, "==> Installing git hooks")
	hooks, err := installHooks(ctx, root, kit)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(progress, "Ready. Git hooks: %s. Run `nox -l` for optional checks; full verification runs in CI/CD.\n", hooks)
	return nil
}

// payloadIDs identifies the locked CPython, uv and Go payloads by their
// installed identity, not by name.
func payloadIDs(artifacts map[string]governance.Selection) ([3]string, error) {
	found := map[string][]string{"CPython": nil, "uv": nil, "go": nil}
	for _, id := range slices.Sorted(mapKeys(artifacts)) {
		identity, ok := artifacts[id].Identity()
		if _, wanted := found[identity.Implementation]; ok && wanted {
			found[identity.Implementation] = append(found[identity.Implementation], id)
		}
	}
	for _, ids := range found {
		if len(ids) != 1 {
			return [3]string{}, failure("the container host profile must select exactly one CPython, one uv, and one Go payload")
		}
	}
	return [3]string{found["CPython"][0], found["uv"][0], found["go"][0]}, nil
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for key := range m {
			if !yield(key) {
				return
			}
		}
	}
}

// prepareKit rebuilds the kit in staging, reusing only archives that still
// verify, then swaps it into place. The kit parent must be private. The whole
// rebuild holds the kit lock and first restores a previous kit that an
// interrupted replacement left without a live kit.
func prepareKit(ctx context.Context, root, host, kit string) error {
	_, artifacts, err := hostSelection(root, host)
	if err != nil {
		return err
	}
	ids, err := payloadIDs(artifacts)
	if err != nil {
		return err
	}
	if mkdirErr := os.MkdirAll(filepath.Dir(kit), 0o750); mkdirErr != nil {
		return failure("the bootstrap kit directory could not be created")
	}
	if requirePrivateKit(ctx, filepath.Dir(kit)) != nil {
		return errPrivateKit
	}
	return withKitLock(kit, func() error {
		if err := recoverKit(kit, previousKit(kit)); err != nil {
			return err
		}
		staging, err := os.MkdirTemp(filepath.Dir(kit), ".raes-bootstrap-staging-")
		if err != nil {
			return failure("the bootstrap kit staging directory could not be created")
		}
		defer func() { _ = os.RemoveAll(staging) }()
		missing, err := stageCachedArchives(kit, staging, ids, artifacts)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			if _, fetchErr := Fetch(ctx, root, FetchRequest{HostProfileID: host, Kit: staging, ArtifactIDs: missing}); fetchErr != nil {
				return fetchErr
			}
		}
		return installKitPayloads(ctx, root, host, staging, kit, ids)
	})
}

func previousKit(kit string) string {
	return filepath.Join(filepath.Dir(kit), "."+filepath.Base(kit)+"-previous")
}

// stageCachedArchives copies each cached archive that still verifies into
// staging and returns the payloads that must be fetched. The copy reads the
// verified descriptor.
func stageCachedArchives(kit, staging string, ids [3]string, artifacts map[string]governance.Selection) ([]string, error) {
	missing := []string{}
	for _, id := range ids {
		raw := artifacts[id].Raw()[0]
		relative := filepath.Join("archives", id, filepath.FromSlash(raw.Path))
		file, verified, err := openVerified(filepath.Join(kit, relative), raw)
		if err != nil || !verified {
			missing = append(missing, id)
			continue
		}
		copyErr := copyOpen(file, filepath.Join(staging, relative))
		_ = file.Close()
		if copyErr != nil {
			return nil, failure("a cached bootstrap archive could not be copied into staging")
		}
	}
	return missing, nil
}

// installKitPayloads installs uv, CPython and Go into staging, links the
// current toolchains and swaps staging into place.
func installKitPayloads(ctx context.Context, root, host, staging, kit string, ids [3]string) error {
	if _, err := InstallUV(ctx, root, host, staging, ids[1]); err != nil {
		return err
	}
	python, err := InstallPython(ctx, root, host, staging, ids[0])
	if err != nil {
		return err
	}
	golang, err := InstallGo(ctx, root, host, staging, ids[2])
	if err != nil {
		return err
	}
	if os.Symlink(filepath.Base(python.Path), filepath.Join(staging, "python", currentLink)) != nil ||
		os.Symlink(filepath.Base(golang.Path), filepath.Join(staging, "go", currentLink)) != nil {
		return failure("the bootstrap kit toolchain links could not be created")
	}
	return replaceKit(staging, kit)
}

// errKitNotReplaced is the fixed failure of every kit replacement step.
const errKitNotReplaced = failure("the bootstrap kit could not be replaced")

// replaceKit swaps the staged kit into place. The caller holds the kit lock.
// It restores a previous kit that an interrupted replacement left without a
// live kit, moves the live kit aside, renames staging into place and restores
// the previous kit if that rename fails.
func replaceKit(staging, kit string) error {
	previous := previousKit(kit)
	if err := recoverKit(kit, previous); err != nil {
		return err
	}
	hadKit := exists(kit)
	if hadKit {
		if err := os.Rename(kit, previous); err != nil {
			return errKitNotReplaced
		}
	}
	if err := renameKit(staging, kit); err != nil {
		if hadKit {
			_ = os.Rename(previous, kit)
		}
		return errKitNotReplaced
	}
	_ = os.RemoveAll(previous)
	return nil
}

// recoverKit restores a previous kit that an interrupted replacement left
// without a live kit, then removes any remaining previous kit.
func recoverKit(kit, previous string) error {
	if !exists(kit) && exists(previous) {
		if err := os.Rename(previous, kit); err != nil {
			return errKitNotReplaced
		}
	}
	_ = os.RemoveAll(previous)
	return nil
}

func exists(name string) bool {
	_, err := os.Lstat(name)
	return err == nil
}

// withKitLock holds the exclusive replacement lock of one kit.
func withKitLock(kit string, run func() error) error {
	name := filepath.Join(filepath.Dir(kit), "."+filepath.Base(kit)+".lock")
	file, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600) // #nosec G304 -- fixed lock path beside the caller's kit.
	if err != nil {
		return errKitNotReplaced
	}
	defer func() { _ = file.Close() }()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		return errKitNotReplaced
	}
	defer func() { _ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN) }()
	return run()
}

// renameKit is the publication rename. Tests replace it to inject failure.
var renameKit = os.Rename //nolint:gochecknoglobals // Test seam for the publication rename; production never reassigns it.

// copyOpen copies an open verified archive to a new path in staging.
func copyOpen(input *os.File, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return err
	}
	output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600) // #nosec G304 -- A new archive path inside the private kit staging directory.
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	return errors.Join(copyErr, closeErr)
}

// relocated reports whether a virtual environment's scripts name another
// environment path, as a checkout mounted at a second path leaves them.
func relocated(venv string) bool {
	expected := "#!" + filepath.Join(venv, "bin", "python")
	entries, err := os.ReadDir(filepath.Join(venv, "bin"))
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		file, err := os.Open(filepath.Join(venv, "bin", entry.Name())) // #nosec G304 -- A script of the checkout's own project environment; only its first line is read.
		if err != nil {
			continue
		}
		line, _ := bufio.NewReader(io.LimitReader(file, shebangLimit)).ReadString('\n')
		_ = file.Close()
		line = strings.TrimSpace(strings.ToValidUTF8(line, "�"))
		if strings.HasSuffix(line, "/.venv/bin/python") && line != expected {
			return true
		}
	}
	return false
}

// runSetup runs one fixed setup command with closed input.
func runSetup(ctx context.Context, root string, environment, argv []string) error {
	run, cancel := context.WithTimeout(ctx, setupTimeout)
	defer cancel()
	command := exec.CommandContext(run, argv[0], argv[1:]...) // #nosec G204 -- fixed argv from reviewed constants.
	command.Dir, command.Env = root, environment
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	err := command.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && run.Err() == nil {
		return failure("`" + strings.Join(argv, " ") + "` failed with exit code " + strconv.Itoa(exit.ExitCode()))
	}
	if err != nil {
		return failure("`" + strings.Join(argv[:min(3, len(argv))], " ") + "` could not run")
	}
	return nil
}

func syncProjects(ctx context.Context, root, kit string) error {
	uv := filepath.Join(kit, "bin", "uv")
	environment := append(os.Environ(), "UV_PYTHON="+filepath.Join(kit, "python", currentLink, "bin", "python3"), "UV_PYTHON_DOWNLOADS=never")
	for _, project := range [][]string{{"implementations/python", "--group", "dev", "--group", "docs", "--extra", "distributed", frozenFlag}, {toolingProject, frozenFlag, "--no-default-groups"}} {
		venv := filepath.Join(root, project[0], ".venv")
		if relocated(venv) {
			if err := os.RemoveAll(venv); err != nil {
				return failure("a relocated project environment could not be removed")
			}
		}
		if err := runSetup(ctx, root, environment, append([]string{uv, "sync", "--project", project[0]}, project[1:]...)); err != nil {
			return err
		}
	}
	return nil
}

func installHooks(ctx context.Context, root, kit string) (string, error) {
	run, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	command := exec.CommandContext(run, gitExecutable, "rev-parse", "--path-format=absolute", "--git-common-dir") // #nosec G204 -- fixed argv.
	command.Dir = root
	output, err := command.Output()
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && (!exited || run.Err() != nil) {
		return "", failure("the checkout's git directory could not be resolved")
	}
	if !utf8Valid(output) {
		return "", failure("the checkout's git directory could not be resolved")
	}
	if err != nil || !regularDirectory(strings.TrimSpace(string(output))) {
		return "skipped: the checkout's git directory is not inside the container", nil
	}
	environment := append(os.Environ(), "UV_PYTHON_DOWNLOADS=never")
	argv := []string{filepath.Join(kit, "bin", "uv"), "run", "--project", toolingProject, frozenFlag, "--no-default-groups", "pre-commit", "install"}
	if err := runSetup(ctx, root, environment, argv); err != nil {
		return "", err
	}
	return "installed", nil
}
