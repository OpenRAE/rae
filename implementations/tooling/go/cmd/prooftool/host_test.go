package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFontconfigRequiresEveryDirectoryAndAnExecutableListing(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, "etc")
	fonts := filepath.Join(root, "fonts")
	if err := os.Mkdir(config, 0o700); err != nil {
		t.Fatal(err)
	}
	listing := fixtureHostProbe(t, "printf 'font\\n'")
	if fontconfigAvailable([]string{config, fonts}, listing) {
		t.Fatal("missing font directory was admitted")
	}
	if err := os.Mkdir(fonts, 0o700); err != nil {
		t.Fatal(err)
	}
	if !fontconfigAvailable([]string{config, fonts}, listing) ||
		fontconfigAvailable([]string{config, fonts}, filepath.Join(root, "missing")) {
		t.Fatal("fontconfig did not require a complete closure")
	}
}

func TestFontconfigRequiresASuccessfulNonemptyListing(t *testing.T) {
	for _, spec := range []struct {
		name, command string
		ok            bool
	}{
		{"empty", "exit 0", false},
		{"whitespace-only", "printf ' \t\r\n\v\f'", false},
		{"failed", "printf 'font\\n'; exit 1", false},
		{"available", "printf 'font\\n'", true},
		{"non-ASCII path bytes", "printf '\\302\\240\\n'", true},
		{"oversized", "head -c 65537 /dev/zero", false},
	} {
		t.Run(spec.name, func(t *testing.T) {
			listing := fixtureHostProbe(t, spec.command)
			if got := hasFonts(t.Context(), listing); got != spec.ok {
				t.Fatalf("font availability = %t, want %t", got, spec.ok)
			}
		})
	}
}

func TestLocaleUsesABoundedFixedProbe(t *testing.T) {
	const expected = `[ "$1" = -a ] && [ "$LC_ALL" = C ] && [ "$LANG" = C ]`
	for _, spec := range []struct {
		name, command string
		ok            bool
	}{
		{"alias", expected + " && printf 'C.utf8\\n'", true},
		{"canonical", expected + " && printf 'C.UTF-8\\n'", true},
		{"empty", "exit 0", false},
		{"failed", "printf 'C.UTF-8\\n'; exit 1", false},
		{"wrong", "printf 'en_US.utf8\\n'", false},
		{"oversized", "printf 'C.UTF-8\\n'; head -c 65537 /dev/zero", false},
	} {
		t.Run(spec.name, func(t *testing.T) {
			listing := fixtureHostProbe(t, spec.command)
			if got := hasLocale(t.Context(), listing); got != spec.ok {
				t.Fatalf("locale availability = %t, want %t", got, spec.ok)
			}
		})
	}
}

func TestIsabelleSandboxMountsOnlyReadInputsAndPrivateState(t *testing.T) {
	t.Parallel()

	tool, session, state := "/fixture/isabelle", "/fixture/session", "/fixture/state"
	assertModelMounts(t, isabelleSandbox(tool, session, state), tool, session, state)
	arguments := strings.Join(isabelleSandbox(tool, session, state), " ")
	for _, expected := range []string{"--unshare-net", "--clearenv", "--die-with-parent", "threads=2", "timeout=300"} {
		if !strings.Contains(arguments, expected) {
			t.Errorf("sandbox omitted %q", expected)
		}
	}
}

func TestIsabelleSandboxAppliesAddressSpaceLimit(t *testing.T) {
	t.Parallel()

	if !supportedHost() {
		t.Skip("the proof uses Linux prlimit")
	}
	// Read the child process's limits after the same launcher and budget used for Isabelle.
	output, _, err := runSandbox(t.Context(), t.TempDir(), isabelleBudget(),
		[]string{"/usr/bin/cat", "/proc/self/limits"}, true)
	if err != nil {
		t.Fatalf("read sandbox process limits: %v: %s", err, output)
	}
	for line := range strings.SplitSeq(string(output), "\n") {
		if value, ok := strings.CutPrefix(line, "Max address space"); ok {
			if got := strings.Join(strings.Fields(value), " "); got != "34359738368 34359738368 bytes" {
				t.Fatalf("address-space limits = %s; want 32 GiB soft and hard limits", got)
			}
			return
		}
	}
	t.Fatalf("missing address-space limits in %s", output)
}

func TestIsabelleRejectsNonExecutableSandboxBeforeInstallation(t *testing.T) {
	t.Parallel()

	if !supportedHost() {
		t.Skip("the proof uses Linux x86_64")
	}
	root := t.TempDir()
	placeholder := filepath.Join(root, "bwrap")
	if err := os.WriteFile(placeholder, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// This root has no tool lock or distribution. Resolution would return a different error.
	home, err := prepareIsabelleHome(t.Context(), root, placeholder)
	if home != "" || !errors.Is(err, refusal("bubblewrap is required to enforce offline proof replay")) {
		t.Fatalf("prepareIsabelleHome = %q, %v; want sandbox refusal before installation lookup", home, err)
	}
}

// Keep tests using this fixture sequential. A concurrent fork can inherit the
// open script writer until exec and make the probe fail with ETXTBSY.
func fixtureHostProbe(t *testing.T, body string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(name, []byte("#!/bin/sh\n"+body+"\n"), 0o500); err != nil { // #nosec G306 -- The private fixture simulates a native host probe.
		t.Fatal(err)
	}
	return name
}
