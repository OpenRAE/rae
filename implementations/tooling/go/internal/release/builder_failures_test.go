package release

import (
	"context"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

func TestNativeFailedBuildRemovesOnlyItsNewOutputs(t *testing.T) {
	for _, kind := range []string{"existing-evidence", "absent-source", "absent-scratch"} {
		t.Run(kind, func(t *testing.T) {
			f := nativeFixture(t)
			workspace := t.TempDir()
			opts := options{dist: filepath.Join(workspace, "dist"), evidence: filepath.Join(workspace, "evidence"), candidate: workspace}
			if kind == "existing-evidence" {
				writeFixture(t, filepath.Join(opts.evidence, "original"), []byte("keep"))
			}
			if kind == "absent-scratch" {
				t.Setenv("TMPDIR", filepath.Join(workspace, "absent"))
			}
			if err := buildRelease(t.Context(), opts, f.identity, f.profile, f.policy); err == nil {
				t.Fatal("failed build was accepted")
			}
			if _, err := os.Lstat(opts.dist); !os.IsNotExist(err) {
				t.Fatalf("failed build left distribution output: %v", err)
			}
			checkFailedBuildEvidence(t, opts.evidence, kind == "existing-evidence")
		})
	}
}

func checkFailedBuildEvidence(t *testing.T, path string, existed bool) {
	t.Helper()
	if !existed {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("failed build left evidence output: %v", err)
		}
		return
	}
	data, err := os.ReadFile(filepath.Join(path, "original")) // #nosec G304 G703 -- Private test-owned output sentinel.
	if err != nil || string(data) != "keep" {
		t.Fatalf("existing evidence changed: %q, %v", data, err)
	}
}

func TestNativeCompileStopsAtEachFailedGoStage(t *testing.T) {
	for _, stage := range []string{"mod download", "mod verify", "mod graph", "build -mod=readonly"} {
		t.Run(stage, func(t *testing.T) {
			f := nativeFixture(t)
			root, tools := t.TempDir(), t.TempDir()
			module := filepath.Join(root, f.profile.ModuleDir)
			writeFixture(t, filepath.Join(module, "go.mod"), []byte("module "+f.profile.ModulePath+"\ngo 1.27.5\n"))
			writeFixture(t, filepath.Join(module, "go.sum"), nil)
			marker := filepath.Join(tools, "calls")
			executableFixture(t, filepath.Join(tools, "go"), "printf '%s %s\\n' \"$1\" \"$2\" >> '"+marker+"'\n[ \"$1 $2\" != '"+stage+"' ]")
			t.Setenv("PATH", tools)
			b := artifactBuild{profile: f.profile, sourceRoot: root, workspace: t.TempDir()}
			if err := b.compile(t.Context()); failureCode(err) != "release-build-failed" {
				t.Fatalf("failed %s accepted: %v", stage, err)
			}
			data, err := os.ReadFile(marker) // #nosec G304 -- Fixed command log in the private test fixture.
			if err != nil || !strings.HasSuffix(string(data), stage+"\n") || b.binary != "" {
				t.Fatalf("compiler continued after %s: %q, %v", stage, data, err)
			}
		})
	}
}

func TestNativeCompileRefusesMissingSourceMetadata(t *testing.T) {
	for _, kind := range []string{"module", "go.mod", "go.sum"} {
		t.Run(kind, func(t *testing.T) {
			f := nativeFixture(t)
			root := t.TempDir()
			module := filepath.Join(root, f.profile.ModuleDir)
			if kind == "go.mod" {
				writeFixture(t, filepath.Join(module, "go.sum"), nil)
			}
			if kind == "go.sum" {
				writeFixture(t, filepath.Join(module, "go.mod"), []byte("module "+f.profile.ModulePath+"\n"))
			}
			b := artifactBuild{profile: f.profile, sourceRoot: root}
			if err := b.compile(t.Context()); failureCode(err) != "release-path-unsafe" {
				t.Fatalf("missing %s accepted: %v", kind, err)
			}
		})
	}
}

func TestNativeBuildRefusesUnavailableToolsAndInvalidExecutable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := goCommand(t.Context(), t.TempDir(), "version"); failureCode(err) != "release-toolchain-unavailable" {
		t.Fatalf("absent toolchain accepted: %v", err)
	}
	binary := filepath.Join(t.TempDir(), "raes-mcp")
	writeFixture(t, binary, []byte("not an executable"))
	b := artifactBuild{binary: binary}
	if err := b.inspect(); failureCode(err) != "release-build-info-invalid" {
		t.Fatalf("invalid executable accepted: %v", err)
	}
}

func TestNativeSourceInventoryRetainsUnlinkedLockedModules(t *testing.T) {
	mod := []byte("module example.org/main\nrequire (\nexample.org/z v1.0.0\nexample.org/a v1.0.0\n)\n")
	sum := "h1:" + strings.Repeat("A", 43) + "="
	sums := []byte("example.org/a v1.0.0 " + sum + "\nexample.org/z v1.0.0 " + sum + "\n")
	binary := &debug.BuildInfo{GoVersion: "go1.27.5", Main: debug.Module{Path: "example.org/main"}}
	info, err := sourceModuleInfo(binary, mod, sums)
	if err != nil || len(info.Deps) != 2 {
		t.Fatalf("source inventory=%v, %v", info, err)
	}
	modules, err := lockedModules(info, mod, sums)
	if err != nil || len(modules) != 2 || modules[0].Path != "example.org/a" || modules[0].Sum != sum {
		t.Fatalf("source dependency reconciliation=%v, %v", modules, err)
	}
	if _, checkErr := sourceModuleInfo(binary, []byte("invalid"), nil); failureCode(checkErr) != "runtime-dependency-unlocked" {
		t.Fatalf("invalid source inventory accepted: %v", checkErr)
	}
	if _, checkErr := lockedModules(info, []byte("invalid"), nil); failureCode(checkErr) != "runtime-dependency-unlocked" {
		t.Fatalf("invalid dependency lock accepted: %v", checkErr)
	}
}

func TestNativeTrustedVerifierCancellationCannotAdmit(t *testing.T) {
	f := nativeFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	opts := options{dist: f.dist, evidence: f.evidence, sink: filepath.Join(t.TempDir(), "handoff")}
	if err := verifyRelease(ctx, opts, f.identity, f.profile, f.policy); err == nil {
		t.Fatal("cancelled trusted verifier admitted artifacts")
	}
	if _, err := os.Lstat(opts.sink); !os.IsNotExist(err) {
		t.Fatalf("cancelled verification left a handoff: %v", err)
	}
}
