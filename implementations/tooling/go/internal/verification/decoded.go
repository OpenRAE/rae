package verification

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
)

// Compressed fixtures hide their text from the file scanner. This check
// decodes each one and gives the text to the same scanner and configuration.
const (
	decodedFixtureLimit = 64 << 20
	encodedPieceLimit   = 512 << 10
	// The scanner configuration binds the public test vectors to this name.
	decodedFixtures = "parity-decoded"
)

var errFixture = errors.New("compressed fixture is invalid or exceeds its limit")

func (r runner) scanDecodedFixtures(ctx context.Context) stageResult {
	target := filepath.Join(r.scratch, decodedFixtures)
	if err := os.Mkdir(target, 0o700); err != nil {
		return refusal(statusError, "private fixture directory could not be created", 1)
	}
	found := 0
	for _, module := range r.model.Modules {
		count, err := decodeFixtures(ctx, r.root.FS(), module.Dir, target)
		if err != nil {
			return refusal(statusFailed, "a compressed fixture could not be decoded for the scanner", 1)
		}
		found += count
	}
	if found == 0 {
		return refusal(statusFailed, "no compressed fixture was found", 1)
	}
	binary, err := ensureDevelopmentTool(ctx, r.dir, "gitleaks", "")
	if err != nil {
		return refusal(statusError, "locked Gitleaks is unavailable", 1)
	}
	return runCommand(command(ctx, r.scratch, binary, "dir", "--config", filepath.Join(r.dir, ".gitleaks.toml"),
		"--no-banner", "--redact", "--log-level", "warn", decodedFixtures))
}

// decodeFixtures writes the text of each compressed file below dir to target.
func decodeFixtures(ctx context.Context, files fs.FS, dir, target string) (int, error) {
	count := 0
	err := fs.WalkDir(files, dir, func(name string, entry fs.DirEntry, err error) error {
		if err == nil {
			err = ctx.Err()
		}
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		encoded, err := encodedFixture(files, name)
		if err != nil || encoded == nil {
			return err
		}
		stream, err := gzip.NewReader(bytes.NewReader(encoded))
		if err != nil {
			return errFixture
		}
		content, err := io.ReadAll(io.LimitReader(stream, decodedFixtureLimit+1))
		if err != nil || len(content) > decodedFixtureLimit {
			return errFixture
		}
		count++
		sum := sha256.Sum256(content)
		return os.WriteFile(filepath.Join(target, hex.EncodeToString(sum[:])), content, 0o600)
	})
	return count, err
}

// encodedFixture returns the gzip bytes of a file, joins an input that is
// stored in pieces, and returns nil for any other file.
func encodedFixture(files fs.FS, name string) ([]byte, error) {
	file, err := files.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	head := make([]byte, 2)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	if bytes.Equal(head[:n], []byte{0x1f, 0x8b}) {
		return fs.ReadFile(files, name)
	}
	if path.Base(path.Dir(name)) != "inputs" {
		return nil, nil
	}
	raw, err := fs.ReadFile(files, name)
	if err != nil {
		return nil, err
	}
	var index struct {
		Parts int `json:"parts"`
	}
	if json.Unmarshal(raw, &index) != nil || index.Parts == 0 {
		return nil, nil
	}
	if index.Parts < 0 || index.Parts > decodedFixtureLimit/encodedPieceLimit*4 {
		return nil, errFixture
	}
	var joined []byte
	for i := range index.Parts {
		piece, err := fs.ReadFile(files, path.Join(path.Dir(path.Dir(name)), "pieces", path.Base(name), strconv.Itoa(i)))
		if err != nil || len(piece) == 0 || len(piece) > encodedPieceLimit || piece[0] != 0 {
			return nil, errFixture
		}
		joined = append(joined, piece[1:]...)
	}
	return joined, nil
}
