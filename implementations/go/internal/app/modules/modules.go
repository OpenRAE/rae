// Package modules provides the SDL source and module services of the raes
// command: canonical formatting and the module resolve, verify and publish
// flows. Each service reads only the files that its request names and
// renders no command output.
package modules

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
	"github.com/OpenRAE/rae/implementations/go/sdl/module"
)

// trustFile is the module trust policy that sits next to a root source.
const trustFile = "raes-trust.yaml"

// UsageError is a refused request that the caller can correct. Its text is
// value-free apart from the names that the caller supplied.
type UsageError struct{ reason string }

func (e *UsageError) Error() string { return e.reason }

// Category reports a usage refusal as invalid input.
func (e *UsageError) Category() fault.Category { return fault.InvalidInput }

// Request names one root source. Files holds the root and its local imports.
// Cache is the module cache directory; empty selects the user cache.
type Request struct {
	Files fs.FS
	Root  string
	Cache string
}

// PublishRequest adds the publication inputs. Output is a host directory.
// Key holds an optional Ed25519 PEM private key.
type PublishRequest struct {
	Request

	Output, Signer string
	Key            []byte
}

// Advisory is one value-free migration finding of a formatted source.
type Advisory struct {
	Code, Severity string
	Line, Column   int
}

// Formatted holds the original and canonical source and the migration
// advisories.
type Formatted struct {
	Original   []byte
	Content    []byte
	Advisories []Advisory
}

// Service holds the immutable source parser. It is safe for concurrent use.
type Service struct{ parser *authoring.Parser }

// New loads the packaged parser.
func New() (*Service, error) {
	parser, err := authoring.New(source.DefaultLimits())
	if err != nil {
		return nil, err
	}
	return &Service{parser: parser}, nil
}

// OpenRegistry opens the module registry that resolves the OCI imports of a
// root source. It applies the trust policy next to the root when one exists.
// An empty cache selects the user cache directory. The registry creates the
// cache only when it resolves an OCI import.
func OpenRegistry(files fs.FS, root, cache string) (*module.Registry, error) {
	policy := module.DefaultPolicy()
	raw, err := readSource(files, path.Join(path.Dir(root), trustFile))
	switch {
	case err == nil && int64(len(raw)) > sourceLimit():
		return nil, fault.New(fault.InvalidInput, "trust-policy-too-large", nil)
	case err == nil:
		if policy, err = module.DecodePolicy(raw); err != nil {
			return nil, err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, fault.New(fault.Operational, "trust-policy-unreadable", err)
	}
	// The registry opens the cache only for an OCI import. Without a user
	// cache directory the registry has no cache, and only an OCI import
	// fails.
	if cache == "" {
		if base, err := os.UserCacheDir(); err == nil {
			cache = filepath.Join(base, "raes", "module-cache")
		}
	}
	return module.NewRegistry(cache, policy, nil)
}

// Format reads the root as UTF-8 text with universal newlines, migrates
// recognized legacy syntax and returns canonical sdl-yaml/v1. Original holds
// the text that the root had before formatting.
func (s *Service) Format(ctx context.Context, request Request) (Formatted, error) {
	// The parser limit applies to the text after newline normalization,
	// which can make the source at most half as long. A read of twice the
	// limit plus one byte is sufficient: a larger source stays larger than
	// the limit after normalization, and the parser refuses it.
	bound := 2*sourceLimit() + 1
	raw, err := readBounded(request.Files, request.Root, bound)
	if err != nil {
		return Formatted{}, &UsageError{reason: "SDL source is not readable"}
	}
	if !utf8.Valid(completeRunes(raw, int64(len(raw)) == bound)) {
		return Formatted{}, &UsageError{reason: "SDL source must be valid UTF-8"}
	}
	original := bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\r"), []byte("\n"))
	registry, err := OpenRegistry(request.Files, request.Root, request.Cache)
	if err != nil {
		return Formatted{}, err
	}
	defer func() { _ = registry.Close() }()
	result, err := s.parser.FormatContext(ctx, authoring.Request{Source: original, Name: request.Root, FS: request.Files, Registry: registry})
	if err != nil {
		return Formatted{}, err
	}
	advisories := make([]Advisory, 0, len(result.Diagnostics))
	for _, finding := range result.Diagnostics {
		advisories = append(advisories, Advisory{Code: finding.Code, Severity: finding.Severity, Line: finding.Range.Start.Line, Column: finding.Range.Start.Column})
	}
	return Formatted{Original: original, Content: result.Content, Advisories: advisories}, nil
}

// Resolve resolves the direct imports of the root and returns the lockfile
// bytes: sorted keys, two-space indentation and a final newline.
func (s *Service) Resolve(ctx context.Context, request Request) ([]byte, error) {
	lock, err := s.resolve(ctx, request)
	if err != nil {
		return nil, err
	}
	return encodeLock(lock)
}

func (s *Service) resolve(ctx context.Context, request Request) (module.Lockfile, error) {
	registry, err := OpenRegistry(request.Files, request.Root, request.Cache)
	if err != nil {
		return module.Lockfile{}, err
	}
	defer func() { _ = registry.Close() }()
	return registry.ResolveLock(ctx, request.Files, request.Root, s.parser)
}

// Verify checks that the lockfile next to the root matches a new resolution,
// then parses and validates the root with its imports.
func (s *Service) Verify(ctx context.Context, request Request) error {
	directory := path.Dir(request.Root)
	if _, err := fs.Stat(request.Files, path.Join(directory, module.LockfileName)); errors.Is(err, fs.ErrNotExist) {
		return &UsageError{reason: "No " + module.LockfileName + " found next to the source; run `raes sdl resolve` first."}
	}
	existing, err := module.LoadLockfile(request.Files, directory)
	if err != nil {
		return err
	}
	expected, err := s.resolve(ctx, request)
	if err != nil {
		return err
	}
	if existing.SchemaVersion != expected.SchemaVersion || !slices.Equal(existing.Imports, expected.Imports) {
		return &UsageError{reason: "Import lockfile is stale or does not match current resolution."}
	}
	content, err := readSource(request.Files, request.Root)
	if err != nil {
		return fault.New(fault.Operational, "source-unreadable", err)
	}
	registry, err := OpenRegistry(request.Files, request.Root, request.Cache)
	if err != nil {
		return err
	}
	defer func() { _ = registry.Close() }()
	document, err := s.parser.DecodeContext(ctx, authoring.Request{Source: content, Name: request.Root, FS: request.Files, Registry: registry})
	if err != nil {
		return err
	}
	_, _, err = s.parser.Validate(document)
	return err
}

// Publish packages the root module and writes its versioned immutable OCI
// layout below the output directory.
func (s *Service) Publish(ctx context.Context, request PublishRequest) (module.Publication, error) {
	registry, err := OpenRegistry(request.Files, request.Root, request.Cache)
	if err != nil {
		return module.Publication{}, err
	}
	defer func() { _ = registry.Close() }()
	return registry.Publish(ctx, request.Files, request.Root, request.Output, request.Signer, request.Key, s.parser)
}

type lockRow struct {
	Source           string `json:"source"`
	Namespace        string `json:"namespace"`
	RequestedVersion string `json:"requested_version"`
	ResolvedSource   string `json:"resolved_source"`
	ModuleID         string `json:"module_id"`
	ModuleVersion    string `json:"module_version"`
	ManifestDigest   string `json:"manifest_digest"`
	ContentDigest    string `json:"content_digest"`
	ExportHash       string `json:"export_hash"`
	SignerID         string `json:"signer_id"`
}

func encodeLock(lock module.Lockfile) ([]byte, error) {
	rows := make([]lockRow, 0, len(lock.Imports))
	for _, record := range lock.Imports {
		rows = append(rows, lockRow{
			Source: record.Source, Namespace: record.Namespace, RequestedVersion: record.RequestedVersion,
			ResolvedSource: record.ResolvedSource, ModuleID: record.ModuleID, ModuleVersion: record.ModuleVersion,
			ManifestDigest: record.ManifestDigest, ContentDigest: record.ContentDigest, ExportHash: record.ExportHash, SignerID: record.SignerID,
		})
	}
	raw, err := json.Marshal(map[string]any{"schema_version": lock.SchemaVersion, "imports": rows})
	if err != nil {
		return nil, err
	}
	sorted, err := canonjson.Sorted(raw, true)
	if err != nil {
		return nil, err
	}
	var indented bytes.Buffer
	if err = json.Indent(&indented, sorted, "", "  "); err != nil {
		return nil, err
	}
	return append(indented.Bytes(), '\n'), nil
}

// sourceLimit is the byte limit of an SDL source and its workspace metadata.
func sourceLimit() int64 { return source.DefaultLimits().MaxInputBytes }

// readSource reads at most one byte more than the source limit, so the owner
// refuses an oversized input without an unbounded read.
func readSource(files fs.FS, name string) ([]byte, error) {
	return readBounded(files, name, sourceLimit()+1)
}

// readBounded reads at most bound bytes of a file.
func readBounded(files fs.FS, name string, bound int64) ([]byte, error) {
	file, err := files.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return io.ReadAll(io.LimitReader(file, bound))
}

// completeRunes removes an incomplete UTF-8 sequence at the end of a
// truncated read, so that the UTF-8 check examines only the bytes it has.
func completeRunes(raw []byte, truncated bool) []byte {
	if !truncated {
		return raw
	}
	for i := len(raw) - 1; i >= 0 && i >= len(raw)-utf8.UTFMax; i-- {
		if utf8.RuneStart(raw[i]) {
			if !utf8.FullRune(raw[i:]) {
				return raw[:i]
			}
			break
		}
	}
	return raw
}
