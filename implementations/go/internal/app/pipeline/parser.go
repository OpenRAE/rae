package pipeline

import (
	"sync"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// The native parser owns immutable schemas; each request owns its composition state.
var defaultParser = sync.OnceValues(func() (*authoring.Parser, error) { //nolint:gochecknoglobals // An immutable owner loaded once.
	return authoring.New(source.DefaultLimits())
})
