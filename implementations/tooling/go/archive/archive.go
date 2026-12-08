// Package archive admits untrusted tool archives under fixed limits.
//
// It owns what a carrier may contain: portable member paths, member kinds,
// counts, bytes and confined relative links. It returns admitted bytes or
// streams admitted entries to a caller's sink. It never chooses a destination,
// trusts an archive's permission bits for anything but the executable flag, or
// follows a link while it writes.
package archive

import (
	"strings"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

// Format names an archive carrier.
type Format string

const (
	// TarGz is a gzip-compressed tar archive.
	TarGz Format = "tar.gz"
	// Zip is a ZIP archive.
	Zip Format = "zip"
	// Direct is a single file that is its own installed content.
	Direct Format = "direct"
	// Deb is a Debian binary package; only its filesystem tar is admitted.
	Deb Format = "deb"
)

// Error is an installation refusal. Its text names a stable reason code.
type Error string

func (e Error) Error() string { return "tool-installation: " + string(e) }

// Category reports that an installation refusal is an operational fault.
func (Error) Category() fault.Category { return fault.Operational }

// Stable reason codes.
const (
	ErrUnsafeMember      Error = "unsafe-archive-member"
	ErrUnsafeArchive     Error = "unsafe-archive"
	ErrDuplicateMember   Error = "duplicate-archive-member"
	ErrConflictingMember Error = "conflicting-archive-member"
	ErrMemberLimit       Error = "archive-member-limit"
	ErrSizeLimit         Error = "archive-size-limit"
	ErrDecoderFailed     Error = "archive-decoder-failed"
	ErrUnsupportedFormat Error = "unsupported-archive-format"
	ErrManifestMismatch  Error = "installed-manifest-mismatch"
	ErrTreeIntegrity     Error = "tree-integrity-failure"
)

// maxMemberPathBytes bounds every member path of every carrier.
const maxMemberPathBytes = 1024

// portablePath reports whether a member path is a normalized, portable,
// relative path within the byte and depth limits. "." is refused.
func portablePath(value string, maxDepth int) bool {
	if value == "" || strings.HasPrefix(value, "/") || strings.ContainsAny(value, "\\\x00") || len(value) > maxMemberPathBytes ||
		!utf8.ValidString(value) || drivePrefix(value) {
		return false
	}
	parts := strings.Split(value, "/")
	if len(parts) > maxDepth {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func drivePrefix(value string) bool {
	return len(value) >= 2 && value[1] == ':' && (value[0] >= 'A' && value[0] <= 'Z' || value[0] >= 'a' && value[0] <= 'z')
}

// parents returns the parent directories of a portable path, outermost first.
func parents(value string) []string {
	result := []string{}
	for index := strings.Index(value, "/"); index >= 0; {
		result = append(result, value[:index])
		next := strings.Index(value[index+1:], "/")
		if next < 0 {
			break
		}
		index += next + 1
	}
	return result
}
