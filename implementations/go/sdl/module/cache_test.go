package module

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCacheRepairsCorruptionAndRecoversOrphans(t *testing.T) {
	fixture := readModuleReference(t)

	registry := referenceRegistry(t, fixture)
	first, err := registry.Verify(t.Context(), "registry.example", fixture.Artifact.artifact())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(first.RootPath(), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	second, err := registry.Verify(t.Context(), "registry.example", fixture.Artifact.artifact())
	if err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(second.RootPath())
	if err != nil || !bytes.Equal(actual, fixture.Source) {
		t.Fatal("cache corruption was reused")
	}
	versionDirectory := filepath.Dir(second.RootPath())
	slot := filepath.Dir(filepath.Dir(versionDirectory))
	if err = os.Remove(filepath.Join(slot, ".raes-current")); err != nil {
		t.Fatal(err)
	}
	recovered, err := registry.Verify(t.Context(), "registry.example", fixture.Artifact.artifact())
	if err != nil {
		t.Fatal(err)
	}
	if recovered.RootPath() != second.RootPath() {
		t.Fatal("valid orphan version was not recovered")
	}
	if err = os.Remove(second.RootPath()); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err = os.WriteFile(outside, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(outside, second.RootPath()); err != nil {
		t.Fatal(err)
	}
	repaired, err := registry.Verify(t.Context(), "registry.example", fixture.Artifact.artifact())
	if err != nil {
		t.Fatal(err)
	}
	if repaired.RootPath() == second.RootPath() {
		t.Fatal("symlinked immutable version reused")
	}
	actual, err = fs.ReadFile(os.DirFS(filepath.Dir(outside)), filepath.Base(outside))
	if err != nil || string(actual) != "preserve" {
		t.Fatal("cache repair followed a symlink")
	}
}

func TestCacheClearsInterruptedStagesBeforeBoundedRecovery(t *testing.T) {
	fixture := readModuleReference(t)
	registry := referenceRegistry(t, fixture)
	original, err := registry.Verify(t.Context(), "registry.example", fixture.Artifact.artifact())
	if err != nil {
		t.Fatal(err)
	}
	version := filepath.Dir(original.RootPath())
	versions, slot := filepath.Dir(version), filepath.Dir(filepath.Dir(version))
	prefix, _, ok := strings.Cut(filepath.Base(version), "-")
	if !ok {
		t.Fatal("cache version does not contain its content identity")
	}
	orphan := prefix + "-zzzz"
	if err = os.Rename(version, filepath.Join(versions, orphan)); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(slot, currentPointer), []byte(".invalid-version\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := range 64 {
		name := fmt.Sprintf("%s-%03d", prefix, i)
		if err = os.Mkdir(filepath.Join(versions, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	stages := []string{filepath.Join(versions, stagePrefix+"interrupted"), filepath.Join(slot, pointerStagePrefix+"interrupted")}
	for _, stage := range stages {
		if err = os.Mkdir(stage, 0700); err != nil {
			t.Fatal(err)
		}
	}
	rebuilt, err := registry.Verify(t.Context(), "registry.example", fixture.Artifact.artifact())
	if err != nil || filepath.Base(filepath.Dir(rebuilt.RootPath())) == orphan ||
		!bytes.Equal(rebuilt.Sources()[fixture.Root], fixture.Source) {
		t.Fatalf("recovery exceeded its candidate bound or lost verified bytes: %v", err)
	}
	for _, stage := range stages {
		if _, err := os.Stat(stage); !os.IsNotExist(err) {
			t.Fatalf("interrupted stage was left in storage: %v", err)
		}
	}
}
