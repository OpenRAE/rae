package conformance

import (
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

type boundaryUnreadableFile struct{ fs.File }

func (boundaryUnreadableFile) Read([]byte) (int, error) { return 0, fs.ErrPermission }

type boundaryUnreadableTree struct {
	fs.FS

	path string
}

func (tree boundaryUnreadableTree) Open(name string) (fs.File, error) {
	file, err := tree.FS.Open(name)
	if err != nil {
		return nil, err
	}
	if name == tree.path {
		return boundaryUnreadableFile{file}, nil
	}
	return file, nil
}

func TestPortableFixtureBoundaryUnreadableBytesFailTheRun(t *testing.T) {
	profile, err := os.ReadFile("../../../contracts/profiles/backend/provisioning-only.json")
	if err != nil {
		t.Fatal(err)
	}
	checker, err := NewChecker("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	name := "backend-manifest-v2/valid/blocked.json"
	fixtures := boundaryUnreadableTree{FS: fstest.MapFS{name: &fstest.MapFile{Data: []byte(`{}`)}}, path: name}
	if report, callErr := checker.CheckFixtures(Fixtures{Profile: "provisioning-only", Fixtures: fixtures, Profiles: fstest.MapFS{"provisioning-only.json": &fstest.MapFile{Data: profile}}}); callErr == nil || report.Passed {
		t.Fatal("an unreadable fixture supplied a conformance report")
	}
	if _, err = loadTransformationCase(fixtures, "absent.json"); err == nil {
		t.Fatal("absent transformation bytes supplied a descriptor")
	}
}

func TestPortableFixtureBoundaryProfileFailuresNeverDisclosePayload(t *testing.T) {
	checker, err := NewChecker("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range [][]byte{[]byte("synthetic-private-profile: {"), []byte(`{"schema_version":"backend-profile/v1","profile":"synthetic-private-profile"}`), make([]byte, profileByteLimit+1)} {
		report, callErr := checker.CheckFixtures(Fixtures{Profile: "provisioning-only", Fixtures: fstest.MapFS{}, Profiles: fstest.MapFS{"provisioning-only.json": &fstest.MapFile{Data: input}}})
		if callErr != nil || report.Passed || len(report.Diagnostics) != 1 {
			t.Fatal("invalid profile did not fail as one fixed diagnostic")
		}
		if strings.Contains(report.Diagnostics[0].Message, "synthetic-private-profile") {
			t.Fatal("profile failure disclosed payload content")
		}
	}
	_, findings := checker.loadProfile(boundaryUnreadableTree{FS: fstest.MapFS{"provisioning-only.json": &fstest.MapFile{Data: []byte(`{}`)}}, path: "provisioning-only.json"}, "provisioning-only")
	if len(findings) != 1 {
		t.Fatal("profile I/O failure supplied profile authority")
	}
}
