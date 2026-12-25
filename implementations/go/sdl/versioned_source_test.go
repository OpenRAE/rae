package sdl_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type versionedSourceCase struct {
	Name            string `json:"name"`
	Path            string `json:"path"`
	Source          string `json:"source"`
	Revision        string `json:"revision"`
	Digest          string `json:"digest"`
	Refusal         string `json:"refusal"`
	Canonical       string `json:"canonical"`
	CanonicalDigest string `json:"canonical_digest"`
	Formatted       string `json:"formatted"`
	FormattedDigest string `json:"formatted_digest"`
}

func versionedSourceCases(t *testing.T) []versionedSourceCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/versioned-source-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Sources []versionedSourceCase `json:"sources"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil || len(reference.Sources) != 40 {
		t.Fatalf("the reference has %d sources: %v", len(reference.Sources), err)
	}
	return reference.Sources
}

func (tc versionedSourceCase) content(t *testing.T) []byte {
	t.Helper()
	if tc.Path == "" {
		return []byte(tc.Source)
	}
	content, err := os.ReadFile("../../../" + tc.Path) // #nosec G304 -- The recorded cases select repository fixtures.
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func checkVersionedSource(t *testing.T, tc versionedSourceCase) {
	t.Helper()
	source := tc.content(t)
	selection := sdl.RevisionSelection{SemanticRevision: tc.Revision, SourceDigest: tc.Digest}
	document, err := sdl.ReadVersionedSource(source, selection, sdl.DefaultLimits())
	formatted, formatErr := sdl.FormatVersionedSource(source, selection, sdl.DefaultLimits())
	if tc.Refusal != "" {
		if err == nil || formatErr == nil || document.Scenario != nil || formatted.Content != nil {
			t.Fatalf("read = %+v, %v; format = %+v, %v; want refusals", document, err, formatted, formatErr)
		}
		return
	}
	if err != nil || formatErr != nil {
		t.Fatalf("read: %v; format: %v", err, formatErr)
	}
	joined := []string{document.SourceDigest, document.SemanticRevision, document.ContractID, formatted.SourceDigest, formatted.SemanticRevision}
	want := []string{digest.SHA256(source), sdl.CurrentSemanticRevision, "sdl-authoring-input-v1", tc.FormattedDigest, sdl.CurrentSemanticRevision}
	if diff := cmp.Diff(want, joined); diff != "" {
		t.Errorf("identities (-want +got):\n%s", diff)
	}
	if tc.Formatted != "" {
		if diff := cmp.Diff(tc.Formatted, string(formatted.Content)); diff != "" {
			t.Errorf("formatted source (-want +got):\n%s", diff)
		}
	}
	checkVersionedIdentity(t, tc, document)
}

func checkVersionedIdentity(t *testing.T, tc versionedSourceCase, document sdl.VersionedSource) {
	t.Helper()
	canonical, err := document.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	if tc.Canonical != "" && string(canonical) != tc.Canonical {
		t.Errorf("canonical bytes = %s\nwant %s", canonical, tc.Canonical)
	}
	if got := digest.SHA256(canonical); got != tc.CanonicalDigest {
		t.Errorf("canonical digest = %s, want %s", got, tc.CanonicalDigest)
	}
}

func TestVersionedSourcesMatchTheReference(t *testing.T) {
	for _, tc := range versionedSourceCases(t) {
		t.Run(tc.Name, func(t *testing.T) { checkVersionedSource(t, tc) })
	}
}

func TestVersionedSourceRefusalsNameTheCauseWithoutTheValue(t *testing.T) {
	const source = "name: current\n"
	bound := digest.SHA256([]byte(source))
	for _, tc := range []struct {
		name, source, code string
		selection          sdl.RevisionSelection
	}{
		{"disagreement", "semantic_revision: " + sdl.CurrentSemanticRevision + "\nname: x\n", "sdl-semantic-revision-disagreement", sdl.RevisionSelection{SemanticRevision: "PRIVATE"}},
		{"unsupported", source, "sdl-semantic-revision-unsupported", sdl.RevisionSelection{SemanticRevision: "PRIVATE", SourceDigest: bound}},
		{"missing digest", source, "sdl-source-digest-missing", sdl.RevisionSelection{SemanticRevision: sdl.CurrentSemanticRevision}},
		{"other digest", source, "sdl-source-digest-mismatch", sdl.RevisionSelection{SemanticRevision: sdl.CurrentSemanticRevision, SourceDigest: "PRIVATE"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := sdl.ReadVersionedSource([]byte(tc.source), tc.selection, sdl.DefaultLimits())
			if err == nil || !strings.Contains(err.Error(), tc.code) || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatalf("refusal = %v, want %s without the value", err, tc.code)
			}
		})
	}
}

func TestVersionedSourceUsesTheSourceLimits(t *testing.T) {
	source := []byte("semantic_revision: " + sdl.CurrentSemanticRevision + "\nname: x\n")
	limits := sdl.DefaultLimits()
	limits.MaxInputBytes = 8
	if _, err := sdl.ReadVersionedSource(source, sdl.RevisionSelection{}, limits); err == nil {
		t.Error("a source above the input limit was read")
	}
	if _, err := sdl.ReadVersionedSource(source, sdl.RevisionSelection{}, sdl.Limits{}); err == nil {
		t.Error("invalid limits were accepted")
	}
	if _, err := (sdl.VersionedSource{}).CanonicalBytes(); err == nil {
		t.Error("an empty result has a canonical identity")
	}
}
