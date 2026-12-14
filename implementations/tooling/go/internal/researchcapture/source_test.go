package researchcapture

import (
	"strings"
	"testing"
)

func TestReleaseSourceDigestRetainsTheVersionDeclaration(t *testing.T) {
	t.Parallel()

	const python = "__version__ = \"12.0.0\"  # x-release-please-version\n"
	const goSource = "package release\n\nconst version = \"12.0.0\" // x-release-please-version\n"
	for _, spec := range []struct{ file, source string }{{pythonRelease, python}, {goRelease, goSource}} {
		t.Run(spec.file, func(t *testing.T) { checkVersionDeclaration(t, spec.file, spec.source) })
	}
}

func checkVersionDeclaration(t *testing.T, name, source string) {
	t.Helper()
	plain := strings.Replace(source, "12.0.0", "release-managed", 1)
	want := testFileDigest([]byte(plain))
	for _, content := range []string{source, strings.Replace(source, "12.0.0", "12.3.4-rc.1", 1)} {
		if got, err := releaseSourceDigest(name, []byte(content)); err != nil || got != want {
			t.Fatalf("release source digest = %q, %v; want %q", got, err, want)
		}
	}
	for _, content := range []string{strings.Replace(source, "12.0.0", "wrong", 1), source + source, source + "\xff"} {
		if _, err := releaseSourceDigest(name, []byte(content)); err == nil {
			t.Fatal("invalid release version source was admitted")
		}
	}
}

func TestReleaseManagedGoSourceCanAdvance(t *testing.T) {
	t.Parallel()

	before := []byte("package release\n\nconst version = \"12.0.0\" // x-release-please-version\n")
	after := []byte(strings.Replace(string(before), `"12.0.0"`, `"12.1.0"`, 1))
	if !equalSourceBytes(goRelease, before, after) ||
		equalSourceBytes(goRelease, before, append(after, 'x')) ||
		equalSourceBytes("implementations/go/other.go", before, after) {
		t.Fatal("source comparison applied the release version exception outside its exact literal")
	}
}
