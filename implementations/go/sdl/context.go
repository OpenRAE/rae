package sdl

import (
	"context"
	"io/fs"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/sdl/module"
)

// SourceContext grants only the supplied source and explicit module authority.
type SourceContext struct {
	Root      string
	RootBytes []byte
	FS        fs.FS
	Sources   map[string][]byte
	Lock      *module.Lockfile
	Trust     module.TrustPolicy
}

// ParseContext composes and validates source using only explicit module and filesystem authority.
//
//nolint:ireturn // The declared SDL API returns a sealed native source handle.
func ParseContext(source SourceContext, options ParseOptions) (Scenario, error) {
	return ParseSourceWithContext(context.Background(), source, options)
}

//nolint:ireturn // The declared SDL API returns a sealed native source handle.
func parseSourceContext(ctx context.Context, source SourceContext, options ParseOptions) (Scenario, error) {
	if err := checkParsingContext(ctx); err != nil {
		return nil, err
	}
	if err := options.Validate(); err != nil {
		return nil, err
	}
	request, err := authoring.CaptureContext(source.native(), nativeLimits(options.Limits))
	if err != nil {
		return nil, err
	}
	return parseRequest(ctx, request, options, true)
}

// native returns the context in the form of its native owner.
func (s SourceContext) native() authoring.SourceContext {
	return authoring.SourceContext{Root: s.Root, RootBytes: s.RootBytes, FS: s.FS, Sources: s.Sources, Lock: s.Lock, Trust: s.Trust}
}
