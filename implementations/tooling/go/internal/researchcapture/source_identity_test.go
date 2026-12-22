package researchcapture

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRecordedSourceIdentityKeepsTheHistoricalBoundary(t *testing.T) {
	t.Parallel()
	for _, spec := range recordedSourceCases() {
		t.Run(spec.name, func(t *testing.T) {
			if got := RecordedSourceValid([]byte(spec.input)); got != spec.valid {
				t.Fatalf("recorded source valid = %t, want %t", got, spec.valid)
			}
		})
	}
	t.Run("Go repository identities", checkRecordedGoRepositoryIdentities)
}

type recordedSourceCase struct {
	name, input string
	valid       bool
}

func recordedSourceCases() []recordedSourceCase {
	valid := `{"profile":"python-reference-source/v2","base_revision":"` + strings.Repeat("a", 40) + `","checkout_state":"modified","implementation_digest":"` + strings.Repeat("b", 64) + `"}`
	return []recordedSourceCase{
		{"recorded", valid, true},
		{"legacy", strings.Replace(valid, "/v2", "/v1", 1), true},
		{"unknown-profile", strings.Replace(valid, "python-reference-source", "other", 1), false},
		{"invalid-commit", strings.Replace(valid, strings.Repeat("a", 40), "branch-name", 1), false},
		{"invalid-digest", strings.Replace(valid, strings.Repeat("b", 64), "old", 1), false},
		{"invalid-posture", strings.Replace(valid, "modified", "unknown", 1), false},
		{"unknown-member", strings.TrimSuffix(valid, "}") + `,"current":true}`, false},
		{"duplicate", strings.TrimSuffix(valid, "}") + `,"profile":"python-reference-source/v2"}`, false},
		{"missing", `null`, false},
	}
}

func checkRecordedGoRepositoryIdentities(t *testing.T) {
	t.Helper()
	store := openRetainedStore(t, t.TempDir(), testFormalFamily)
	const name = "implementations/go/source.go"
	data := []byte("package source\n")
	writeCaptureFile(t, store.root, name, data)
	for _, repository := range []string{"OpenRAE/sdl", "OpenRAE/rae", "OpenRAE/runtime", "foreign/sdl"} {
		t.Run(repository, func(t *testing.T) {
			checkRecordedGoRepositoryIdentity(t, store, repository, name, data)
		})
	}
}

func checkRecordedGoRepositoryIdentity(t *testing.T, store evidenceStore, repository, name string, data []byte) {
	t.Helper()
	revision := strings.Repeat("a", 40)
	body, err := canonical([2]any{[][3]string{{repository, name, digest(data)}}, [][5]string{}}, false)
	if err != nil {
		t.Fatal(err)
	}
	state := document{profileField: goProfile, "source_repository": repository, "base_revision": revision,
		"checkout_state": checkoutModified, "implementation_digest": digest(body),
		"sources": []any{document{repositoryField: repository, "commit": revision, pathField: name, sha256Field: digest(data)}}}
	raw, err := canonical(state, false)
	if err != nil {
		t.Fatal(err)
	}
	recorded := repository == "OpenRAE/sdl" || repository == "OpenRAE/rae"
	if RecordedSourceValid(raw) != recorded {
		t.Fatal("wrong recorded repository identity")
	}
	if store.matchesSource(t.Context(), state, goProfile, "", true) != (repository == "OpenRAE/sdl") {
		t.Fatal("wrong current repository identity")
	}
	inventory := document{versionField: json.Number("1"), producerSHAField: digest(nil), "source_state_sha256": digest(raw),
		"project_files": []any{document{pathField: name, sha256Field: digest(data)}}, "module_sources": []any{}}
	if err = store.checkSourceInventory(t.Context(), inventory, state, digest(nil), "", false); (err == nil) != recorded {
		t.Fatal("wrong recorded source admission", err)
	}
	if repository == "OpenRAE/rae" {
		checkMixedRecordedRepositoryIdentity(t, store, state, inventory)
	}
}

func checkMixedRecordedRepositoryIdentity(t *testing.T, store evidenceStore, state, inventory document) {
	t.Helper()
	object(values(state["sources"])[0])[repositoryField] = "OpenRAE/sdl"
	raw, err := canonical(state, false)
	if err != nil {
		t.Fatal(err)
	}
	inventory["source_state_sha256"] = digest(raw)
	if err = store.checkSourceInventory(t.Context(), inventory, state, digest(nil), "", true); err == nil {
		t.Fatal("a mixed repository source state became current evidence")
	}
}
