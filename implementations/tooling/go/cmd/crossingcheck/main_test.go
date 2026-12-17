package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestCommandRejectsUnsafeInputWithoutDisclosure(t *testing.T) {
	for _, args := range [][]string{{}, {"unknown"}, {"--repo-root", "/unavailable/private-value", "generate", "--output-dir", t.TempDir()}} {
		var out, diagnostic bytes.Buffer
		if status := run(context.Background(), args, &out, &diagnostic); status == 0 {
			t.Fatal("accepted invalid command")
		}
		if bytes.Contains(diagnostic.Bytes(), []byte("private-value")) {
			t.Fatal("disclosed rejected value")
		}
	}
}
func TestStageFileReadRejectsLinksAndSpecialFiles(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err = root.WriteFile("safe", []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = root.Symlink("safe", "link"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../outside", "/outside", "link", "bad\\path"} {
		if _, err = readFile(root, name, 4); err == nil {
			t.Fatal("accepted unsafe file", name)
		}
	}
	if _, err = readFile(root, "safe", 1); err == nil {
		t.Fatal("accepted oversized file")
	}
}

func TestStageRootsAndSpecialFilesAreRefused(t *testing.T) {
	dir := t.TempDir()
	root, err := openRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err = root.Mkdir("directory", 0700); err != nil {
		t.Fatal(err)
	}
	if err = root.Symlink("directory", "alias"); err != nil {
		t.Fatal(err)
	}
	if err = syscall.Mkfifo(filepath.Join(dir, "fifo"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"directory", "fifo", "alias/file"} {
		if _, err = readFile(root, name, 4); err == nil {
			t.Fatal("special or aliased input accepted")
		}
	}
	if aliased, openErr := openRoot(filepath.Join(dir, "alias")); openErr == nil {
		_ = aliased.Close()
		t.Fatal("aliased stage root accepted")
	}
}

func TestCommandAdmitsExactFixtureHandoffsAndRejectsExtraInputs(t *testing.T) {
	repo, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	generated, validated := t.TempDir(), t.TempDir()
	if run(t.Context(), []string{"--repo-root", repo, "generate", "--output-dir", generated}, io.Discard, io.Discard) != 0 {
		t.Fatal("generation failed")
	}
	for id, decision := range fixtureDecisions(t) {
		raw, encodeErr := json.Marshal(decision)
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		// #nosec G703 -- id is from the fixed comparison plan used by the fixture.
		if err = os.WriteFile(filepath.Join(generated, "comparison-"+id+".json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"--repo-root", repo, "admit", "--input-dir", generated, "--output-dir", validated}
	if run(t.Context(), args, io.Discard, io.Discard) != 0 {
		t.Fatal("checked handoff failed")
	}
	if err = os.WriteFile(filepath.Join(generated, "extra"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	args[len(args)-1] = t.TempDir()
	if run(t.Context(), args, io.Discard, io.Discard) == 0 {
		t.Fatal("extra comparison input accepted")
	}
}
