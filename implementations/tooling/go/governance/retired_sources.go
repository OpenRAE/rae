package governance

import (
	_ "embed"
	"encoding/json"
	"sync"
)

// retiredSourceRecord lists the Python paths that published research bundles
// and the published proof manifest cite and that this repository no longer holds. Each entry binds the content
// at the recorded revision, so a bundle stays checkable without the source.
//
//go:embed retired_sources.json
var retiredSourceRecord []byte

type retiredSources struct {
	Schema      string                       `json:"schema"`
	Repository  string                       `json:"repository"`
	Revision    string                       `json:"revision"`
	Files       map[string]retiredSourceFile `json:"files"`
	Directories map[string]string            `json:"directories"` // Path to Git tree.
}

type retiredSourceFile struct {
	SHA256 string   `json:"sha256"`
	Tests  []string `json:"tests,omitempty"`
}

//nolint:gochecknoglobals // Immutable decoded form of the embedded record.
var loadRetiredSources = sync.OnceValues(func() (retiredSources, error) {
	var record retiredSources
	err := json.Unmarshal(retiredSourceRecord, &record)
	return record, err
})

func retiredFile(name string) (retiredSourceFile, bool) {
	record, err := loadRetiredSources()
	file, found := record.Files[name]
	return file, err == nil && found
}

func retiredDirectory(name string) bool {
	record, err := loadRetiredSources()
	return err == nil && record.Directories[name] != ""
}

// RetiredSource returns the revision and the SHA-256 digest of a source that
// published evidence cites and that this repository no longer holds.
func RetiredSource(name string) (revision, digest string, ok bool) {
	file, found := retiredFile(name)
	if !found {
		return "", "", false
	}
	record, err := loadRetiredSources()
	return record.Revision, file.SHA256, err == nil
}
