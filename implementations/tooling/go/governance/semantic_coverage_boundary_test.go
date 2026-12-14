package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func semanticReplaceWithLink(t *testing.T, root, name, target string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func TestSemanticCoverageOverrideBoundary(t *testing.T) {
	outside := t.TempDir()
	testWrite(t, outside, "note.md", []byte(semanticFixtureTable(semanticFixturePlanned)))
	root := semanticFixtureRepo(t, semanticFixtureTable(semanticFixturePlanned))
	absolute := filepath.Join(outside, "note.md")
	parent, err := filepath.Rel(root, absolute)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"", "report"} {
		for _, tc := range []struct{ name, path string }{{"absolute", absolute}, {"parent", parent}} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				got, err := CheckResearch(t.Context(), ResearchRequest{Tool: "semantic-coverage", Root: root, Mode: mode, NotePath: tc.path})
				if err == nil && got.ExitCode == 0 {
					t.Errorf("mode %q accepted unsafe note: %+v", mode, got)
				}
			})
		}
	}
}

func TestSemanticCoveragePathBoundary(t *testing.T) {
	outside := t.TempDir()
	testWrite(t, outside, "note.md", []byte(semanticFixtureTable(semanticFixturePlanned)))
	testWrite(t, outside, "adr.md", []byte("See `"+semanticFixtureNote+"`.\n"))
	testWrite(t, outside, "realization.md", []byte("# Objective windows\n"))
	testWrite(t, outside, "__init__.py", []byte(semanticFixtureImport))
	testWrite(t, outside, "test.py", []byte(semanticFixtureImport+semanticFixtureAssert))
	testWrite(t, outside, "exceptions.yaml", []byte("exceptions:\n  - rule_id: coverage-note-missing\n"))
	t.Run("escaping-note", func(t *testing.T) {
		root := semanticFixtureRepo(t, semanticFixtureTable(semanticFixturePlanned))
		semanticReplaceWithLink(t, root, semanticFixtureNote, filepath.Join(outside, "note.md"))
		semanticWantRefusal(t, root)
	})
	t.Run("escaping-adr", func(t *testing.T) {
		root := semanticFixtureRepo(t, semanticFixtureTable(semanticFixturePlanned))
		semanticReplaceWithLink(t, root, semanticFixtureADR, filepath.Join(outside, "adr.md"))
		semanticWantRefusal(t, root)
	})
	t.Run("escaping-artifact", func(t *testing.T) {
		root := semanticFixtureRepo(t, semanticFixtureTable(semanticFixtureActive))
		semanticReplaceWithLink(t, root, semanticFixtureSpec, filepath.Join(outside, "realization.md"))
		checkSemanticFixture(t, root,
			semanticFixtureRow("coverage-artifact-escape", "artifact path escapes the repo root: "+semanticFixtureSpec),
			semanticFixtureRow("coverage-incomplete", "status 'active'"+semanticFixtureSpecNeed),
		)
	})
	t.Run("escaping-reexport", func(t *testing.T) {
		root := semanticEvidenceRepo(t, semanticFixtureWidget, "", "from widget import VALUE\n"+semanticFixtureAssert)
		semanticReplaceWithLink(t, root, semanticFixtureInit, filepath.Join(outside, "__init__.py"))
		semanticWantRefusal(t, root)
	})
	t.Run("escaping-test-source", func(t *testing.T) {
		root := semanticEvidenceRepo(t, semanticFixtureWidget, "", "")
		semanticReplaceWithLink(t, root, semanticFixtureTest, filepath.Join(outside, "test.py"))
		semanticWantRefusal(t, root)
	})
	t.Run("escaping-waiver", func(t *testing.T) {
		root := t.TempDir()
		testWrite(t, root, "tools/policy/exceptions.yaml", nil)
		semanticReplaceWithLink(t, root, "tools/policy/exceptions.yaml", filepath.Join(outside, "exceptions.yaml"))
		semanticWantRefusal(t, root)
	})
	t.Run("contained-absolute-link", func(t *testing.T) {
		root := semanticFixtureRepo(t, semanticFixtureTable(semanticFixtureActive))
		target := "specs/realization.md"
		testWrite(t, root, target, []byte("# Realization\n"))
		semanticReplaceWithLink(t, root, semanticFixtureSpec, filepath.Join(root, target))
		checkSemanticFixture(t, root)
	})
}

func semanticWantRefusal(t *testing.T, root string) {
	t.Helper()
	got, err := CheckResearch(t.Context(), ResearchRequest{Tool: "semantic-coverage", Root: root})
	if err == nil && got.ExitCode == 0 {
		t.Errorf("accepted unsafe input: %+v", got)
	}
}

func TestSemanticCoverageFIFORefusal(t *testing.T) {
	// An unwritten FIFO would block indefinitely if the checker called a
	// blocking open on it. Exercise the checker and content reader separately:
	// the reference counts an existing spec and skips a non-file waiver.
	for _, tc := range []struct {
		path             string
		wantCheckRefusal bool
	}{
		{semanticFixtureNote, true},
		{semanticFixtureADR, true},
		{semanticFixtureSpec, false},
		{semanticFixtureTest, true},
		{semanticFixtureInit, true},
		{"tools/policy/exceptions.yaml", false},
	} {
		path := tc.path
		t.Run(filepath.Base(path), func(t *testing.T) {
			root := semanticEvidenceRepo(t, semanticFixtureWidget+"\n"+semanticFixtureActive, semanticFixtureImport, "from widget import VALUE\n"+semanticFixtureAssert)
			testWrite(t, root, "tools/policy/exceptions.yaml", []byte("exceptions: []\n"))
			semanticCheckFIFO(t, root, path, tc.wantCheckRefusal)
		})
	}
}

func semanticCheckFIFO(t *testing.T, root, path string, wantCheckRefusal bool) {
	t.Helper()
	absolute := filepath.Join(root, path)
	if err := os.Remove(absolute); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(absolute, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	type refusal struct{ check, read bool }
	result := make(chan refusal, 1)
	go func() {
		got, err := CheckResearch(ctx, ResearchRequest{Tool: "semantic-coverage", Root: root})
		result <- refusal{check: err != nil || got.ExitCode != 0, read: semanticRefusesRead(root, path)}
	}()
	select {
	case rejected := <-result:
		if rejected != (refusal{check: wantCheckRefusal, read: true}) {
			t.Errorf("FIFO refusal = %+v, want reader refusal and check refusal %t", rejected, wantCheckRefusal)
		}
	case <-ctx.Done():
		t.Fatal("check or content reader blocked on an unwritten FIFO")
	}
}

func semanticRefusesRead(root, path string) bool {
	repo, err := openRepository(root)
	if err != nil {
		return false
	}
	defer func() { _ = repo.root.Close() }()
	text, err := researchText(repo, path)
	return err != nil && text == ""
}

func TestSemanticCoverageRequestRefusal(t *testing.T) {
	root := semanticFixtureRepo(t, semanticFixtureTable(semanticFixturePlanned))
	for _, request := range []ResearchRequest{
		{Tool: "unknown", Root: root},
		{Tool: "semantic-coverage", Root: root, Mode: "render-publication"},
	} {
		got, err := CheckResearch(t.Context(), request)
		if err == nil && got.ExitCode == 0 {
			t.Errorf("accepted invalid request %+v", request)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := CheckResearch(ctx, ResearchRequest{Tool: "semantic-coverage", Root: root}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled check error = %v, want context.Canceled", err)
	}
}
