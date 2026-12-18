package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"path/filepath"
	"testing"
)

func TestNativeSourceArchiveHasStableTimestamps(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"implementations/go/go.mod", "contracts/fixture", "specs/fixture", "LICENSE", "THIRD_PARTY_NOTICES.md"} {
		writeFixture(t, filepath.Join(root, name), []byte("fixture\n"))
	}
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "add", ".")
	fixtureGit(t, root, "commit", "-q", "-m", "test: seed source archive")
	f := nativeFixture(t)
	f.identity.SourceSHA = fixtureGit(t, root, "rev-parse", "HEAD")
	dist, err := createOutput(filepath.Join(t.TempDir(), "dist"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dist.Close() }()
	build := artifactBuild{opts: options{candidate: root}, identity: f.identity, profile: f.profile, dist: dist, workspace: t.TempDir()}
	if prepareErr := build.prepare(t.Context()); prepareErr != nil {
		t.Fatal(prepareErr)
	}
	gz, err := gzip.NewReader(bytes.NewReader(build.source))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	header, err := tar.NewReader(gz).Next()
	if err != nil || header.ModTime.Unix() != 0 {
		t.Fatalf("source archive has a changing timestamp: %v, %v", header, err)
	}
}
