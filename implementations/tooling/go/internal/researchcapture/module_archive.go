package researchcapture

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/mod/module"
	"golang.org/x/mod/sumdb/dirhash"
	modzip "golang.org/x/mod/zip"
)

type verifiedModuleArchive struct {
	reader *zip.ReadCloser
	files  map[string]*zip.File
	prefix string
}

// A large module archive and its small compiled source closure have different
// limits. The standard Go ZIP rules bound the archive before checksum reads.
func (s evidenceStore) openModuleArchive(directory, name, version, expected string) (*verifiedModuleArchive, error) {
	escapedName, nameErr := module.EscapePath(name)
	escapedVersion, versionErr := module.EscapeVersion(version)
	if nameErr != nil || versionErr != nil {
		return nil, refusal("invalid Go module archive identity")
	}
	relative := path.Join("cache/download", escapedName, "@v", escapedVersion+".zip")
	info, err := s.repo.Lstat(relative)
	if os.IsNotExist(err) {
		return nil, s.verifyCachedModule(directory, name+"@"+version, expected)
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > modzip.MaxZipFile {
		return nil, refusal("Go module archive is unavailable or oversized")
	}
	if err = s.requireUnlinkedInput(relative); err != nil {
		return nil, err
	}
	filename := filepath.Join(s.root, filepath.FromSlash(relative))
	if _, err = modzip.CheckZip(module.Version{Path: name, Version: version}, filename); err != nil {
		return nil, refusal("Go module archive violates the standard module ZIP rules")
	}
	actual, err := dirhash.HashZip(filename, dirhash.Hash1)
	if err != nil || actual != expected {
		return nil, refusal("Go module archive differs from the approved Go checksum")
	}
	reader, err := zip.OpenReader(filename)
	if err != nil {
		return nil, err
	}
	result := &verifiedModuleArchive{reader: reader, files: map[string]*zip.File{}, prefix: name + "@" + version + "/"}
	for _, file := range reader.File {
		result.files[file.Name] = file
	}
	return result, nil
}
func (archive *verifiedModuleArchive) check(name string, data []byte) error {
	if archive == nil {
		return nil
	}
	file := archive.files[archive.prefix+name]
	// The admitted source bytes already passed the command's file and aggregate
	// limits. Read exactly that length from the authenticated archive entry.
	if file == nil || file.UncompressedSize64 != uint64(len(data)) || !strings.HasPrefix(file.Name, archive.prefix) {
		return refusal("Go source is absent from the authenticated module archive")
	}
	input, err := file.Open()
	if err != nil {
		return err
	}
	defer func() { _ = input.Close() }()
	original, err := io.ReadAll(io.LimitReader(input, int64(len(data))+1))
	if err != nil || !bytes.Equal(original, data) {
		return refusal("Go module source differs from its authenticated archive entry")
	}
	return nil
}
