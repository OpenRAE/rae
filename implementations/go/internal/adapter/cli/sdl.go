package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/spf13/pflag"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/app/modules"
)

// lockfileName is the lockfile that sits next to a root source.
const lockfileName = "raes.lock.json"

// maxKeyBytes bounds a private key file read.
const maxKeyBytes = 1 << 20

var moduleService = sync.OnceValues(modules.New) //nolint:gochecknoglobals // The parser owner is immutable and loaded once.

// refuse writes one value-free failure line and returns status 1. The line
// names the failure kind and its stable name, never the error text, which can
// carry registry locations, host paths or authored content.
func (c call) refuse(action, name string, err error) int {
	kind := "a module registry, cache or layout operation failed"
	switch {
	case classified(err, fault.InvalidInput, fault.EvidenceIntegrity):
		kind = "the input was rejected"
	case classified(err, fault.Conflict):
		kind = "the request conflicts with the existing layout"
	}
	c.errorf("error: could not %s %s: %s (%s)", action, name, kind, failureName(err))
	return 1
}

// sdlFailure maps a module service failure to its status.
func (c call) sdlFailure(ctx context.Context, action, name string, err error) int {
	if usage, ok := errors.AsType[*modules.UsageError](err); ok {
		return c.usage("Invalid value: " + usage.Error())
	}
	if _, known := fault.CategoryOf(err); known {
		return c.refuse(action, name, err)
	}
	return unexpected(ctx, []string{groupSDL, action}, err)
}

// moduleRequest opens the workspace of a root source. The caller runs the
// returned close function after the service call.
func (c call) moduleRequest(name string) (modules.Request, func(), error) {
	space, err := c.files(name)
	if err != nil {
		return modules.Request{}, noClose, err
	}
	return modules.Request{Files: space.files, Root: space.name, Cache: c.host.Cache}, space.close, nil
}

func formatSpec() spec {
	return spec{path: []string{groupSDL, leafFormat}, summary: "Migrate recognized legacy syntax and emit canonical sdl-yaml/v1.", operands: []string{operandPath},
		define: func(flags *pflag.FlagSet) func(context.Context, call) int {
			write := flags.Bool("write", false, "Replace the source file with canonical SDL YAML.")
			check := flags.Bool("check", false, "Fail when the source is not already canonical.")
			return func(ctx context.Context, c call) int { return c.format(ctx, *write, *check) }
		}}
}

func (c call) format(ctx context.Context, write, check bool) int {
	name := c.operands[0]
	if message := c.existing(operandPath, name); message != "" {
		return c.usage(message)
	}
	if write && check {
		return c.usage("Invalid value: --write and --check are mutually exclusive")
	}
	service, err := moduleService()
	if err != nil {
		return unexpected(ctx, []string{groupSDL, leafFormat}, err)
	}
	request, closeWorkspace, err := c.moduleRequest(name)
	defer closeWorkspace()
	if err != nil {
		return unexpected(ctx, []string{groupSDL, leafFormat}, err)
	}
	result, err := service.Format(ctx, request)
	if err != nil {
		return c.formatRefusal(ctx, name, err)
	}
	for _, advisory := range result.Advisories {
		c.errorf("%s:%d:%d: %s [%s]", name, advisory.Line, advisory.Column, advisory.Severity, advisory.Code)
	}
	switch {
	case check:
		if !bytes.Equal(result.Content, result.Original) {
			c.errorf("%s: not canonical", name)
			return 1
		}
		return 0
	case write:
		if err = os.WriteFile(c.path(name), result.Content, 0o644); err != nil { //nolint:gosec // The operator names the file; the reference writes it with default permissions.
			return c.refuse(leafFormat, name, fault.New(fault.Operational, "write-failed", err))
		}
		return c.output(ctx, leafFormat, name+"\n")
	default:
		return c.output(ctx, leafFormat, string(result.Content))
	}
}

// formatRefusal keeps the reference split: a refused source is a usage error,
// and a semantic, import fetch or layout failure is a refusal.
func (c call) formatRefusal(ctx context.Context, name string, err error) int {
	if usage, ok := errors.AsType[*modules.UsageError](err); ok {
		return c.usage("Invalid value: " + usage.Error())
	}
	code := failureName(err)
	switch {
	case code == "sdl-semantic-invalid", classified(err, fault.Operational, fault.Conflict):
		return c.refuse(leafFormat, name, err)
	case classified(err, fault.InvalidInput, fault.EvidenceIntegrity):
		return c.usage("Invalid value: the SDL source was rejected (" + code + ")")
	default:
		return unexpected(ctx, []string{groupSDL, leafFormat}, err)
	}
}

func resolveSpec() spec {
	return spec{path: []string{groupSDL, leafResolve}, summary: "Resolve SDL imports and write/update the lockfile.", operands: []string{operandPath},
		define: func(flags *pflag.FlagSet) func(context.Context, call) int {
			lockfile := flags.String("lockfile", "", "Override lockfile path (default: alongside SDL as "+lockfileName+").")
			pathOption(flags, "lockfile", false)
			return func(ctx context.Context, c call) int { return c.resolve(ctx, *lockfile) }
		}}
}

func (c call) resolve(ctx context.Context, lockfile string) int {
	name := c.operands[0]
	if message := c.existing(operandPath, name); message != "" {
		return c.usage(message)
	}
	service, err := moduleService()
	if err != nil {
		return unexpected(ctx, []string{groupSDL, leafResolve}, err)
	}
	request, closeWorkspace, err := c.moduleRequest(name)
	defer closeWorkspace()
	if err != nil {
		return unexpected(ctx, []string{groupSDL, leafResolve}, err)
	}
	encoded, err := service.Resolve(ctx, request)
	if err != nil {
		return c.sdlFailure(ctx, "resolve the imports of", name, err)
	}
	output := lockfile
	if output == "" {
		output = filepath.Join(filepath.Dir(name), lockfileName)
	}
	target := c.path(output)
	if err = os.MkdirAll(filepath.Dir(target), 0o755); err == nil { //nolint:gosec // The operator names the lockfile location.
		err = os.WriteFile(target, encoded, 0o644) //nolint:gosec // The lockfile is not secret.
	}
	if err != nil {
		return c.refuse("resolve the imports of", name, fault.New(fault.Operational, "write-failed", err))
	}
	return c.output(ctx, leafResolve, output+"\n")
}

func verifySpec() spec {
	return spec{path: []string{groupSDL, leafVerify}, summary: "Verify lockfile, trust policy, and import expansion.", operands: []string{operandPath},
		define: func(*pflag.FlagSet) func(context.Context, call) int {
			return func(ctx context.Context, c call) int { return c.verify(ctx) }
		}}
}

func (c call) verify(ctx context.Context) int {
	name := c.operands[0]
	if message := c.existing(operandPath, name); message != "" {
		return c.usage(message)
	}
	service, err := moduleService()
	if err != nil {
		return unexpected(ctx, []string{groupSDL, leafVerify}, err)
	}
	request, closeWorkspace, err := c.moduleRequest(name)
	defer closeWorkspace()
	if err != nil {
		return unexpected(ctx, []string{groupSDL, leafVerify}, err)
	}
	if err = service.Verify(ctx, request); err != nil {
		return c.sdlFailure(ctx, "verify the imports of", name, err)
	}
	return c.output(ctx, leafVerify, "imports verified\n")
}

func publishSpec() spec {
	return spec{path: []string{groupSDL, leafPublish}, summary: "Package an SDL module and report its usable immutable OCI layout.", operands: []string{operandPath},
		define: func(flags *pflag.FlagSet) func(context.Context, call) int {
			output := flags.String("output-dir", "dist", "Directory for the versioned OCI layout slot; result layout_dir is the usable immutable layout.")
			pathOption(flags, "output-dir", false)
			signer := flags.String("signer-id", "", "Signer identity label.")
			annotate(flags, "signer-id", "empty-default")
			key := flags.String("private-key", "", "Optional Ed25519 PEM private key used to sign the module bundle.")
			pathOption(flags, "private-key", true)
			return func(ctx context.Context, c call) int { return c.publish(ctx, *output, *signer, *key) }
		}}
}

func (c call) publish(ctx context.Context, output, signer, keyPath string) int {
	name := c.operands[0]
	if message := c.existing(operandPath, name); message != "" {
		return c.usage(message)
	}
	var key []byte
	if keyPath != "" {
		if message := c.existing("--private-key", keyPath); message != "" {
			return c.usage(message)
		}
		var err error
		if key, err = readLimited(c.path(keyPath), maxKeyBytes); err != nil {
			return c.refuse(leafPublish, name, fault.New(fault.Operational, "key-unreadable", err))
		}
	}
	service, err := moduleService()
	if err != nil {
		return unexpected(ctx, []string{groupSDL, leafPublish}, err)
	}
	request, closeWorkspace, err := c.moduleRequest(name)
	defer closeWorkspace()
	if err != nil {
		return unexpected(ctx, []string{groupSDL, leafPublish}, err)
	}
	publication, err := service.Publish(ctx, modules.PublishRequest{Request: request, Output: c.path(output), Signer: signer, Key: key})
	if err != nil {
		return c.sdlFailure(ctx, leafPublish, name, err)
	}
	if !filepath.IsAbs(output) {
		publication.LayoutDir = c.relative(publication.LayoutDir)
	}
	if err = c.writeJSON(publication); err != nil {
		return unexpected(ctx, []string{groupSDL, leafPublish}, err)
	}
	return 0
}

// readLimited reads at most limit bytes of a file and refuses a larger file.
func readLimited(name string, limit int64) ([]byte, error) {
	file, err := os.Open(name) //nolint:gosec // The operator names the file.
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("file exceeds the read limit")
	}
	return data, nil
}

// relative returns a host path relative to the working directory, as the
// operator named it, or the path unchanged when it has no relative form.
func (c call) relative(name string) string {
	base := c.host.Dir
	if base == "" {
		base = "."
	}
	absolute, err := filepath.Abs(base)
	if err != nil {
		return name
	}
	relative, err := filepath.Rel(absolute, name)
	if err != nil {
		return name
	}
	return filepath.ToSlash(relative)
}
