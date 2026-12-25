package module

import (
	"bytes"
	"compress/gzip"
)

// publisherGzip writes one gzip member without a name or a modification time.
// The compressed bytes depend on the Go version; the tar bytes do not.
func publisherGzip(raw []byte, limit int64) ([]byte, error) {
	var result bytes.Buffer
	writer, err := gzip.NewWriterLevel(&boundedWriter{writer: &result, remaining: limit}, gzip.BestCompression)
	if err != nil {
		return nil, operational(err)
	}
	if _, err = writer.Write(raw); err != nil {
		return nil, err
	}
	if err = writer.Close(); err != nil {
		return nil, err
	}
	return result.Bytes(), nil
}
