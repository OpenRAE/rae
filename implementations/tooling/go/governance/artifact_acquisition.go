package governance

import (
	"context"
	"os"
	"path/filepath"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/tooling/go/acquire"
)

type artifactAcquisitionError string

func (e artifactAcquisitionError) Error() string          { return string(e) }
func (artifactAcquisitionError) Category() fault.Category { return fault.Operational }

// acquireLockedBytes adapts the shared acquisition client. It keeps this
// checker's stricter path rules: every parent of an explicit input resolves
// through the checked walker, and the temporary root cannot be a protected
// directory.
func acquireLockedBytes(ctx context.Context, id, locator string, expected lockedRawObject, localInput string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	size, err := expected.size.Int64()
	if err != nil || size < 1 || size > genericArtifactLimit {
		return nil, artifactAcquisitionError(id + " locked raw size is outside the generic artifact budget")
	}
	request := acquire.Request{ArtifactID: id, URL: locator, SHA256: expected.digest, Size: size}
	if localInput != "" {
		resolved, inputErr := checkedInputPath(localInput)
		if inputErr != nil {
			return nil, artifactAcquisitionError(id + " local input failed locked identity validation")
		}
		request.LocalInput = resolved
	} else if rootErr := checkedTemporaryRoot(); rootErr != nil {
		return nil, rootErr
	}
	data, err := acquire.Bytes(ctx, request)
	if category, known := fault.CategoryOf(err); known && category == fault.Operational {
		return nil, artifactAcquisitionError(err.Error())
	}
	return data, err
}

const genericArtifactLimit = 256 * 1024 * 1024

func checkedInputPath(name string) (string, error) {
	r, resolved, err := explicitFilePath(name, "artifact input")
	if err != nil {
		return "", err
	}
	defer func() { _ = r.root.Close() }()
	return filepath.Join(r.absolute, filepath.FromSlash(resolved)), nil
}

func checkedTemporaryRoot() error {
	base, err := absoluteReferencePath(os.TempDir())
	if err != nil {
		return err
	}
	resolved, err := repositoryDirectory(base)
	if err != nil {
		return err
	}
	if secretPath(resolved) {
		return errUnsafePath
	}
	return nil
}
