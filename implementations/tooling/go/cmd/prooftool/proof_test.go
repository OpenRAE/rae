package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const proofTestCheckout = "../../../../.."

func TestProofSessionRequiresReviewedBytes(t *testing.T) {
	t.Parallel()

	original, err := os.OpenRoot(proofTestCheckout)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = original.Close() }()
	manifest, err := proofJSON(original, manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	if copyErr := os.CopyFS(filepath.Join(directory, sessionDir), os.DirFS(filepath.Join(proofTestCheckout, sessionDir))); copyErr != nil {
		t.Fatal(copyErr)
	}
	repo, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	session, err := verifySession(repo, manifest)
	if err != nil {
		t.Fatal(err)
	}
	session.theory = append(session.theory, '\n')
	if writeErr := repo.WriteFile(theoryPath, session.theory, 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	if _, sessionErr := verifySession(repo, manifest); !errors.Is(sessionErr, refusal("proof session differs from the reviewed Isabelle sources")) {
		t.Fatalf("changed theory with the same declarations was not refused: %v", sessionErr)
	}
}

func TestProofManifestMatchesReference(t *testing.T) {
	t.Parallel()

	status, output, diagnostic := testProofCommand(t, proofTestCheckout, "proof", "check", "--manifest-only")
	if status != 0 || output != "participant-opacity-proof: verified\n" || diagnostic != "" {
		t.Fatalf("checked proof manifest: %d %q %q", status, output, diagnostic)
	}
}

func TestProofManifestRejectsDrift(t *testing.T) {
	t.Parallel()

	repo, err := os.OpenRoot(proofTestCheckout)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	for _, spec := range proofMutations() {
		t.Run(spec.name, func(t *testing.T) {
			original, err := proofJSON(repo, manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			spec.alter(original)
			if _, err := validateProof(proofTestCheckout, repo, original); err == nil || !strings.Contains(err.Error(), spec.reason) {
				t.Fatalf("proof drift was accepted or misclassified: %v", err)
			}
		})
	}
}

func TestTheoremInventoryRejectsUnfinishedProofsAndMissingDeclarations(t *testing.T) {
	t.Parallel()

	repo, err := os.OpenRoot(proofTestCheckout)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	manifest, err := proofJSON(repo, manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	session, err := readSession(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyTheoremInventory(manifest, session.theory); err != nil {
		t.Fatalf("fixed theorem inventory: %v", err)
	}
	theory := string(session.theory)
	for _, feature := range []string{"sorry", "oops", "axiomatization"} {
		t.Run(feature, func(t *testing.T) {
			unfinished := strings.Replace(theory, "\nend", "\nlemma unfinished: True\n  "+feature+"\nend", 1)
			if err := verifyTheoremInventory(manifest, []byte(unfinished)); !errors.Is(err, refusal("checked theory contains an unfinished or undeclared proof feature")) {
				t.Fatalf("theory with %s returned %v; want a feature refusal", feature, err)
			}
		})
	}
	name := text(object(items(manifest["positive_theorems"])[0])["theorem_id"])
	renamed := strings.Replace(theory, "theorem "+name+":", "theorem renamed_theorem:", 1)
	if err := verifyTheoremInventory(manifest, []byte(renamed)); !errors.Is(err, refusal("proof manifest names a theorem absent from the checked theory")) {
		t.Fatalf("theory with %s renamed returned %v; want a missing theorem refusal", name, err)
	}
}

type proofMutation struct {
	name, reason string
	alter        func(proofObject)
}

func proofMutations() []proofMutation {
	retiredDigest := "sha256:" + strings.Repeat("0", 64)
	return []proofMutation{
		{"identity", "identity or requirements", func(doc proofObject) { doc["evidence_id"] = "other" }},
		{"boundary", "boundaries are incomplete", func(doc proofObject) { doc["limitations"] = []any{} }},
		{"taxonomy", "taxonomy authority", func(doc proofObject) { object(doc["taxonomy"])["taxonomy_revision"] = "rev8" }},
		{"profile", "theorem profile", func(doc proofObject) { object(items(doc["profiles"])[0])["profile_revision"] = "rev2" }},
		{"claim", "resolve against", func(doc proofObject) {
			object(object(items(doc["positive_theorems"])[0])["claim"])["left_carrier_ref"] = "wrong"
		}},
		{"claim-status", "axis, scope", func(doc proofObject) {
			object(object(items(doc["positive_theorems"])[0])["claim"])["assurance_status"] = "proved-elsewhere"
		}},
		{"missing-required-claim", "resolve against", func(doc proofObject) {
			delete(object(object(items(doc["positive_theorems"])[0])["claim"]), "subject")
		}},
		{"malformed-optional-claim", "resolve against", func(doc proofObject) {
			object(object(items(doc["positive_theorems"])[0])["claim"])["left_carrier_ref"] = 1
		}},
		{"empty-evidence-references", "resolve against", func(doc proofObject) {
			object(object(items(doc["positive_theorems"])[0])["claim"])["evidence_refs"] = []any{}
		}},
		{"unknown-claim-field", "resolve against", func(doc proofObject) {
			object(object(items(doc["positive_theorems"])[0])["claim"])["unknown"] = "data"
		}},
		{"missing-positive-theorem", "positive theorem set", func(doc proofObject) {
			doc["positive_theorems"] = items(doc["positive_theorems"])[1:]
		}},
		{"unrecognized-positive-theorem", "positive theorem set", func(doc proofObject) {
			object(items(doc["positive_theorems"])[0])["theorem_id"] = "unrecognized"
		}},
		{"missing-supporting-theorem", "theorem set", func(doc proofObject) {
			doc["supporting_theorems"] = items(doc["supporting_theorems"])[1:]
		}},
		{"assumption", "assumption statement", func(doc proofObject) { object(items(doc["assumptions"])[0])["statement"] = " " }},
		{"missing-assumption", "assumption set", func(doc proofObject) { doc["assumptions"] = items(doc["assumptions"])[1:] }},
		{"unknown-assumption", "assumption set", func(doc proofObject) {
			object(items(doc["assumptions"])[0])["assumption_id"] = "unrecognized"
		}},
		{"source", "unsafe repository path", func(doc proofObject) { object(items(doc["semantic_sources"])[0])["path"] = "../ROOT" }},
		{"dependency", "dependency set", func(doc proofObject) { object(items(doc["dependencies"])[0])["issue"] = "810" }},
		{"missing-bound-source", "missing or unsafe repository file", func(doc proofObject) {
			object(items(doc["dependencies"])[0])["path"] = "specs/formal/participant-semantics/absent-dependency.json"
		}},
		{"retired-taxonomy-digest", "taxonomy authority", func(doc proofObject) { object(doc["taxonomy"])["digest"] = retiredDigest }},
		{"retired-profile-digest", "exact theorem profile", func(doc proofObject) { object(items(doc["profiles"])[0])["digest"] = retiredDigest }},
		{"retired-semantic-source-digest", "semantic sources", func(doc proofObject) {
			object(items(doc["semantic_sources"])[0])["digest"] = retiredDigest
		}},
		{"retired-dependency-digest", "dependency set", func(doc proofObject) { object(items(doc["dependencies"])[0])["digest"] = retiredDigest }},
		{"retired-tool-source-digest", "source set or order", func(doc proofObject) {
			object(items(object(doc["toolchain"])["tool_sources"])[0])["digest"] = retiredDigest
		}},
		{"locator", "outside the reviewed lock", func(doc proofObject) { object(doc["toolchain"])["archive_url"] = "https://example.invalid" }},
		{"toolchain", "pin or execution posture", func(doc proofObject) { object(doc["toolchain"])["network"] = "enabled" }},
		{"toolchain-command", "fixed repository command", func(doc proofObject) { object(doc["toolchain"])["replay_command"] = []any{} }},
		{"toolchain-limit", "process limits drifted", func(doc proofObject) { object(object(doc["toolchain"])["limits"])["threads"] = 20 }},
		{"toolchain-source", "source set or order", func(doc proofObject) {
			object(items(object(doc["toolchain"])["tool_sources"])[0])["path"] = "README.md"
		}},
		{"reproduction", "reproduction record drifted", func(doc proofObject) { object(doc["independent_reproduction"])["working_directory"] = "tools" }},
		{"session", "session declaration drifted", func(doc proofObject) { object(doc["session"])["imports"] = texts("Pure") }},
		{"theorem", "mutation binding", func(doc proofObject) { object(items(doc["negative_theorems"])[0])["mutation_id"] = "OTHER" }},
	}
}

func TestIsabelleOutputVerdict(t *testing.T) {
	t.Parallel()

	for _, spec := range []struct {
		name, output, want string
		err                error
	}{
		{"completed", "Finished Participant_Opacity\n", "", nil},
		{"unfinished", "Finished Participant_Opacity\nUnfinished session(s)\n", "did not report a finished", nil},
		{"exited-early", "Building Participant_Opacity\n", "did not report a finished", nil},
		{"network", "bwrap: creating the namespace failed\n", "network isolation is unavailable", errors.New("exit")},
		{"kernel", "Isabelle reported a failed proof\n", "kernel rejected the fixed proof session", errors.New("exit")},
		{"timeout", "", "wall-time bound", context.DeadlineExceeded},
		{"startup", "", "sandbox could not start", errSandboxSpawn},
	} {
		t.Run(spec.name, func(t *testing.T) {
			err := verifyIsabelleOutput([]byte(spec.output), spec.err)
			if spec.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), spec.want) {
				t.Fatalf("Isabelle output classified %v, want %q", err, spec.want)
			}
		})
	}
}

func TestIsabelleReplayResultIdentity(t *testing.T) {
	t.Parallel()

	want := "sha256:6ad5778c78667a992cca5b958ebc0764f8880115de4ac2f99f22ec6883400325"
	if got := isabelleResult()["result_digest"]; got != want {
		t.Fatalf("kernel replay digest %q, want %q", got, want)
	}
}
