package release

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

func executableFixture(t *testing.T, name, body string) {
	t.Helper()
	writeFixture(t, name, []byte("#!/bin/sh\n"+body+"\n"))
	if err := os.Chmod(name, 0o700); err != nil { // #nosec G302 -- Private executable test fixture.
		t.Fatal(err)
	}
}

func noticeEnvironment(t *testing.T, goRoot, cache string) string {
	t.Helper()
	data, err := json.Marshal(map[string]string{"GOROOT": goRoot, "GOMODCACHE": cache})
	if err != nil {
		t.Fatal(err)
	}
	tools := t.TempDir()
	executableFixture(t, filepath.Join(tools, "go"), "printf '%s\\n' '"+string(data)+"'")
	t.Setenv("PATH", tools)
	return tools
}

func TestNativeCompiledNoticesPreserveAndSortLinkedDependencies(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	writeFixture(t, filepath.Join(root, "LICENSE"), []byte("standard library license"))
	for _, name := range []string{"a", "z"} {
		writeFixture(t, filepath.Join(cache, "example.org", name+"@v1.0.0", "LICENSE"), []byte(name+" upstream license"))
	}
	noticeEnvironment(t, root, cache)
	info := &debug.BuildInfo{GoVersion: "go1.27.5", Deps: []*debug.Module{{Path: "example.org/z", Version: "v1.0.0"}, {Path: "example.org/a", Version: "v1.0.0"}}}
	data, err := compiledNotices(t.Context(), t.TempDir(), info, []byte("original notices"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.HasPrefix(text, "original notices") || !strings.Contains(text, "standard library license") || !strings.Contains(text, "a upstream license") || !strings.Contains(text, "z upstream license") || strings.Index(text, "example.org/a@") > strings.Index(text, "example.org/z@") {
		t.Fatalf("linked notices missing, changed or out of order: %s", text)
	}
	if info.Deps[0].Path != "example.org/z" {
		t.Fatal("notice generation reordered the caller's dependency inventory")
	}
}

func TestNativeCompiledNoticesRefuseUnusableDependencyLicenses(t *testing.T) {
	for _, kind := range []string{"path", "version", "missing", "oversized", "toolchain", "relative-location", "failed-tool"} {
		t.Run(kind, func(t *testing.T) {
			root, cache := t.TempDir(), t.TempDir()
			writeFixture(t, filepath.Join(root, "LICENSE"), []byte("standard"))
			writeFixture(t, filepath.Join(cache, "example.org/dep@v1.0.0/LICENSE"), []byte("dependency"))
			info := &debug.BuildInfo{GoVersion: "go1.27.5", Deps: []*debug.Module{{Path: "example.org/dep", Version: "v1.0.0"}}}
			original := noticeFailureCase(t, kind, root, info)
			if kind == "relative-location" {
				root = "relative"
			}
			tools := noticeEnvironment(t, root, cache)
			if kind == "failed-tool" {
				executableFixture(t, filepath.Join(tools, "go"), "exit 1")
			}
			if data, err := compiledNotices(t.Context(), t.TempDir(), info, original); err == nil || len(data) != 0 {
				t.Fatalf("unusable license inventory accepted: %q, %v", data, err)
			}
		})
	}
}

func noticeFailureCase(t *testing.T, kind, root string, info *debug.BuildInfo) []byte {
	t.Helper()
	switch kind {
	case "path":
		info.Deps[0].Path = "../outside"
	case "version":
		info.Deps[0].Version = "../outside"
	case "missing":
		info.Deps[0].Version = "v1.0.1"
	case "oversized":
		return bytes.Repeat([]byte("x"), evidenceLimit)
	case "toolchain":
		if err := os.Remove(filepath.Join(root, "LICENSE")); err != nil {
			t.Fatal(err)
		}
	}
	return nil
}
