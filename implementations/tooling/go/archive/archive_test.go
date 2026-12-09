package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

type member struct {
	name     string
	typeflag byte
	body     string
	mode     int64
	link     string
	size     int64
	pax      map[string]string
}

func (m member) header() *tar.Header {
	header := &tar.Header{Name: m.name, Typeflag: m.typeflag, Mode: m.mode, Linkname: m.link, PAXRecords: m.pax}
	if m.typeflag == tar.TypeXGlobalHeader {
		header.Mode = 0
	} else if header.Mode == 0 {
		header.Mode = 0o644
	}
	if m.typeflag == tar.TypeReg {
		header.Size = m.size
		if header.Size == 0 {
			header.Size = int64(len(m.body))
		}
	}
	return header
}

func tarBytes(t *testing.T, members []member) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := tar.NewWriter(&buffer)
	for _, m := range members {
		if err := writer.WriteHeader(m.header()); err != nil {
			t.Fatal(err)
		}
		if m.typeflag == tar.TypeReg {
			if _, err := writer.Write([]byte(m.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func gzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func tarGz(t *testing.T, members ...member) []byte {
	t.Helper()
	return gzipBytes(t, tarBytes(t, members))
}

func file(name, body string) member { return member{name: name, typeflag: tar.TypeReg, body: body} }

func TestPortablePathRefusesUnsafeNames(t *testing.T) {
	for _, name := range []string{"", ".", "./x", "x/.", "../x", "bin/../../x", "/abs", "a//b", "a/", `a\b`, "C:x", "a\x00b",
		strings.Repeat("a", 1025), strings.Repeat("a/", 16) + "a", "\xff"} {
		if portablePath(name, maxPathDepth) {
			t.Errorf("portablePath(%q) = true, want false", name)
		}
	}
	for _, name := range []string{"bin/tool", strings.Repeat("a/", 15) + "a", "é"} {
		if !portablePath(name, maxPathDepth) {
			t.Errorf("portablePath(%q) = false, want true", name)
		}
	}
}

func TestExtractTarGzReturnsOnlyWantedFiles(t *testing.T) {
	data := tarGz(t, member{name: "bin/", typeflag: tar.TypeDir}, file("bin/tool", "tool"), file("README", "doc"))
	got, err := Extract(TarGz, data, []Want{{Path: "bin/tool", Size: 4}})
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(map[string][]byte{"bin/tool": []byte("tool")}, got); diff != "" {
		t.Errorf("Extract() (-want +got):\n%s", diff)
	}
}

func TestExtractTarGzRefusals(t *testing.T) {
	tests := map[string]struct {
		members []member
		want    Error
	}{
		"traversal":         {[]member{file("../escape", "x")}, ErrUnsafeMember},
		"absolute":          {[]member{file("/abs", "x")}, ErrUnsafeMember},
		"nested traversal":  {[]member{file("bin/../../x", "x")}, ErrUnsafeMember},
		"dot":               {[]member{{name: ".", typeflag: tar.TypeDir}}, ErrUnsafeMember},
		"dot slash":         {[]member{file("./tool", "x")}, ErrUnsafeMember},
		"symlink":           {[]member{{name: "tool", typeflag: tar.TypeSymlink, link: "x"}}, ErrUnsafeMember},
		"hardlink":          {[]member{file("a", "x"), {name: "tool", typeflag: tar.TypeLink, link: "a"}}, ErrUnsafeMember},
		"char device":       {[]member{{name: "tool", typeflag: tar.TypeChar}}, ErrUnsafeMember},
		"fifo":              {[]member{{name: "tool", typeflag: tar.TypeFifo}}, ErrUnsafeMember},
		"duplicate":         {[]member{file("tool", "a"), file("tool", "b")}, ErrDuplicateMember},
		"late parent":       {[]member{file("bin/tool", "a"), file("bin", "b")}, ErrConflictingMember},
		"file as parent":    {[]member{file("bin", "b"), file("bin/tool", "a")}, ErrConflictingMember},
		"directory as file": {[]member{file("bin/tool", "a"), {name: "bin/", typeflag: tar.TypeDir}}, ErrConflictingMember},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Extract(TarGz, tarGz(t, tc.members...), []Want{{Path: "tool", Size: 1}})
			if !errors.Is(err, tc.want) {
				t.Errorf("Extract() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestExtractTarGzGitArchiveComment(t *testing.T) {
	comment := member{name: "pax_global_header", typeflag: tar.TypeXGlobalHeader,
		pax: map[string]string{"comment": strings.Repeat("a", 40)}}
	tool := file("tool", "x")
	want := []Want{{Path: "tool", Size: 1}}
	got, err := Extract(TarGz, tarGz(t, comment, tool), want)
	if err != nil || string(got["tool"]) != "x" {
		t.Fatalf("extract Git archive: files %v, error %v", got, err)
	}
	modified := comment
	modified.pax = map[string]string{"comment": comment.pax["comment"], "path": "different"}
	for name, members := range map[string][]member{
		"metadata changes path": {modified, tool},
		"duplicate comment":     {comment, comment, tool},
		"late comment":          {tool, comment},
		"unsafe file":           {comment, file("../tool", "x")},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Extract(TarGz, tarGz(t, members...), want); !errors.Is(err, ErrUnsafeMember) {
				t.Fatalf("extract Git archive: got %v, want %v", err, ErrUnsafeMember)
			}
		})
	}
}

// gnuSparse returns a gzip tar archive that GNU tar writes for a sparse file.
func gnuSparse(t *testing.T, format string) []byte {
	t.Helper()
	dir := t.TempDir()
	sparseFile, err := os.Create(filepath.Join(dir, "tool")) // #nosec G304 -- A fixture in this test's private temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	if _, writeErr := sparseFile.WriteAt([]byte("x"), 1<<20); writeErr != nil {
		t.Fatal(writeErr)
	}
	if closeErr := sparseFile.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	output := filepath.Join(dir, "sparse.tar.gz")
	command := osexec.CommandContext(t.Context(), "tar", "--format="+format, "--sparse", "-czf", output, "-C", dir, "tool") // #nosec G204 -- Fixed tool; the format is one of the test's fixed values and the paths are private temporary files.
	if runErr := command.Run(); runErr != nil {
		t.Skipf("GNU tar cannot write a sparse fixture: %v", runErr)
	}
	data, err := os.ReadFile(output) // #nosec G304 -- A fixture in this test's private temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSparseMembersAreRefused(t *testing.T) {
	for _, format := range []string{"gnu", "posix"} {
		data := gnuSparse(t, format)
		if _, err := Extract(TarGz, data, []Want{{Path: "tool", Size: 1<<20 + 1}}); !errors.Is(err, ErrUnsafeMember) {
			t.Errorf("Extract(%s sparse) error = %v", format, err)
		}
		if _, err := Tree(context.Background(), TarGz, bytes.NewReader(data), Ceiling, nil); !errors.Is(err, ErrUnsafeMember) {
			t.Errorf("Tree(%s sparse) error = %v", format, err)
		}
	}
}

func TestExtractTarGzLimits(t *testing.T) {
	members := []member{}
	for i := range maxMembers + 1 {
		members = append(members, file("f"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+"-"+hex.EncodeToString([]byte{byte(i), byte(i >> 8)}), ""))
	}
	if _, err := Extract(TarGz, tarGz(t, members...), nil); !errors.Is(err, ErrMemberLimit) {
		t.Errorf("member limit error = %v", err)
	}
	set := newMemberSet()
	if err := set.addSize(maxMemberBytes + 1); !errors.Is(err, ErrSizeLimit) {
		t.Errorf("member size error = %v", err)
	}
	set = newMemberSet()
	for range 2 {
		_ = set.addSize(maxMemberBytes)
	}
	if err := set.addSize(1); !errors.Is(err, ErrSizeLimit) {
		t.Errorf("expanded size error = %v", err)
	}
	if err := set.addSize(-1); !errors.Is(err, ErrSizeLimit) {
		t.Errorf("negative size error = %v", err)
	}
}

func TestExtractMissingOrCorrupt(t *testing.T) {
	data := tarGz(t, file("tool", "x"))
	if _, err := Extract(TarGz, data, []Want{{Path: "other", Size: 1}}); !errors.Is(err, ErrManifestMismatch) {
		t.Errorf("missing member error = %v", err)
	}
	if _, err := Extract(TarGz, []byte("not gzip"), nil); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("corrupt archive error = %v", err)
	}
	if _, err := Extract(TarGz, gzipBytes(t, tarBytes(t, []member{file("tool", strings.Repeat("x", 2000))})[:1000]), nil); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("truncated archive error = %v", err)
	}
	if _, err := Extract(TarGz, gzipBytes(t, []byte{0xff, 0xfe}), nil); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("short archive error = %v", err)
	}
	if _, err := Extract(Format("rar"), data, nil); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("format error = %v", err)
	}
	if _, err := Extract(Direct, data, nil); !errors.Is(err, ErrManifestMismatch) {
		t.Errorf("direct carrier error = %v", err)
	}
	got, err := Extract(Direct, data, []Want{{Path: "tool", Size: int64(len(data))}})
	if err != nil || !bytes.Equal(got["tool"], data) {
		t.Errorf("Extract(direct) = %v, %v", got, err)
	}
	nonUTF8 := tarGz(t, file("t\xffool", "x"))
	if _, err := Extract(TarGz, nonUTF8, nil); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("non-UTF-8 name error = %v", err)
	}
}

type zipMember struct {
	name   string
	body   string
	method uint16
	flags  uint16
	mode   os.FileMode
}

func zipBytes(t *testing.T, members ...zipMember) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, m := range members {
		header := &zip.FileHeader{Name: m.name, Method: m.method, Flags: m.flags}
		if m.mode != 0 {
			header.SetMode(m.mode)
		}
		target, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := target.Write([]byte(m.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestExtractZip(t *testing.T) {
	data := zipBytes(t, zipMember{name: "bin/", method: zip.Store}, zipMember{name: "bin/z3", body: "z3", method: zip.Deflate})
	got, err := Extract(Zip, data, []Want{{Path: "bin/z3", Size: 2}})
	if err != nil || string(got["bin/z3"]) != "z3" {
		t.Fatalf("Extract(zip) = %v, %v", got, err)
	}
	tests := map[string]struct {
		data []byte
		want Error
	}{
		"traversal":      {zipBytes(t, zipMember{name: "../z3", body: "z3"}), ErrUnsafeMember},
		"encrypted":      {zipBytes(t, zipMember{name: "bin/z3", body: "z3", flags: 1}), ErrUnsafeMember},
		"duplicate":      {zipBytes(t, zipMember{name: "bin/z3", body: "z3"}, zipMember{name: "bin/z3", body: "z3"}), ErrUnsafeMember},
		"symlink mode":   {zipBytes(t, zipMember{name: "bin/z3", body: "z3", mode: os.ModeSymlink | 0o777}), ErrUnsafeMember},
		"file parent":    {zipBytes(t, zipMember{name: "bin", body: "x"}, zipMember{name: "bin/z3", body: "z3"}), ErrUnsafeMember},
		"size mismatch":  {zipBytes(t, zipMember{name: "bin/z3", body: "z33"}), ErrManifestMismatch},
		"directory want": {zipBytes(t, zipMember{name: "bin/z3/", body: ""}), ErrManifestMismatch},
		"not zip":        {[]byte("not zip"), ErrUnsafeArchive},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Extract(Zip, tc.data, []Want{{Path: "bin/z3", Size: 2}}); !errors.Is(err, tc.want) {
				t.Errorf("Extract() error = %v, want %v", err, tc.want)
			}
		})
	}
}

// memorySink records admitted entries for tree tests.
type memorySink struct {
	directories, links []string
	files              map[string]string
}

func (s *memorySink) Directory(name string) error {
	s.directories = append(s.directories, name)
	return nil
}

func (s *memorySink) File(name string, content io.Reader, size int64) (string, error) {
	var buffer bytes.Buffer
	digest, err := CopyExact(&buffer, content, size)
	if s.files == nil {
		s.files = map[string]string{}
	}
	s.files[name] = buffer.String()
	return digest, err
}

func (s *memorySink) Symlink(name, target string) error {
	s.links = append(s.links, name+"->"+target)
	return nil
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func TestTreeAdmitsAConfinedTree(t *testing.T) {
	data := tarGz(t, member{name: "isabelle/bin/", typeflag: tar.TypeDir}, member{name: "isabelle/bin/tool", typeflag: tar.TypeReg, body: "run", mode: 0o755},
		member{name: "isabelle/link", typeflag: tar.TypeSymlink, link: "bin/tool"}, member{name: "isabelle/dangling", typeflag: tar.TypeSymlink, link: "missing/file"})
	sink := &memorySink{}
	entries, err := Tree(context.Background(), TarGz, bytes.NewReader(data), Ceiling, sink)
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{Kind: Directory, Path: "isabelle"},
		{Kind: Directory, Path: "isabelle/bin"},
		{Kind: Regular, Path: "isabelle/bin/tool", SHA256: digest("run"), Size: 3, Executable: true},
		{Kind: Symlink, Path: "isabelle/dangling", Target: "missing/file"},
		{Kind: Symlink, Path: "isabelle/link", Target: "bin/tool"},
	}
	if diff := cmp.Diff(want, entries); diff != "" {
		t.Errorf("Tree() (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"isabelle/dangling->missing/file", "isabelle/link->bin/tool"}, sink.links); diff != "" {
		t.Errorf("links (-want +got):\n%s", diff)
	}
	descriptor, err := Describe(entries, TarGz)
	if err != nil {
		t.Fatal(err)
	}
	limits := Limits{Files: descriptor.Files, Directories: descriptor.Directories, Symlinks: descriptor.Symlinks, Bytes: descriptor.Bytes, Exact: true}
	if _, err := Tree(context.Background(), TarGz, bytes.NewReader(data), limits, nil); err != nil {
		t.Errorf("exact admission error = %v", err)
	}
	limits.Bytes++
	if _, err := Tree(context.Background(), TarGz, bytes.NewReader(data), limits, nil); !errors.Is(err, ErrManifestMismatch) {
		t.Errorf("exact shortfall error = %v", err)
	}
}

func TestTreeRefusals(t *testing.T) {
	tests := map[string]struct {
		members []member
		want    Error
	}{
		"escaping link":      {[]member{{name: "a/l", typeflag: tar.TypeSymlink, link: "../../x"}}, ErrUnsafeMember},
		"absolute link":      {[]member{{name: "l", typeflag: tar.TypeSymlink, link: "/etc/passwd"}}, ErrUnsafeMember},
		"noncanonical link":  {[]member{{name: "l", typeflag: tar.TypeSymlink, link: "./x"}}, ErrUnsafeMember},
		"link chain":         {[]member{{name: "a", typeflag: tar.TypeSymlink, link: "b"}, {name: "b", typeflag: tar.TypeSymlink, link: "c"}}, ErrUnsafeMember},
		"link through file":  {[]member{file("f", "x"), {name: "l", typeflag: tar.TypeSymlink, link: "f/x"}}, ErrUnsafeMember},
		"empty link":         {[]member{{name: "l", typeflag: tar.TypeSymlink, link: ""}}, ErrUnsafeMember},
		"hardlink":           {[]member{file("f", "x"), {name: "l", typeflag: tar.TypeLink, link: "f"}}, ErrUnsafeMember},
		"fifo":               {[]member{{name: "p", typeflag: tar.TypeFifo}}, ErrUnsafeMember},
		"duplicate dir":      {[]member{{name: "d/", typeflag: tar.TypeDir}, {name: "d/", typeflag: tar.TypeDir}}, ErrDuplicateMember},
		"dir over file":      {[]member{file("d", "x"), {name: "d/", typeflag: tar.TypeDir}}, ErrDuplicateMember},
		"file over implicit": {[]member{file("d/x", "x"), file("d", "y")}, ErrDuplicateMember},
		"parent is file":     {[]member{file("d", "x"), file("d/x", "y")}, ErrConflictingMember},
		"dot":                {[]member{{name: ".", typeflag: tar.TypeDir}}, ErrUnsafeMember},
		"dot slash":          {[]member{file("./x", "y")}, ErrUnsafeMember},
		"traversal":          {[]member{file("../x", "y")}, ErrUnsafeMember},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Tree(context.Background(), TarGz, bytes.NewReader(tarGz(t, tc.members...)), Ceiling, nil)
			if !errors.Is(err, tc.want) {
				t.Errorf("Tree() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestTreeLimitsAndTrailer(t *testing.T) {
	data := tarGz(t, file("a", "x"), file("b", "y"))
	if _, err := Tree(context.Background(), TarGz, bytes.NewReader(data), Limits{Files: 1, Directories: 1, Symlinks: 1, Bytes: 10}, nil); !errors.Is(err, ErrMemberLimit) {
		t.Errorf("member limit error = %v", err)
	}
	if _, err := Tree(context.Background(), TarGz, bytes.NewReader(data), Limits{Files: 9, Directories: 9, Symlinks: 9, Bytes: 1}, nil); !errors.Is(err, ErrSizeLimit) {
		t.Errorf("size limit error = %v", err)
	}
	padded := append(tarBytes(t, []member{file("a", "x")}), make([]byte, maxTrailerBytes+1)...)
	if _, err := Tree(context.Background(), TarGz, bytes.NewReader(gzipBytes(t, padded)), Ceiling, nil); !errors.Is(err, ErrSizeLimit) {
		t.Errorf("trailer limit error = %v", err)
	}
	corrupt := tarGz(t, file("a", "x"))
	corrupt[len(corrupt)-5] ^= 0xff
	if _, err := Tree(context.Background(), TarGz, bytes.NewReader(corrupt), Ceiling, nil); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("checksum error = %v", err)
	}
	if _, err := Tree(context.Background(), Zip, bytes.NewReader(data), Ceiling, nil); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("format error = %v", err)
	}
}

func TestManifestMatchesTheReferenceEncoding(t *testing.T) {
	entries := []Entry{
		{Kind: Regular, Path: "b/é x", SHA256: strings.Repeat("a", 64), Size: 3, Executable: true},
		{Kind: Directory, Path: "b"},
		{Kind: Symlink, Path: "b/l", Target: "é x"},
		{Kind: Regular, Path: `a"q`, SHA256: strings.Repeat("b", 64)},
	}
	// Recorded from Python's manifest_bytes and tree_descriptor.
	want := `{"entries":[{"executable":false,"kind":"file","path":"a\"q","sha256":"` + strings.Repeat("b", 64) +
		`","size":0},{"kind":"directory","path":"b"},{"kind":"symlink","path":"b/l","target":"\u00e9 x"},{"executable":true,"kind":"file","path":"b/\u00e9 x","sha256":"` +
		strings.Repeat("a", 64) + `","size":3}],"format":"deb","schema":"raes-installed-tree/v1"}`
	got, err := ManifestBytes(entries, Deb)
	if err != nil || string(got) != want {
		t.Fatalf("ManifestBytes() = %s, %v", got, err)
	}
	descriptor, err := Describe(entries, Deb)
	wantDescriptor := Descriptor{Format: Deb, ManifestSHA256: "45a0add550546a06085efa2dee425c6ece7e900499f23b3d56dd6c38df093e7b", Files: 2, Directories: 1, Symlinks: 1, Bytes: 3}
	if err != nil || descriptor != wantDescriptor {
		t.Fatalf("Describe() = %+v, %v", descriptor, err)
	}
	parsed, err := ParseManifest(got, descriptor)
	if err != nil || len(parsed) != 4 || parsed["b/l"].Target != "é x" {
		t.Fatalf("ParseManifest() = %v, %v", parsed, err)
	}
	if _, err := ManifestBytes(entries, Zip); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("zip manifest error = %v", err)
	}
}

func TestParseManifestRefusesNonCanonicalForms(t *testing.T) {
	entries := []Entry{{Kind: Directory, Path: "d"}, {Kind: Regular, Path: "d/f", SHA256: strings.Repeat("a", 64), Size: 1}}
	data, err := ManifestBytes(entries, TarGz)
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := Describe(entries, TarGz)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for name, candidate := range map[string]string{
		"whitespace":    strings.Replace(text, ",", ", ", 1),
		"format list":   strings.Replace(text, `"format":"tar.gz"`, `"format":["tar.gz"]`, 1),
		"float size":    strings.Replace(text, `"size":1`, `"size":1.0`, 1),
		"null flag":     strings.Replace(text, `"executable":false`, `"executable":null`, 1),
		"extra field":   strings.Replace(text, `"kind":"directory",`, `"kind":"directory","x":1,`, 1),
		"duplicate key": strings.Replace(text, `"schema"`, `"schema":"x","schema"`, 1),
		"orphan":        strings.Replace(text, `{"kind":"directory","path":"d"},`, ``, 1),
		"not json":      "{",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseManifest([]byte(candidate), descriptor); !errors.Is(err, ErrTreeIntegrity) {
				t.Errorf("ParseManifest() error = %v", err)
			}
		})
	}
	other := descriptor
	other.Format = Deb
	if _, err := ParseManifest(data, other); !errors.Is(err, ErrTreeIntegrity) {
		t.Errorf("format-bound manifest error = %v", err)
	}
}

func TestDebianTreeUsesTheMaintainedDecoder(t *testing.T) {
	if _, err := os.Stat(dpkgDebExecutable); err != nil {
		t.Skip("dpkg-deb is not available")
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(filepath.Join(root, "usr/bin"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "DEBIAN"), 0o755); err != nil { // #nosec G301 -- dpkg-deb requires 0755 to 0775 on the control directory.
		t.Fatal(err)
	}
	control := "Package: raes-test\nVersion: 1.0\nArchitecture: all\nMaintainer: test <test@example.invalid>\nDescription: test\n"
	if err := os.WriteFile(filepath.Join(root, "DEBIAN/control"), []byte(control), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "usr/bin/tool"), []byte("tool"), 0o700); err != nil { // #nosec G306 -- The packaged tool fixture must be executable; only the owner has access.
		t.Fatal(err)
	}
	if err := os.Symlink("tool", filepath.Join(root, "usr/bin/alias")); err != nil {
		t.Fatal(err)
	}
	deb := filepath.Join(dir, "pkg.deb")
	build := osexec.CommandContext(t.Context(), "/usr/bin/dpkg-deb", "--root-owner-group", "--build", root, deb).Run() // #nosec G204 -- Fixed qualified executable; the paths are private temporary files.
	if build != nil {
		t.Skipf("dpkg-deb cannot build a fixture: %v", build)
	}
	data, err := os.ReadFile(deb) // #nosec G304 -- A fixture in this test's private temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	entries, err := Tree(context.Background(), Deb, bytes.NewReader(data), Ceiling, nil)
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := Describe(entries, Deb)
	if err != nil || descriptor.Files != 1 || descriptor.Directories != 2 || descriptor.Symlinks != 1 {
		t.Fatalf("Describe() = %+v, %v", descriptor, err)
	}
	if _, err := Tree(context.Background(), Deb, strings.NewReader("garbage"), Ceiling, nil); !errors.Is(err, ErrDecoderFailed) {
		t.Errorf("garbage deb error = %v", err)
	}
}

func TestRunBoundedRefusesBadBudgetsAndOutputs(t *testing.T) {
	output, err := privateTemporary("raes-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	if err := runBounded(context.Background(), []string{"/bin/true"}, nil, output, output, 0, 1); err == nil {
		t.Error("runBounded accepted a zero wall budget")
	}
	if err := runBounded(context.Background(), []string{"/bin/true"}, nil, output, output, processWall, debOutputBytes+1); err == nil {
		t.Error("runBounded accepted an oversized output budget")
	}
	previous := prlimitExecutable
	prlimitExecutable = filepath.Join(t.TempDir(), "absent")
	t.Cleanup(func() { prlimitExecutable = previous })
	if err := runBounded(context.Background(), []string{"/bin/true"}, nil, output, output, processWall, 1024); !errors.Is(err, errBoundedTool) {
		t.Errorf("missing launcher error = %v", err)
	}
}

func TestExtractTarGzValidatesTheGzipStream(t *testing.T) {
	want := []Want{{Path: "a", Size: 1}}
	corrupt := tarGz(t, file("a", "x"))
	corrupt[len(corrupt)-5] ^= 0xff
	if _, err := Extract(TarGz, corrupt, want); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("bad footer error = %v", err)
	}
	padded := append(tarBytes(t, []member{file("a", "x")}), make([]byte, maxTrailerBytes+1)...)
	if _, err := Extract(TarGz, gzipBytes(t, padded), want); !errors.Is(err, ErrSizeLimit) {
		t.Errorf("oversized trailer error = %v", err)
	}
}
