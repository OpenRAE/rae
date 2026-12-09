package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"strings"
	"unicode/utf8"
)

// Single-file tool carrier limits.
const (
	maxMembers       = 1024
	maxPathDepth     = 16
	maxMemberBytes   = 256 * 1024 * 1024
	maxExpandedBytes = 512 * 1024 * 1024
)

// Want names one installed file and its locked size.
type Want struct {
	Path string
	Size int64
}

// Extract admits a single-file tool carrier completely, then returns the
// bytes of each wanted file, read with a one-byte overflow allowance. The
// caller verifies each returned file against its locked digest.
func Extract(format Format, data []byte, want []Want) (map[string][]byte, error) {
	switch format {
	case TarGz:
		return extractTarGz(data, want)
	case Zip:
		return extractZip(data, want)
	case Direct:
		if len(want) != 1 {
			return nil, ErrManifestMismatch
		}
		return map[string][]byte{want[0].Path: data}, nil
	case Deb:
		return nil, ErrUnsupportedFormat
	default:
		return nil, ErrUnsupportedFormat
	}
}

// memberSet tracks admitted member paths for duplicate and conflict checks.
type memberSet struct {
	seen  map[string]bool
	files map[string]bool
	total int64
}

func newMemberSet() *memberSet { return &memberSet{seen: map[string]bool{}, files: map[string]bool{}} }

func (s *memberSet) addSize(size int64) error {
	if size < 0 || size > maxMemberBytes {
		return ErrSizeLimit
	}
	s.total += size
	if s.total > maxExpandedBytes {
		return ErrSizeLimit
	}
	return nil
}

func (s *memberSet) admitTarPath(name string) error {
	if !portablePath(name, maxPathDepth) {
		return ErrUnsafeMember
	}
	if s.seen[name] {
		return ErrDuplicateMember
	}
	for _, parent := range parents(name) {
		if s.files[parent] {
			return ErrConflictingMember
		}
	}
	for existing := range s.seen {
		if strings.HasPrefix(existing, name+"/") {
			return ErrConflictingMember
		}
	}
	return nil
}

func tarName(header *tar.Header) (string, error) {
	if !utf8.ValidString(header.Name) {
		return "", ErrUnsafeArchive
	}
	if header.Typeflag == tar.TypeDir {
		return strings.TrimRight(header.Name, "/"), nil
	}
	return header.Name, nil
}

// regularType reports a regular member type, as Python's TarInfo.isfile does.
func regularType(header *tar.Header) bool {
	return header.Typeflag == tar.TypeReg || header.Typeflag == tar.TypeCont || header.Typeflag == tar.TypeGNUSparse
}

func sparse(header *tar.Header) bool {
	if header.Typeflag == tar.TypeGNUSparse {
		return true
	}
	for key := range header.PAXRecords {
		if strings.HasPrefix(key, "GNU.sparse.") {
			return true
		}
	}
	return false
}

// gitArchiveComment recognizes Git's leading metadata record for the source commit.
func gitArchiveComment(header *tar.Header) bool {
	comment := header.PAXRecords["comment"]
	if header.Name != "pax_global_header" || header.Size != 0 || len(header.PAXRecords) != 1 || len(comment) != 40 {
		return false
	}
	_, err := hex.DecodeString(comment)
	return err == nil
}

func extractTarGz(data []byte, want []Want) (map[string][]byte, error) {
	headers, err := admitSingleTar(data)
	if err != nil {
		return nil, err
	}
	for _, item := range want {
		if !headers[item.Path] {
			return nil, ErrManifestMismatch
		}
	}
	return readTarWanted(data, want)
}

// admitSingleTar admits every member of a single-file tar carrier and returns
// whether each admitted member is a regular file.
func admitSingleTar(data []byte) (map[string]bool, error) {
	headers := map[string]bool{}
	members := newMemberSet()
	err := walkTar(data, func(header *tar.Header, _ io.Reader) error {
		return members.admitSingleTarMember(header, headers)
	})
	if err != nil {
		return nil, err
	}
	return headers, nil
}

func (s *memberSet) admitSingleTarMember(header *tar.Header, headers map[string]bool) error {
	if header.Typeflag == tar.TypeXGlobalHeader {
		if len(s.seen) != 0 || !gitArchiveComment(header) {
			return ErrUnsafeMember
		}
		s.seen[header.Name] = true
		return nil
	}
	name, err := tarName(header)
	if err != nil {
		return err
	}
	if len(s.seen) >= maxMembers {
		return ErrMemberLimit
	}
	if err := s.admitTarPath(name); err != nil {
		return err
	}
	regular := regularType(header)
	if !regular && header.Typeflag != tar.TypeDir || sparse(header) {
		return ErrUnsafeMember
	}
	if err := s.addSize(header.Size); err != nil {
		return err
	}
	if regular {
		s.files[name] = true
	}
	s.seen[name] = true
	headers[name] = regular
	return nil
}

// readTarWanted reads each wanted regular member with a one-byte overflow
// allowance.
func readTarWanted(data []byte, want []Want) (map[string][]byte, error) {
	result := map[string][]byte{}
	wanted := map[string]int64{}
	for _, item := range want {
		wanted[item.Path] = item.Size
	}
	err := walkTar(data, func(header *tar.Header, content io.Reader) error {
		size, ok := wanted[header.Name]
		if !ok || !regularType(header) {
			return nil
		}
		payload, err := io.ReadAll(io.LimitReader(content, size+1))
		if err != nil {
			return ErrUnsafeArchive
		}
		result[header.Name] = payload
		return nil
	})
	return result, err
}

// walkTar visits every member of a gzip-compressed tar archive in order. A
// decoding failure is an unsafe archive.
func walkTar(data []byte, visit func(*tar.Header, io.Reader) error) error {
	decompressed, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return ErrUnsafeArchive
	}
	reader := tar.NewReader(decompressed)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return finishTar(decompressed)
		}
		if err != nil && !errors.Is(err, tar.ErrInsecurePath) {
			return ErrUnsafeArchive
		}
		if err := visit(header, reader); err != nil {
			return err
		}
	}
}

// finishTar validates the rest of the gzip stream after the last tar member.
func finishTar(decompressed io.Reader) error {
	if err := DrainTrailer(decompressed); err != nil {
		if errors.Is(err, ErrSizeLimit) {
			return err
		}
		return ErrUnsafeArchive
	}
	return nil
}

// admittedZipMember is one admitted ZIP member.
type admittedZipMember struct {
	file      *zip.File
	directory bool
	size      int64
}

func extractZip(data []byte, want []Want) (map[string][]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, ErrUnsafeArchive
	}
	if len(reader.File) > maxMembers {
		return nil, ErrMemberLimit
	}
	members, err := admitZipMembers(reader.File)
	if err != nil {
		return nil, err
	}
	if !zipParentsAreDirectories(members) {
		return nil, ErrUnsafeMember
	}
	return readZipWanted(members, want)
}

// admitZipMembers admits each ZIP member's path, kind, method and size.
func admitZipMembers(files []*zip.File) (map[string]admittedZipMember, error) {
	admitted := map[string]admittedZipMember{}
	members := newMemberSet()
	for _, file := range files {
		directory := strings.HasSuffix(file.Name, "/")
		name := strings.TrimSuffix(file.Name, "/")
		if !portablePath(name, maxPathDepth) {
			return nil, ErrUnsafeMember
		}
		if _, exists := admitted[name]; exists || !zipShapeSafe(file, directory) {
			return nil, ErrUnsafeMember
		}
		size, bounded := zipMemberSize(file)
		if !bounded || members.addSize(size) != nil {
			return nil, ErrSizeLimit
		}
		admitted[name] = admittedZipMember{file: file, directory: directory, size: size}
	}
	return admitted, nil
}

// zipShapeSafe reports an unencrypted stored or deflated member whose
// recorded kind, if any, matches its name.
func zipShapeSafe(file *zip.File, directory bool) bool {
	kind := fs.FileMode(file.ExternalAttrs>>16) & 0o170000
	expected := fs.FileMode(0o100000)
	if directory {
		expected = 0o040000
	}
	return file.Flags&1 == 0 && (file.Method == zip.Store || file.Method == zip.Deflate) && (kind == 0 || kind == expected)
}

// zipMemberSize returns the declared size of a member within the member
// limit.
func zipMemberSize(file *zip.File) (int64, bool) {
	if file.UncompressedSize64 > maxMemberBytes {
		return 0, false
	}
	return int64(file.UncompressedSize64), true
}

// zipParentsAreDirectories reports whether no admitted member is below a
// regular member.
func zipParentsAreDirectories(members map[string]admittedZipMember) bool {
	for name := range members {
		for _, parent := range parents(name) {
			if member, exists := members[parent]; exists && !member.directory {
				return false
			}
		}
	}
	return true
}

// readZipWanted reads each wanted regular member with a one-byte overflow
// allowance.
func readZipWanted(members map[string]admittedZipMember, want []Want) (map[string][]byte, error) {
	result := map[string][]byte{}
	for _, item := range want {
		member, exists := members[item.Path]
		if !exists || member.directory || member.size != item.Size {
			return nil, ErrManifestMismatch
		}
		content, err := member.file.Open()
		if err != nil {
			return nil, ErrUnsafeArchive
		}
		payload, err := io.ReadAll(io.LimitReader(content, item.Size+1))
		closeErr := content.Close()
		if err != nil || closeErr != nil {
			return nil, ErrUnsafeArchive
		}
		result[item.Path] = payload
	}
	return result, nil
}
