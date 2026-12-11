package temporal

import (
	"context"

	"go.temporal.io/sdk/client"
)

type provider struct{}

func (provider) GetHeaders(context.Context) (map[string]string, error) { return nil, nil }

func (provider) GetName() string { return "" } // want `function name GetName has a Get prefix; name it for the value it returns`

type unrelated struct{}

func (unrelated) GetHeaders() string { return "" } // want `function name GetHeaders has a Get prefix; name it for the value it returns`

var _ = client.Options{HeadersProvider: provider{}}
