package governance

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
)

func publicFileDigest(r *repository, name string) (string, error) {
	resolved, err := r.resolve(name)
	if err != nil {
		return "", err
	}
	file, err := r.root.Open(resolved)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}
