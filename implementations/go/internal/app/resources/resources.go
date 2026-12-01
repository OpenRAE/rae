// Package resources exposes the authoring guidance, reference documents and
// examples embedded in Go binaries. Files are read-only. Access never consults
// a checkout or the network.
package resources

import (
	"embed"
	"io/fs"

	"github.com/OpenRAE/rae/implementations/go/internal/contract/corpus"
)

// The embed directive requires a package variable. embed.FS has no write API.
//
//go:embed data/*
var pieces embed.FS

// Open returns the embedded authoring resources. Corrupt or missing resources are errors.
func Open() (fs.FS, error) { return corpus.Unpack(pieces) }
