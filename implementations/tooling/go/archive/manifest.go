package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
)

const (
	manifestSchema = "raes-installed-tree/v1"
	kindKey        = "kind"
	pathKey        = "path"
	// MaxManifestBytes bounds a manifest that a validator can reopen later.
	MaxManifestBytes = 64 * 1024 * 1024
)

var sha256Text = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Descriptor is the reviewed identity of a complete tree.
type Descriptor struct {
	Format         Format
	ManifestSHA256 string
	Files          int64
	Directories    int64
	Symlinks       int64
	Bytes          int64
}

type manifestEntry struct {
	Executable *bool   `json:"executable,omitempty"`
	Kind       Kind    `json:"kind"`
	Path       string  `json:"path"`
	SHA256     *string `json:"sha256,omitempty"`
	Size       *int64  `json:"size,omitempty"`
	Target     *string `json:"target,omitempty"`
}

// ManifestBytes returns the canonical manifest: compact, sorted keys and
// ASCII escapes, with entries sorted by path.
func ManifestBytes(entries []Entry, format Format) ([]byte, error) {
	if format != TarGz && format != Deb {
		return nil, ErrUnsupportedFormat
	}
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	documents := make([]manifestEntry, len(sorted))
	for i, entry := range sorted {
		document := manifestEntry{Kind: entry.Kind, Path: entry.Path}
		switch entry.Kind {
		case Regular:
			executable, digest, size := entry.Executable, entry.SHA256, entry.Size
			document.Executable, document.SHA256, document.Size = &executable, &digest, &size
		case Symlink:
			target := entry.Target
			document.Target = &target
		case Directory:
		}
		documents[i] = document
	}
	data, err := json.Marshal(map[string]any{"entries": documents, "format": format, "schema": manifestSchema})
	if err != nil {
		return nil, err
	}
	return canonjson.Sorted(data, true)
}

// Describe returns the reviewed identity of an admitted tree.
func Describe(entries []Entry, format Format) (Descriptor, error) {
	data, err := ManifestBytes(entries, format)
	if err != nil {
		return Descriptor{}, err
	}
	sum := sha256.Sum256(data)
	descriptor := Descriptor{Format: format, ManifestSHA256: hex.EncodeToString(sum[:])}
	for _, entry := range entries {
		switch entry.Kind {
		case Regular:
			descriptor.Files++
			descriptor.Bytes += entry.Size
		case Directory:
			descriptor.Directories++
		case Symlink:
			descriptor.Symlinks++
		}
	}
	return descriptor, nil
}

// ParseManifest parses a retained manifest. The bytes must be the canonical
// encoding of entries whose identity equals the reviewed descriptor; any
// other form is a tree integrity failure.
func ParseManifest(data []byte, descriptor Descriptor) (map[string]Entry, error) {
	var document struct {
		Entries []map[string]json.RawMessage `json:"entries"`
		Format  string                       `json:"format"`
		Schema  string                       `json:"schema"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil || document.Schema != manifestSchema || (document.Format != string(TarGz) && document.Format != string(Deb)) {
		return nil, ErrTreeIntegrity
	}
	entries, ok := parseEntries(document.Entries)
	if !ok {
		return nil, ErrTreeIntegrity
	}
	byPath := map[string]Entry{}
	kinds := map[string]Kind{}
	for _, entry := range entries {
		byPath[entry.Path] = entry
		kinds[entry.Path] = entry.Kind
	}
	canonical, err := ManifestBytes(entries, descriptor.Format)
	if err != nil || len(byPath) != len(entries) || !bytes.Equal(canonical, data) {
		return nil, ErrTreeIntegrity
	}
	observed, err := Describe(entries, descriptor.Format)
	if err != nil || observed != descriptor || !structured(entries, kinds) {
		return nil, ErrTreeIntegrity
	}
	return byPath, nil
}

// parseEntries parses every raw manifest entry in order.
func parseEntries(raws []map[string]json.RawMessage) ([]Entry, bool) {
	entries := make([]Entry, 0, len(raws))
	for _, raw := range raws {
		entry, ok := parseEntry(raw)
		if !ok {
			return nil, false
		}
		entries = append(entries, entry)
	}
	return entries, true
}

// structured reports whether every entry has a directory parent and every
// link is confined.
func structured(entries []Entry, kinds map[string]Kind) bool {
	for _, entry := range entries {
		parent := path.Dir(entry.Path)
		if parent != "." && kinds[parent] != Directory || entry.Kind == Symlink && !confined(entry.Path, entry.Target, kinds) {
			return false
		}
	}
	return true
}

func parseEntry(raw map[string]json.RawMessage) (Entry, bool) {
	fields := map[Kind][]string{
		Directory: {kindKey, pathKey},
		Symlink:   {kindKey, pathKey, "target"},
		Regular:   {"executable", kindKey, pathKey, "sha256", "size"},
	}
	var entry Entry
	if json.Unmarshal(raw[kindKey], &entry.Kind) != nil || json.Unmarshal(raw[pathKey], &entry.Path) != nil {
		return Entry{}, false
	}
	expected, known := fields[entry.Kind]
	keys := make([]string, 0, len(raw))
	for key := range raw {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	if !known || !slices.Equal(keys, expected) || !portablePath(entry.Path, maxTreePathDepth) {
		return Entry{}, false
	}
	switch entry.Kind {
	case Symlink:
		valid := json.Unmarshal(raw["target"], &entry.Target) == nil && targetShapeSafe(entry.Target)
		return entry, valid
	case Regular:
		valid := json.Unmarshal(raw["executable"], &entry.Executable) == nil && json.Unmarshal(raw["sha256"], &entry.SHA256) == nil &&
			json.Unmarshal(raw["size"], &entry.Size) == nil && sha256Text.MatchString(entry.SHA256) && entry.Size >= 0
		return entry, valid
	case Directory:
	}
	return entry, true
}
