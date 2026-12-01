package parity

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/processor"
)

func processorManifestRunner() Runner {
	// Supply the frozen recording's release version to the native builder.
	// Version selection is an application input, not processor semantics.
	manifest, err := processor.Manifest("12.0.0", nil)
	return func(_ context.Context, _ Case) (json.RawMessage, error) {
		if err != nil {
			return nil, err
		}
		return formatEnvelope(0, manifest)
	}
}
