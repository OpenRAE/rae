// Package acquire admits one locked development artifact object.
//
// The bytes come from an explicit local input or from the qualified system
// curl client. The package owns no HTTP code: curl owns transport, redirects,
// retries and TLS. The package owns the fixed arguments, the time and size
// budgets, the exit classification and the exact size and SHA-256 admission.
// An explicit local input never falls back to the network.
package acquire

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

// Budget names a separately qualified transfer budget.
type Budget int

const (
	// Generic is the budget for generic tools and data snapshots.
	Generic Budget = iota + 1
	// Large is the budget for large objects, such as proof archives.
	Large
)

// Request names one locked raw object.
type Request struct {
	// ArtifactID names the artifact in refusal messages.
	ArtifactID string
	// URL is the reviewed locator. It is used only when LocalInput is empty.
	URL string
	// SHA256 and Size are the reviewed raw identity.
	SHA256 string
	Size   int64
	// LocalInput is an optional explicit local file.
	LocalInput string
	// Budget selects the transfer budget. Bytes always uses Generic.
	Budget Budget
}

// acquisitionError is a refusal that names the artifact but never a locator.
type acquisitionError string

func (e acquisitionError) Error() string          { return string(e) }
func (acquisitionError) Category() fault.Category { return fault.Operational }

// Bytes returns the bytes of one generic-budget object after exact admission.
func Bytes(ctx context.Context, request Request) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limits := budgetLimits(Generic)
	if request.Size < 1 || request.Size > limits.maxBytes {
		return nil, acquisitionError(request.ArtifactID + " locked raw size is outside the generic artifact budget")
	}
	if request.LocalInput != "" {
		payload, err := readBounded(request.LocalInput, request.Size)
		if err != nil || !matches(payload, request) {
			return nil, acquisitionError(request.ArtifactID + " local input failed locked identity validation")
		}
		return payload, nil
	}
	temporary, err := temporaryDirectory()
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(temporary) }()
	output := filepath.Join(temporary, "raw-object")
	if fetchErr := fetch(ctx, request, output, Generic); fetchErr != nil {
		return nil, fetchErr
	}
	payload, err := readBounded(output, request.Size)
	if err != nil {
		return nil, acquisitionError(request.ArtifactID + " acquired output is unsafe")
	}
	if !matches(payload, request) {
		return nil, acquisitionError(request.ArtifactID + " acquired bytes differ from the reviewed lock")
	}
	return payload, nil
}

// File places one object in destination and admits it. The destination must
// already exist as the caller's private staging file. A local input is copied
// from its opened inode; otherwise curl writes the destination.
func File(ctx context.Context, request Request, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	budget := request.Budget
	if budget != Generic {
		budget = Large
	}
	limits := budgetLimits(budget)
	if request.Size < 1 || request.Size > limits.maxBytes {
		return acquisitionError(request.ArtifactID + " locked raw size is outside the " + limits.id + " artifact budget")
	}
	if request.LocalInput != "" {
		if admitted, err := copyBounded(request.LocalInput, destination, request); err != nil || !admitted {
			return acquisitionError(request.ArtifactID + " local input failed locked identity validation")
		}
		return nil
	}
	if err := fetch(ctx, request, destination, budget); err != nil {
		return err
	}
	admitted, err := fileMatches(destination, request)
	if err != nil {
		return acquisitionError(request.ArtifactID + " acquired output is unsafe")
	}
	if !admitted {
		return acquisitionError(request.ArtifactID + " acquired bytes differ from the reviewed lock")
	}
	return nil
}

func fetch(ctx context.Context, request Request, output string, budget Budget) error {
	outcome, err := transfer(ctx, transferSpec{url: request.URL, output: output, maxBytes: request.Size, budget: budget})
	if err != nil {
		return err
	}
	if outcome != reasonQualified {
		return acquisitionError(request.ArtifactID + " acquisition failed: " + outcome)
	}
	return nil
}

// temporaryDirectory makes a private directory below the resolved temporary
// root.
func temporaryDirectory() (string, error) {
	base, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return "", err
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return "", err
	}
	return os.MkdirTemp(base, "raes-artifact-acquisition-")
}

func matches(payload []byte, request Request) bool {
	digest := sha256.Sum256(payload)
	return int64(len(payload)) == request.Size && hex.EncodeToString(digest[:]) == request.SHA256
}
