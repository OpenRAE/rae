package conformance

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

// limitedBuffer keeps the first bytes written to it, up to its capacity,
// and discards the rest.
type limitedBuffer struct {
	data     []byte
	capacity int
}

func (b *limitedBuffer) Write(data []byte) (int, error) {
	if room := b.capacity - len(b.data); room > 0 {
		b.data = append(b.data, data[:min(room, len(data))]...)
	}
	return len(data), nil
}

// readBounded reads one file of a tree. It keeps at most limit+1 bytes, so
// a caller can refuse an oversize file without holding it in memory, and it
// returns the digest of every byte of the file.
func readBounded(fsys fs.FS, name string, limit int) ([]byte, string, error) {
	file, err := fsys.Open(name)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	kept := &limitedBuffer{capacity: limit + 1}
	if _, err = io.Copy(io.MultiWriter(hash, kept), file); err != nil {
		return nil, "", err
	}
	return kept.data, digest.Prefix + hex.EncodeToString(hash.Sum(nil)), nil
}
