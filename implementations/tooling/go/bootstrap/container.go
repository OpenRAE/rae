package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/tooling/go/devtool"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const (
	baseImageArtifact = "devcontainer-base-image"
	digestPrefix      = "sha256:"
	setupTimeout      = 1800 * time.Second
	currentLink       = "current"
	toolingModule     = "implementations/tooling/go"
	hookSource        = "implementations/tooling/hooks/pre-commit"
	hookCommand       = "exec goverify hook-pre-commit "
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
// the locked Go modules, the reviewed tools and the commit hook.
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
	_, _ = fmt.Fprintln(progress, "==> Verifying the locked Go toolchain")
	if kitErr := prepareKit(ctx, root, host, kit); kitErr != nil {
		return kitErr
	}
	_, _ = fmt.Fprintln(progress, "==> Verifying the locked Go modules")
	if syncErr := verifyModules(ctx, root, kit); syncErr != nil {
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
	_, _ = fmt.Fprintf(progress, "Ready. Git hooks: %s. Run `make go-verify-changed` for targeted checks. Full verification runs in CI/CD.\n", hooks)
	return nil
}

// goPayload identifies the locked Go payload by its installed identity, not by
// name.
func goPayload(artifacts map[string]governance.Selection) (string, error) {
	found := []string{}
	for id, artifact := range artifacts {
		if identity, ok := artifact.Identity(); ok && identity.Implementation == "go" {
			found = append(found, id)
		}
	}
	if len(found) != 1 {
		return "", failure("the container host profile must select exactly one Go payload")
	}
	return found[0], nil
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
	id, err := goPayload(artifacts)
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
		cached, err := stageCachedArchive(kit, staging, id, artifacts[id].Raw()[0])
		if err != nil {
			return err
		}
		if !cached {
			if _, fetchErr := Fetch(ctx, root, FetchRequest{HostProfileID: host, Kit: staging, ArtifactIDs: []string{id}}); fetchErr != nil {
				return fetchErr
			}
		}
		return installKitPayload(ctx, root, host, staging, kit, id)
	})
}

func previousKit(kit string) string {
	return filepath.Join(filepath.Dir(kit), "."+filepath.Base(kit)+"-previous")
}

// stageCachedArchive copies the cached archive into staging if it still
// verifies. The copy reads the verified descriptor.
func stageCachedArchive(kit, staging, id string, raw governance.LockedObject) (bool, error) {
	relative := filepath.Join("archives", id, filepath.FromSlash(raw.Path))
	file, verified, err := openVerified(filepath.Join(kit, relative), raw)
	if err != nil || !verified {
		return false, nil //nolint:nilerr // An unreadable cached archive is fetched again.
	}
	copyErr := copyOpen(file, filepath.Join(staging, relative))
	_ = file.Close()
	if copyErr != nil {
		return false, failure("a cached bootstrap archive could not be copied into staging")
	}
	return true, nil
}

// installKitPayload installs Go into staging, links the current toolchain and
// swaps staging into place.
func installKitPayload(ctx context.Context, root, host, staging, kit, id string) error {
	golang, err := InstallGo(ctx, root, host, staging, id)
	if err != nil {
		return err
	}
	if os.Symlink(filepath.Base(golang.Path), filepath.Join(staging, "go", currentLink)) != nil {
		return failure("the bootstrap kit toolchain link could not be created")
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

func kitGo(kit string) string { return filepath.Join(kit, "go", currentLink, "bin", "go") }

func goEnvironment() []string {
	return append(os.Environ(), "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=-mod=readonly")
}

func verifyModules(ctx context.Context, root, kit string) error {
	for _, module := range []string{"implementations/go", toolingModule} {
		for _, operation := range []string{"download", "verify"} {
			if err := runSetup(ctx, root, goEnvironment(), []string{kitGo(kit), "-C", module, "mod", operation}); err != nil {
				return err
			}
		}
	}
	return nil
}

// installHooks installs the native commit hook. It keeps a hook or a hooks
// path of the user.
func installHooks(ctx context.Context, root, kit string) (string, error) {
	directory, err := gitOutput(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if !regularDirectory(directory) {
		return "skipped: the checkout's git directory is not inside the container", nil
	}
	hooks, err := gitOutput(ctx, root, "config", "--get", "core.hooksPath")
	if err != nil {
		return "", err
	}
	if hooks != "" {
		return "skipped: the checkout sets core.hooksPath", nil
	}
	target := filepath.Join(directory, "hooks", "pre-commit")
	current, err := os.ReadFile(target) // #nosec G304 -- The commit hook of the user's own checkout.
	if err == nil && !strings.Contains(string(current), hookCommand) || err != nil && !errors.Is(err, os.ErrNotExist) {
		return "skipped: the checkout has another pre-commit hook", nil //nolint:nilerr // An unreadable hook belongs to the user.
	}
	if err := installVerifier(ctx, root, kit); err != nil {
		return "", err
	}
	hook, err := os.ReadFile(filepath.Join(root, hookSource)) // #nosec G304 -- The reviewed hook of this checkout.
	if err != nil {
		return "", failure("the reviewed commit hook could not be read")
	}
	if publishExecutable(target, hook) != nil {
		return "", failure("the commit hook could not be installed")
	}
	return "installed", nil
}

// installVerifier puts the hook's verifier, its scanner and the scanner
// configuration in the kit, outside the checkout. The hook refuses a scanner
// input from the checkout that it inspects.
func installVerifier(ctx context.Context, root, kit string) error {
	binaries := filepath.Join(kit, "bin")
	if os.MkdirAll(binaries, 0o750) != nil {
		return failure("the kit command directory could not be created")
	}
	build := []string{kitGo(kit), "-C", toolingModule, "build", "-trimpath", "-o", filepath.Join(binaries, "goverify"), "./cmd/goverify"}
	if err := runSetup(ctx, root, goEnvironment(), build); err != nil {
		return err
	}
	if os.Chmod(filepath.Join(binaries, "goverify"), 0o700) != nil { // #nosec G302 -- A private executable needs the owner execute bit.
		return failure("the commit verifier could not be installed")
	}
	scanner, err := ensureTool(ctx, root, "gitleaks", "")
	if err != nil {
		return err
	}
	for _, input := range []struct{ source, name, setting string }{
		{scanner, filepath.Join("bin", "gitleaks"), "raes.hookGitleaksBinary"},
		{filepath.Join(root, ".gitleaks.toml"), "gitleaks.toml", "raes.hookGitleaksConfig"},
	} {
		data, err := os.ReadFile(input.source) // #nosec G304 -- The verified scanner and the reviewed scanner configuration.
		if err != nil {
			return failure("a commit scanner input could not be read")
		}
		target := filepath.Join(kit, input.name)
		if publishExecutable(target, data) != nil {
			return failure("a commit scanner input could not be installed")
		}
		if err := runSetup(ctx, root, os.Environ(), []string{gitExecutable, "config", "--local", input.setting, target}); err != nil {
			return err
		}
	}
	return nil
}

// gitOutput returns one line from the git client. A command that git refuses
// has no output.
func gitOutput(ctx context.Context, root string, arguments ...string) (string, error) {
	run, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	command := exec.CommandContext(run, gitExecutable, arguments...) // #nosec G204 -- fixed argv.
	command.Dir = root
	output, err := command.Output()
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && (!exited || run.Err() != nil) || !utf8.Valid(output) {
		return "", failure("the checkout's git state could not be read")
	}
	if err != nil {
		return "", nil //nolint:nilerr // Git reports an absent repository or setting with its exit status.
	}
	return strings.TrimSpace(string(output)), nil
}

// publishExecutable writes a private executable through a durable temporary
// file and an atomic replace.
func publishExecutable(destination string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0o750); err != nil {
		return err
	}
	output, err := os.CreateTemp(filepath.Dir(destination), "."+filepath.Base(destination)+"-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(output.Name()) }()
	_, writeErr := output.Write(content)
	syncErr := output.Sync()
	closeErr := output.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	if err := os.Chmod(output.Name(), 0o700); err != nil { // #nosec G302 -- A private executable needs the owner execute bit.
		return err
	}
	return os.Rename(output.Name(), destination)
}
