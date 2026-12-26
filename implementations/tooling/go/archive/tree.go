package archive

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Complete-tree limits.
const (
	maxTreeMembers   = 262_144
	maxTreeBytes     = 16 * 1024 * 1024 * 1024
	maxTreePathDepth = 64
	maxTargetBytes   = 1024
	maxTrailerBytes  = 1024 * 1024
	copyChunk        = 1024 * 1024
)

// Kind names a tree entry kind.
type Kind string

const (
	// Directory is a directory entry.
	Directory Kind = "directory"
	// Regular is a regular file entry.
	Regular Kind = "file"
	// Symlink is a confined relative symbolic link.
	Symlink Kind = "symlink"
)

// Entry is one canonical installed-tree entry.
type Entry struct {
	Kind       Kind
	Path       string
	Target     string
	SHA256     string
	Size       int64
	Executable bool
}

// Limits bounds a tree. With Exact set, the admitted tree must have exactly
// these counts and bytes.
type Limits struct {
	Files       int64
	Directories int64
	Symlinks    int64
	Bytes       int64
	Exact       bool
}

// Ceiling is the implementation-owned tree ceiling.
var Ceiling = Limits{Files: maxTreeMembers, Directories: maxTreeMembers, Symlinks: maxTreeMembers, Bytes: maxTreeBytes} //nolint:gochecknoglobals // Immutable implementation-owned limits.

// Sink receives admitted entries. File returns the SHA-256 of the exact bytes
// it wrote. Links are delivered only after the complete tree is admitted and
// every link is confined.
type Sink interface {
	Directory(name string) error
	File(name string, content io.Reader, size int64) (string, error)
	Symlink(name, target string) error
}

type admission struct {
	limits   Limits
	sink     Sink
	kinds    map[string]Kind
	entries  map[string]Entry
	explicit map[string]bool
	counts   map[Kind]int64
	bytes    int64
}

// Tree admits one streamed tree archive completely. A nil sink only describes
// the tree.
func Tree(ctx context.Context, format Format, source io.Reader, limits Limits, sink Sink) ([]Entry, error) {
	if format != TarGz && format != Deb {
		return nil, ErrUnsupportedFormat
	}
	a := &admission{limits: limits, sink: sink, kinds: map[string]Kind{}, entries: map[string]Entry{}, explicit: map[string]bool{}, counts: map[Kind]int64{}}
	var err error
	if format == Deb {
		err = a.admitDebian(ctx, source)
	} else {
		err = a.admitTarGz(ctx, source)
	}
	if err != nil {
		return nil, classify(err)
	}
	return a.finish()
}

// classify keeps storage exhaustion visible and maps every other decoding
// failure to an unsafe archive.
func classify(err error) error {
	if _, refusal := errors.AsType[Error](err); refusal {
		return err
	}
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return ErrUnsafeArchive
}

func (a *admission) admitTarGz(ctx context.Context, source io.Reader) error {
	decompressed, err := gzip.NewReader(source)
	if err != nil {
		return err
	}
	if err := a.admitTar(ctx, tar.NewReader(decompressed), false); err != nil {
		return err
	}
	return DrainTrailer(decompressed)
}

// DrainTrailer reads a decompressed stream to its end within a bound, after
// the last tar member, so the gzip checksum and length are validated.
func DrainTrailer(stream io.Reader) error {
	count, err := io.Copy(io.Discard, io.LimitReader(stream, maxTrailerBytes+1))
	if err != nil {
		return err
	}
	if count > maxTrailerBytes {
		return ErrSizeLimit
	}
	return nil
}

func (a *admission) admitTar(ctx context.Context, reader *tar.Reader, debian bool) error {
	rootSeen := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil && !errors.Is(err, tar.ErrInsecurePath) {
			return err
		}
		if admitErr := a.admitHeader(header, reader, debian, &rootSeen); admitErr != nil {
			return admitErr
		}
	}
}

// admitHeader admits one tar member. In a Debian filesystem archive it skips
// the first root directory and strips the ./ prefix.
func (a *admission) admitHeader(header *tar.Header, content io.Reader, debian bool, rootSeen *bool) error {
	name, err := tarName(header)
	if err != nil {
		return err
	}
	if debian {
		// dpkg's filesystem archive includes the root and a ./ prefix.
		if name == "." && header.Typeflag == tar.TypeDir && !*rootSeen {
			*rootSeen = true
			return nil
		}
		name = strings.TrimPrefix(name, "./")
	}
	return a.admit(name, header, content)
}

func (a *admission) record(entry Entry) error {
	a.counts[entry.Kind]++
	total := a.counts[Directory] + a.counts[Regular] + a.counts[Symlink]
	if a.counts[entry.Kind] > a.limit(entry.Kind) || total > maxTreeMembers {
		return ErrMemberLimit
	}
	a.kinds[entry.Path] = entry.Kind
	a.entries[entry.Path] = entry
	return nil
}

func (a *admission) limit(kind Kind) int64 {
	if kind == Regular {
		return a.limits.Files
	}
	if kind == Directory {
		return a.limits.Directories
	}
	return a.limits.Symlinks
}

func (a *admission) ensureParents(name string) error {
	for _, parent := range parents(name) {
		kind, exists := a.kinds[parent]
		if !exists {
			if err := a.record(Entry{Kind: Directory, Path: parent}); err != nil {
				return err
			}
			if a.sink != nil {
				if err := a.sink.Directory(parent); err != nil {
					return err
				}
			}
			continue
		}
		if kind != Directory {
			return ErrConflictingMember
		}
	}
	return nil
}

func (a *admission) admit(name string, header *tar.Header, content io.Reader) error {
	if !portablePath(name, maxTreePathDepth) || !filepath.IsLocal(name) {
		return ErrUnsafeMember
	}
	if err := a.ensureParents(name); err != nil {
		return err
	}
	if header.Typeflag == tar.TypeDir {
		return a.directory(name)
	}
	if _, exists := a.kinds[name]; exists {
		return ErrDuplicateMember
	}
	if regularType(header) && !sparse(header) {
		return a.file(name, header, content)
	}
	if header.Typeflag == tar.TypeSymlink {
		if !targetShapeSafe(header.Linkname) {
			return ErrUnsafeMember
		}
		return a.record(Entry{Kind: Symlink, Path: name, Target: header.Linkname})
	}
	return ErrUnsafeMember
}

func (a *admission) directory(name string) error {
	kind, exists := a.kinds[name]
	if exists && (kind != Directory || a.explicit[name]) {
		return ErrDuplicateMember
	}
	a.explicit[name] = true
	if exists {
		return nil
	}
	if err := a.record(Entry{Kind: Directory, Path: name}); err != nil {
		return err
	}
	if a.sink != nil {
		return a.sink.Directory(name)
	}
	return nil
}

func (a *admission) file(name string, header *tar.Header, content io.Reader) error {
	a.bytes += header.Size
	if header.Size < 0 || a.bytes > a.limits.Bytes {
		return ErrSizeLimit
	}
	var digest string
	var err error
	if a.sink != nil {
		digest, err = a.sink.File(name, content, header.Size)
	} else {
		digest, err = CopyExact(io.Discard, content, header.Size)
	}
	if err != nil {
		return err
	}
	return a.record(Entry{Kind: Regular, Path: name, SHA256: digest, Size: header.Size, Executable: header.Mode&0o100 != 0})
}

// CopyExact writes exactly size bytes from source to destination and returns
// their SHA-256. More or fewer bytes are a manifest mismatch.
func CopyExact(destination io.Writer, source io.Reader, size int64) (string, error) {
	digest := sha256.New()
	written, err := io.CopyBuffer(io.MultiWriter(destination, digest), io.LimitReader(source, size+1), make([]byte, copyChunk))
	if err != nil {
		return "", err
	}
	if written != size {
		return "", ErrManifestMismatch
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func targetShapeSafe(target string) bool {
	return target != "" && !strings.ContainsAny(target, "\x00\\") && !strings.HasPrefix(target, "/") &&
		utf8.ValidString(target) && len(target) <= maxTargetBytes
}

// confined reports whether kernel resolution of a link target cannot leave
// the tree. Each existing component on the way must be a real directory; a
// missing component stops resolution inside the tree.
func confined(link, target string, kinds map[string]Kind) bool {
	directory := path.Dir(link)
	if !targetShapeSafe(target) || relative(directory, path.Join(directory, target)) != target {
		return false
	}
	parts := []string{}
	if directory != "." {
		parts = strings.Split(directory, "/")
	}
	return resolvesInside(parts, strings.Split(target, "/"), kinds)
}

// resolvesInside walks target components from the link directory parts and
// reports whether resolution stays inside the tree.
func resolvesInside(parts, components []string, kinds map[string]Kind) bool {
	for index, component := range components {
		switch {
		case component == "" || component == "." || component == ".." && len(parts) == 0:
			return false
		case component == "..":
			parts = parts[:len(parts)-1]
		default:
			parts = append(parts, component)
			kind, exists := kinds[strings.Join(parts, "/")]
			if !exists {
				return true
			}
			if kind == Symlink || index < len(components)-1 && kind != Directory {
				return false
			}
		}
	}
	return true
}

// relative returns target relative to base, as posixpath.relpath does for
// two normalized relative paths.
func relative(base, target string) string {
	split := func(value string) []string {
		if value == "." {
			return nil
		}
		return strings.Split(value, "/")
	}
	from, to := split(base), split(target)
	common := 0
	for common < len(from) && common < len(to) && from[common] == to[common] {
		common++
	}
	parts := slices.Repeat([]string{".."}, len(from)-common)
	parts = append(parts, to[common:]...)
	if len(parts) == 0 {
		return "."
	}
	return strings.Join(parts, "/")
}

func (a *admission) finish() ([]Entry, error) {
	names := make([]string, 0, len(a.entries))
	for name, entry := range a.entries {
		if entry.Kind == Symlink && !confined(entry.Path, entry.Target, a.kinds) {
			return nil, ErrUnsafeMember
		}
		names = append(names, name)
	}
	if a.limits.Exact && (a.counts[Regular] != a.limits.Files || a.counts[Directory] != a.limits.Directories ||
		a.counts[Symlink] != a.limits.Symlinks || a.bytes != a.limits.Bytes) {
		return nil, ErrManifestMismatch
	}
	slices.Sort(names)
	entries := make([]Entry, len(names))
	for i, name := range names {
		entries[i] = a.entries[name]
	}
	if err := a.deliverLinks(entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// deliverLinks gives every admitted link to the sink after the complete tree
// is admitted.
func (a *admission) deliverLinks(entries []Entry) error {
	if a.sink == nil {
		return nil
	}
	for _, entry := range entries {
		if entry.Kind != Symlink {
			continue
		}
		if err := a.sink.Symlink(entry.Path, entry.Target); err != nil {
			return classify(err)
		}
	}
	return nil
}
