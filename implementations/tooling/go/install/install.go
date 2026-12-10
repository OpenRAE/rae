// Package install keeps private, verified installations of locked tools.
//
// A single-file tool comes from an in-memory carrier; a complete tree, such
// as a prover distribution, streams into private staging. Both use one
// transaction: a private-root guard, a native lock per identity, exclusive
// staging, fsync, atomic rename, quarantine and full verification on every
// use. Neither a marker nor the presence of a file is ever trust.
package install

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"golang.org/x/sys/unix"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

// Fetch returns the raw bytes of a single-file tool carrier.
type Fetch func(context.Context) ([]byte, error)

// FetchFile writes the raw tree archive into the existing private file path.
type FetchFile func(ctx context.Context, path string) error

// Locked is the part of a governance selection that an installation uses.
// governance.Bind and governance.BindHost return values that satisfy it.
type Locked interface {
	ArtifactID() string
	PlatformID() string
	PolicyRefs() []string
	Raw() []governance.LockedObject
	Installed() []governance.LockedObject
	Tree() (governance.LockedTree, bool)
}

// TreeLegacy names version-keyed legacy content that is migrated but never
// trusted.
type TreeLegacy struct {
	RawCarrier string
	Derived    []string
}

var safeComponent = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

var stageFileWriter = func(file *os.File) io.Writer { return file } //nolint:gochecknoglobals // The serial qualification case injects failure after opening a private staged file.

// installationRoot is the per-checkout private installation namespace.
func installationRoot(root string) string {
	return filepath.Join(root, ".cache", "raes-sdl", "tooling", "installations")
}

// guarded runs one operation under the private-root guard and maps host
// failures to stable reasons. Other failures, such as acquisition refusals or
// cancellation, keep their own meaning.
func guarded(ctx context.Context, root string, run func(installRoot string) error) error {
	installRoot := installationRoot(root)
	err := withPrivateRoot(ctx, root, installRoot, func() error { return run(installRoot) })
	if err == nil {
		return nil
	}
	if _, refusal := errors.AsType[archive.Error](err); refusal {
		return err
	}
	if errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT) {
		return errStorage
	}
	var pathErr *fs.PathError
	var linkErr *os.LinkError
	var errno unix.Errno
	if errors.As(err, &pathErr) || errors.As(err, &linkErr) || errors.As(err, &errno) {
		return errFilesystem
	}
	return err
}

// policyIdentity hashes the installation policy and the admission policies in
// Python's compact sorted JSON form.
func policyIdentity(policy string, refs []string) (string, error) {
	return compactDigest(map[string]any{"installation_policy": policy, "policy_refs": refs})
}

func compactDigest(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sorted, err := canonjson.Sorted(data, true)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(sorted)
	return hex.EncodeToString(sum[:]), nil
}

func randomHex() string {
	var value [16]byte
	_, _ = rand.Read(value[:])
	return hex.EncodeToString(value[:])
}

func selectionComponents(selection Locked) (string, string, error) {
	if !safeComponent.MatchString(selection.ArtifactID()) || !safeComponent.MatchString(selection.PlatformID()) {
		return "", "", errInvalidSelect
	}
	return selection.ArtifactID(), selection.PlatformID(), nil
}

// sha256Text matches a lower-case SHA-256.
var sha256Text = regexp.MustCompile(`^[0-9a-f]{64}$`)
