package admission

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"reflect"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

// maxEmptyArtifactReads limits successive reads that return no bytes and no error.
const maxEmptyArtifactReads = 100

// errArtifactReader reports a caller reader that broke the io.Reader contract
// or failed. It keeps no foreign detail.
var errArtifactReader = errors.New("admission: artifact reader failed")

// readArtifact reads one forward-only stream to its declared size and returns
// the hexadecimal checksum. It asks for at most one excess byte, so that longer
// content fails. A non-nil retained buffer also receives the content. Callers
// apply their resource limits first and compare the checksum.
func readArtifact(reader io.Reader, size int64, algorithm string, retained *bytes.Buffer) (string, error) {
	checksum, ok := digest.NewChecksum(algorithm)
	if !ok || artifactReaderMissing(reader) {
		return "", invalid()
	}
	buffer := make([]byte, 64<<10)
	var total int64
	for empty := 0; total <= size; {
		n, err := readArtifactChunk(reader, buffer[:min(int64(len(buffer)-1), size-total)+1])
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		total += int64(n)
		_, _ = checksum.Write(buffer[:n])
		if retained != nil {
			_, _ = retained.Write(buffer[:n])
		}
		if err != nil {
			break
		}
		if empty++; n > 0 {
			empty = 0
		}
		if empty == maxEmptyArtifactReads {
			return "", errArtifactReader
		}
	}
	if total != size {
		return "", invalid()
	}
	return hex.EncodeToString(checksum.Sum(nil)), nil
}

// readArtifactChunk contains the panic, the false count and the error of a
// foreign reader. The result error is nil, io.EOF or errArtifactReader.
func readArtifactChunk(reader io.Reader, buffer []byte) (n int, err error) {
	defer func() {
		if recover() != nil {
			n, err = 0, errArtifactReader
		}
	}()
	n, err = reader.Read(buffer)
	if n < 0 || n > len(buffer) {
		return 0, errArtifactReader
	}
	if err == nil {
		return n, nil
	}
	if errors.Is(err, io.EOF) {
		return n, io.EOF
	}
	return 0, errArtifactReader
}

func artifactReaderMissing(reader io.Reader) bool {
	if reader == nil {
		return true
	}
	v := reflect.ValueOf(reader)
	kind := v.Kind()
	return (kind == reflect.Chan || kind == reflect.Func || kind == reflect.Interface || kind == reflect.Map || kind == reflect.Pointer || kind == reflect.Slice) && v.IsNil()
}
