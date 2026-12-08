package bootstrap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/tooling/go/acquire"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

// FetchRequest selects host payloads to fetch into a kit.
type FetchRequest struct {
	HostProfileID string
	Kit           string
	ArtifactIDs   []string
	LocatorRef    string
}

// Payload is one fetched and verified raw payload.
type Payload struct {
	ArtifactID string `json:"artifact_id"`
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
	Size       int64  `json:"size"`
}

// Fetch transfers each requested payload with the maintained client into a
// private temporary file, verifies it exactly, then links it to its new kit
// path. A crash cannot leave a partial file at the final path.
func Fetch(ctx context.Context, root string, request FetchRequest) ([]Payload, error) {
	if !regularDirectory(request.Kit) {
		return nil, refusal("bootstrap root must be a regular directory")
	}
	if requirePrivateKit(ctx, request.Kit) != nil {
		return nil, errPrivateKit
	}
	selection, artifacts, err := hostSelection(root, request.HostProfileID)
	if err != nil {
		return nil, err
	}
	requested := slices.Sorted(slices.Values(request.ArtifactIDs))
	requested = slices.Compact(requested)
	reviewed := selection.Profile().BootstrapPayloadIDs
	if len(requested) == 0 || slices.ContainsFunc(requested, func(id string) bool { return !slices.Contains(reviewed, id) }) {
		return nil, refusal("bootstrap fetch must select reviewed payload ids")
	}
	if request.LocatorRef != "" && len(requested) != 1 {
		return nil, refusal("bootstrap locator selection requires exactly one artifact")
	}
	results := []Payload{}
	for _, id := range requested {
		payload, err := fetchOne(ctx, request, artifacts[id])
		if err != nil {
			return nil, err
		}
		results = append(results, payload)
	}
	return results, nil
}

func fetchOne(ctx context.Context, request FetchRequest, artifact governance.Selection) (Payload, error) {
	id := artifact.ArtifactID()
	raws, locators := artifact.Raw(), artifact.Locators()
	if len(raws) != 1 || len(locators) == 0 {
		return Payload{}, refusal("bootstrap fetch requires one exact source object per payload")
	}
	locator, err := selectLocator(locators, request.LocatorRef)
	if err != nil {
		return Payload{}, err
	}
	raw := raws[0]
	relative := filepath.ToSlash(filepath.Join("archives", id, filepath.FromSlash(raw.Path)))
	target := filepath.Join(request.Kit, filepath.FromSlash(relative))
	if err := privateParents(request.Kit, filepath.Dir(target)); err != nil {
		if errors.Is(err, errUnsafeCache) {
			return Payload{}, failure("unsafe " + id + " cache directory")
		}
		return Payload{}, failure(bootstrapPrefix + id + " cache directory could not be created")
	}
	if _, err := os.Lstat(target); err == nil {
		return Payload{}, refusal(bootstrapPrefix + id + " raw target already exists")
	}
	budget := acquire.Generic
	if artifact.Class() == "native-tool" {
		budget = acquire.Large
	}
	if err := acquire.CheckTransfer(locator, raw.Size, budget); err != nil {
		return Payload{}, refusal(bootstrapPrefix + id + " lock selection is outside the transfer contract")
	}
	transfer := acquire.Request{ArtifactID: id, URL: locator, SHA256: raw.SHA256, Size: raw.Size, Budget: budget}
	if err := stageAndLink(ctx, transfer, target); err != nil {
		return Payload{}, err
	}
	return Payload{ArtifactID: id, Path: relative, SHA256: raw.SHA256, Size: raw.Size}, nil
}

// selectLocator returns the first approved locator, or the one that ref
// names. A different approved locator is explicit, never an automatic
// failover.
func selectLocator(locators []governance.Locator, ref string) (string, error) {
	if ref == "" {
		return locators[0].URL, nil
	}
	index := slices.IndexFunc(locators, func(item governance.Locator) bool { return item.Ref == ref })
	if index < 0 {
		return "", refusal("bootstrap locator is not approved by the reviewed lock")
	}
	return locators[index].URL, nil
}

// stageAndLink transfers one payload into a private temporary file beside
// target, then links the verified file to target.
func stageAndLink(ctx context.Context, request acquire.Request, target string) error {
	id := request.ArtifactID
	staged, err := os.CreateTemp(filepath.Dir(target), ".fetch-")
	if err != nil {
		return failure(bootstrapPrefix + id + " cache directory could not be created")
	}
	_ = staged.Close()
	defer func() { _ = os.Remove(staged.Name()) }()
	if err := fetchFile(ctx, request, staged.Name()); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if category, known := fault.CategoryOf(err); known && category == fault.Operational {
			return failure(bootstrapPrefix + id + " raw payload failed exact verification")
		}
		return failure(bootstrapPrefix + id + " raw payload could not be removed after its transfer")
	}
	if err := os.Link(staged.Name(), target); err != nil {
		if errors.Is(err, os.ErrExist) {
			return refusal(bootstrapPrefix + id + " raw target already exists")
		}
		return failure(bootstrapPrefix + id + " raw payload failed exact verification")
	}
	return nil
}

// fetchFile is the maintained-client transfer. Tests replace it.
var fetchFile = acquire.File //nolint:gochecknoglobals // Test seam for the maintained-client transfer; production never reassigns it.

var errUnsafeCache = errors.New("cache directory is not a regular directory")

// privateParents creates the kit directories below the kit root without
// following a link at any component.
func privateParents(kit, directory string) error {
	relative, err := filepath.Rel(kit, directory)
	if err != nil || strings.HasPrefix(relative, "..") {
		return errors.New("cache directory escapes the kit")
	}
	current := kit
	for part := range strings.SplitSeq(relative, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		if err := os.Mkdir(current, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if !regularDirectory(current) {
			return errUnsafeCache
		}
	}
	return nil
}
