package client

import "context"

type Options struct {
	HeadersProvider interface {
		GetHeaders(context.Context) (map[string]string, error)
	}
}
