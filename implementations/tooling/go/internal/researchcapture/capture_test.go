package researchcapture

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	testCaptureCheckout = "../../../../.."
	testCoverageFamily  = "specification-coverage"
	testCoverageFolder  = "docs/research/" + testCoverageFamily
	testCoverageBundle  = "bundles/raes-standardized-specification-coverage-issue-1366-sync-v75.json"
	testCoverageRecord  = "capture-c67d8e3146e3f4a1074969de7aa218938eee88b74c4a7e44d43b3e811cf085aa"
	testFormalFamily    = "formal-semantic-validation"
	testFormalFolder    = "docs/research/" + testFormalFamily
	testFormalBundle    = "bundles/retest-v76.json"
	testFormalRecord    = "capture-065e2d0ebff669ec30fb2b1717c311b4193ec26d4451a1bbf67881aa8ff4989e"
)

func TestCaptureIdentityMatchesReference(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ file, identity string }{
		{testCoverageFolder + "/" + testCoverageBundle, testCoverageRecord},
		{testFormalFolder + "/" + testFormalBundle, testFormalRecord},
	} {
		t.Run(test.identity, func(t *testing.T) {
			manifest := readCaptureObject(t, testCaptureCheckout, test.file)
			manifest["revision"] = "new-location"
			manifest["snapshot_path"] = "new/snapshot.json"
			manifest["analysis_path"] = "new/analysis.json"
			if got, err := captureIdentity(manifest); err != nil || got != test.identity {
				t.Fatalf("captureIdentity = %q, %v; want %q", got, err, test.identity)
			}
			manifest["snapshot_sha256"] = strings.Repeat("0", sha256.Size*2)
			if got, err := captureIdentity(manifest); err != nil || got == test.identity {
				t.Fatalf("changed pin gave original identity or error: %q, %v", got, err)
			}
		})
	}
}

func TestNormalizeAnalysisChangesOnlyExactSnapshotReference(t *testing.T) {
	t.Parallel()

	input := []byte(`{"claim":{"evidence_artifacts":["prepared.json","other/prepared.json","prepared.json.bak"]},"value":"é"}`)
	want := "{\n  \"claim\": {\n    \"evidence_artifacts\": [\n      \"@snapshot\",\n      \"other/prepared.json\",\n      \"prepared.json.bak\"\n    ]\n  },\n  \"value\": \"\\u00e9\"\n}\n"
	got, err := normalizeAnalysis(input, "prepared.json")
	if err != nil || string(got) != want {
		t.Fatalf("normalizeAnalysis = %q, %v; want %q", got, err, want)
	}
	for _, input := range []string{"[]", `{"claim":{},"claim":{}}`, `{"claim":`} {
		if _, err := normalizeAnalysis([]byte(input), "prepared.json"); err == nil {
			t.Errorf("analysis ingress accepted %q", input)
		}
	}
}

func TestRecordPreservesHistoryAndRecoversMissingReceipt(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ family, bundle, identity string }{
		{testCoverageFamily, testCoverageBundle, testCoverageRecord},
		{testFormalFamily, testFormalBundle, testFormalRecord},
	} {
		t.Run(test.family, func(t *testing.T) {
			root, family := newCaptureTestRoot(t, test.family)
			folder := "docs/research/" + family
			template := folder + "/" + test.bundle
			target := path.Join(folder, "captures", test.identity, "manifest.json")
			receipt := path.Join(folder, "capture-records", test.identity+".json")
			before := captureGuardedFiles(t, root, folder, target, receipt)
			args := []string{"record", family, "--template", template}
			if got := captureSuccess(t, root, args...); got != target {
				t.Fatalf("record printed %q, want %q", got, target)
			}

			if err := os.Remove(filepath.Join(root, filepath.FromSlash(receipt))); err != nil {
				t.Fatal(err)
			}
			captureRefused(t, root, "verify", family)
			if got := captureSuccess(t, root, args...); got != target {
				t.Fatalf("retry printed %q, want %q", got, target)
			}
			if after := captureGuardedFiles(t, root, folder, target, receipt); !cmp.Equal(before, after) {
				t.Fatal("record or receipt-only recovery changed the retained bytes")
			}
			captureSuccess(t, root, "verify", family)
		})
	}
}

func captureGuardedFiles(t *testing.T, root, folder, target, receipt string) map[string]string {
	t.Helper()

	captureDirectory := path.Dir(target)
	paths := []string{
		path.Join(folder, "bundle-manifest.json"),
		path.Join(folder, "published-history.json"),
		target,
		path.Join(captureDirectory, "snapshot.json"),
		path.Join(captureDirectory, "analysis.json"),
		receipt,
	}
	pins := make(map[string]string, len(paths))
	for _, file := range paths {
		pins[file] = testFileDigest(readCaptureFile(t, root, file))
	}
	return pins
}

func TestRecordRetriesWithAnEmptySiblingDirectory(t *testing.T) {
	t.Parallel()

	root, family := newCaptureTestRoot(t, testFormalFamily)
	template := testFormalFolder + "/" + testFormalBundle
	target := path.Join(testFormalFolder, "captures", testFormalRecord, manifestFile)
	receipt := path.Join(testFormalFolder, "capture-records", testFormalRecord+".json")
	before := captureGuardedFiles(t, root, testFormalFolder, target, receipt)
	siblingPath := path.Join(testFormalFolder, "captures", "capture-"+strings.Repeat("0", sha256.Size*2))
	sibling := filepath.Join(root, filepath.FromSlash(siblingPath))
	if err := os.Mkdir(sibling, 0o700); err != nil {
		t.Fatal(err)
	}

	record := []string{"record", family, "--template", template}
	if got := captureSuccess(t, root, record...); got != target {
		t.Fatalf("record returned %q; want %q", got, target)
	}
	if python := os.Getenv(referencePython); python != "" {
		if got := referenceCapture(t, python, "record", root, family, template, "", ""); got != target {
			t.Fatalf("Python record returned %q; want %q", got, target)
		}
	}
	if diff := cmp.Diff(before, captureGuardedFiles(t, root, testFormalFolder, target, receipt)); diff != "" {
		t.Fatalf("retry changed retained files (-before +after):\n%s", diff)
	}
	if entries, err := os.ReadDir(sibling); err != nil || len(entries) != 0 {
		t.Fatalf("retry changed the empty directory: %v, %v", entries, err)
	}
	captureRefused(t, root, "verify", family)

	// A nonempty partial sibling remains invalid.
	writeCaptureFile(t, root, path.Join(siblingPath, snapshotFile), []byte("{}"))
	captureRefused(t, root, record...)
	if err := os.Remove(filepath.Join(sibling, snapshotFile)); err != nil {
		t.Fatal(err)
	}

	// An empty directory at a retained target is still missing required evidence.
	targetDir := filepath.Join(root, filepath.FromSlash(path.Dir(target)))
	if err := os.RemoveAll(targetDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(targetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := captureRefused(t, root, record...); got != "capture retention requires every recorded manifest" {
		t.Fatalf("record refused for the wrong reason: %q", got)
	}
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(receipt))); err != nil {
		t.Fatal(err)
	}
	if got := captureRefused(t, root, record...); got != "an immutable capture identity already contains different bytes" {
		t.Fatalf("record refused for the wrong reason: %q", got)
	}
}

func TestCaptureRejectsAlteredInventory(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, file string }{
		{"published-history", testCoverageFolder + "/published-history.json"},
		{"published-manifest", testCoverageFolder + "/" + testCoverageBundle},
		{"retention-receipt", testCoverageFolder + "/capture-records/" + testCoverageRecord + ".json"},
		{"capture-manifest", testCoverageFolder + "/captures/" + testCoverageRecord + "/manifest.json"},
		{"snapshot-pin", testCoverageFolder + "/captures/" + testCoverageRecord + "/snapshot.json"},
		{"analysis-pin", testCoverageFolder + "/captures/" + testCoverageRecord + "/analysis.json"},
		{"protocol-pin", testCoverageFolder + "/protocol-v1.json"},
		{"corpus-pin", testFormalFolder + "/corpus/manifest-v4.json"},
	} {
		t.Run(test.name, func(t *testing.T) {
			family := testCoverageFamily
			if strings.HasPrefix(test.file, testFormalFolder+"/") {
				family = testFormalFamily
			}
			root, _ := newCaptureTestRoot(t, family)
			original := readCaptureFile(t, root, test.file)
			changed := append(bytes.Clone(original), '\n')
			if test.name == "retention-receipt" {
				receipt := readCaptureObject(t, root, test.file)
				receipt["capture_sha256"] = strings.Repeat("0", sha256.Size*2)
				var err error
				changed, err = json.Marshal(receipt)
				if err != nil {
					t.Fatal(err)
				}
			}
			writeCaptureFile(t, root, test.file, changed)
			captureRefused(t, root, "verify", family)
		})
	}
}

func TestCaptureRejectsUnboundPreparedInput(t *testing.T) {
	t.Parallel()

	root, family := newCaptureTestRoot(t, testCoverageFamily)
	snapshot := "prepared/snapshot.json"
	analysis := "prepared/analysis.json"
	writeCaptureFile(t, root, snapshot, []byte(`{}`))
	writeCaptureFile(t, root, analysis, []byte(`{}`))
	template := testCoverageFolder + "/" + testCoverageBundle
	record := []string{"record", family, "--template", template}
	captureRefused(t, root, append(slices.Clone(record), "--snapshot", snapshot)...)
	captureRefused(t, root, append(slices.Clone(record), "--snapshot", "../snapshot.json", "--analysis", analysis)...)
	captureRefused(t, root, append(slices.Clone(record), "--artifact", "unknown=prepared/snapshot.json")...)
	writeCaptureFile(t, root, snapshot, []byte(`{"source_state":{"profile":"go-reference-source/v1"}}`))
	captureRefused(t, root, append(slices.Clone(record), "--snapshot", snapshot, "--analysis", analysis)...)
}

func TestCaptureRequiresFormalCorpusPin(t *testing.T) {
	t.Parallel()

	root, _ := newCaptureTestRoot(t, testFormalFamily)
	store := newCaptureLimitStore(t, root)
	store.family, _ = evidenceFamily(testFormalFamily)
	template := path.Join("docs/research", testFormalFamily, testFormalBundle)
	manifest := readCaptureObject(t, root, template)
	if err := store.checkPins(captureRecord{path: template, manifest: manifest}); err != nil {
		t.Fatal(err)
	}
	delete(manifest, "corpus_path")
	delete(manifest, "corpus_sha256")
	if err := store.checkPins(captureRecord{path: template, manifest: manifest}); err == nil {
		t.Fatal("formal capture accepted without the corpus path and digest")
	}
	manifest = readCaptureObject(t, root, template)
	protocol := text(manifest["protocol_path"])
	bad := []byte("{")
	writeCaptureFile(t, root, protocol, bad)
	manifest["protocol_sha256"] = testFileDigest(bad)
	if err := store.checkPins(captureRecord{path: template, manifest: manifest}); err == nil {
		t.Fatal("formal capture accepted a matching digest for malformed protocol JSON")
	}
}

func TestCaptureRejectsDeletionOfPreviouslyCommittedPair(t *testing.T) {
	t.Parallel()

	root, _ := newCaptureTestRoot(t, testCoverageFamily)
	template := path.Join(testCoverageFolder, testCoverageBundle)
	captureGit(t, root, "init", "--initial-branch=dev", "--quiet")
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record capture fixtures")
	target := captureSuccess(t, root, "record", testCoverageFamily, "--template", template)
	identity := path.Base(path.Dir(target))
	receipt := path.Join(testCoverageFolder, "capture-records", identity+".json")
	captureSuccess(t, root, "verify", testCoverageFamily)
	captureGit(t, root, "rm", "-r", "--", path.Dir(target), receipt)
	captureGit(t, root, "commit", "--quiet", "-m", "Remove the retained pair in the test checkout")
	if got := captureRefused(t, root, "verify", testCoverageFamily); got != "previously committed captures and their receipts must be retained" {
		t.Fatalf("committed pair deletion was refused for the wrong reason: %q", got)
	}
}

func TestCapturePinsReplacementArtifact(t *testing.T) {
	t.Parallel()

	const template = testFormalFolder + "/" + testFormalBundle
	const artifactID = "finite-domain-satisfiable-v2-evidence"
	const replacement = testFormalFolder + "/evidence/fresh.json"
	const preparedSnapshot = "prepared-snapshot.json"
	const preparedAnalysis = "prepared-analysis.json"
	root, family := newCaptureTestRoot(t, testFormalFamily)
	original := readCaptureFile(t, root, template)
	manifest := readCaptureObject(t, root, template)
	replacementBytes := []byte("{\"fresh\": true}\n")
	writeCaptureFile(t, root, replacement, replacementBytes)
	writeCaptureFile(t, root, preparedSnapshot, readCaptureFile(t, root, text(manifest["snapshot_path"])))
	writeCaptureFile(t, root, preparedAnalysis, readCaptureFile(t, root, text(manifest["analysis_path"])))

	record := []string{"record", family, "--template", template, "--artifact", artifactID + "=" + replacement}
	captureRefused(t, root, record...)
	target := captureSuccess(t, root, append(record, "--snapshot", preparedSnapshot, "--analysis", preparedAnalysis)...)
	captured := readCaptureObject(t, root, target)

	wantArtifacts := values(manifest["artifacts"])
	pinned := false
	for _, entry := range wantArtifacts {
		pin := object(entry)
		if pin["artifact_id"] == artifactID {
			pinned = true
			pin["path"] = replacement
			pin["sha256"] = testFileDigest(replacementBytes)
		}
	}
	if diff := cmp.Diff(wantArtifacts, values(captured["artifacts"])); !pinned || diff != "" {
		t.Fatalf("replacement pins differed from expected (-want +got):\n%s", diff)
	}
	identity, err := captureIdentity(captured)
	if err != nil || captured["revision"] != identity || path.Base(path.Dir(target)) != identity {
		t.Fatalf("replacement manifest has an invalid identity: %q, %v", identity, err)
	}
	if !bytes.Equal(original, readCaptureFile(t, root, template)) {
		t.Fatal("record changed the template bytes")
	}

	captureSuccess(t, root, "verify", family)
	writeCaptureFile(t, root, replacement, []byte("{\"fresh\": false}\n"))
	captureRefused(t, root, "verify", family)
}

func TestCaptureRejectsInvalidReplacementArtifacts(t *testing.T) {
	t.Parallel()

	const template = testFormalFolder + "/" + testFormalBundle
	const artifactID = "finite-domain-satisfiable-v2-evidence"
	root, family := newCaptureTestRoot(t, testFormalFamily)
	manifest := readCaptureObject(t, root, template)
	snapshot, analysis := text(manifest["snapshot_path"]), text(manifest["analysis_path"])
	artifactPath := text(object(values(manifest["artifacts"])[0])["path"])
	python := os.Getenv(referencePython)
	for _, invalid := range []struct{ name, argument, message string }{
		{"unknown ID", "unknown=" + artifactPath, "a replacement artifact must name one unique template artifact"},
		{"outside checkout", artifactID + "=../outside.json", "replacement artifact path is unsafe, missing, or oversized"},
		{"missing file", artifactID + "=" + testFormalFolder + "/evidence/missing.json", "replacement artifact path is unsafe, missing, or oversized"},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			if got := captureRefused(t, root, "record", family, "--template", template,
				"--snapshot", snapshot, "--analysis", analysis, "--artifact", invalid.argument); got != invalid.message {
				t.Fatalf("Go refused for the wrong reason: %q", got)
			}
			if python != "" {
				if got := referenceCapture(t, python, "artifact-refusal", root, family,
					template, snapshot, analysis, invalid.argument); got != invalid.message {
					t.Fatalf("Python refused for the wrong reason: %q", got)
				}
			}
		})
	}
}

func TestCapturePublicationRequiresCleanDevAndUsesLiveSource(t *testing.T) {
	t.Parallel()

	root, family := newCaptureTestRoot(t, testCoverageFamily)
	digest := writePythonSourceFixture(t, root)
	captureGit(t, root, "init", "--initial-branch=dev", "--quiet")
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record capture fixture base")
	base := captureGit(t, root, "rev-parse", "HEAD")

	target := recordCapturePublicationFixture(t, root, family, digest, base)
	before := readCaptureFile(t, root, target)
	captureRefused(t, root, "publish", family)
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record source-bound fixture")

	captureGit(t, root, "checkout", "--quiet", "-b", "feature")
	captureRefused(t, root, "publish", family)
	captureGit(t, root, "checkout", "--quiet", "--detach")
	captureRefused(t, root, "publish", family)
	captureGit(t, root, "checkout", "--quiet", "dev")

	want := path.Join(testCoverageFolder, "publications", "v76.json")
	if got := captureSuccess(t, root, "publish", family); got != want {
		t.Fatalf("publish printed %q, want %q", got, want)
	}
	assertCapturePublication(t, root, want, target, before)

	captureGit(t, root, "add", want)
	captureGit(t, root, "commit", "--quiet", "-m", "Retain fixture receipt")
	if got := captureSuccess(t, root, "publish", family); got != want {
		t.Fatalf("publish retry printed %q, want %q", got, want)
	}
	writeCaptureFile(t, root, "implementations/python/packages/fixture.py", []byte("fixture = 2\n"))
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Change input source")
	captureRefused(t, root, "publish", family)
	assertCapturePublication(t, root, want, target, before)
}

func TestCapturePublicationRefusesEqualDatesWithDifferentPins(t *testing.T) {
	t.Parallel()

	root, family := newCaptureTestRoot(t, testCoverageFamily)
	digest := writePythonSourceFixture(t, root)
	captureGit(t, root, "init", "--initial-branch=dev", "--quiet")
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record capture fixture base")
	base := captureGit(t, root, "rev-parse", "HEAD")
	recordCapturePublicationFixture(t, root, family, digest, base)
	recordDifferentAnalysis(t, root, family, testCoverageFolder+"/"+testCoverageBundle, "prepared-snapshot.json", "prepared-analysis.json")
	if message := captureRefused(t, root, "publish", family); message != "current research capture is ambiguous" {
		t.Fatalf("publish refused for the wrong reason: %q", message)
	}
	if python := os.Getenv(referencePython); python != "" {
		if message := referenceCapture(t, python, "publish-refusal", root, family); message != "current research capture is ambiguous" {
			t.Fatalf("Python refused for the wrong reason: %q", message)
		}
	}
	if _, err := os.Stat(filepath.Join(root, testCoverageFolder, "publications", "v76.json")); !os.IsNotExist(err) {
		t.Fatalf("ambiguous capture allocated a receipt or failed to check it: %v", err)
	}
}

func recordDifferentAnalysis(t *testing.T, root, family, template, snapshot, analysis string) {
	t.Helper()
	changed := readCaptureObject(t, root, analysis)
	changed["fixture_note"] = "different analysis pins at the same instant"
	writeCaptureFile(t, root, analysis, mustFixtureJSON(t, changed))
	captureSuccess(t, root, "record", family, "--template", template, "--snapshot", snapshot, "--analysis", analysis)
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record a second observation with the same timestamp")
}

func TestCaptureDoesNotReportOutputFailuresAsRefusals(t *testing.T) {
	t.Parallel()

	root, family := newCaptureTestRoot(t, testCoverageFamily)
	var stderr bytes.Buffer
	status := run(t.Context(), []string{"--repo-root", root, "record", family,
		"--template", testCoverageFolder + "/" + testCoverageBundle}, rejectedOutput{}, &stderr)
	if status != 70 || strings.TrimSpace(stderr.String()) != "researchcapture: the operation could not complete" {
		t.Fatalf("record returned %d and %q; want an internal failure", status, &stderr)
	}
}

type rejectedOutput struct{}

func (rejectedOutput) Write([]byte) (int, error) { return 0, errors.New("seeded output failure") }

func recordCapturePublicationFixture(t *testing.T, root, family, digest, base string) string {
	t.Helper()

	const snapshotFile = "prepared-snapshot.json"
	const analysisFile = "prepared-analysis.json"
	template := testCoverageFolder + "/" + testCoverageBundle
	record := readCaptureObject(t, root, template)
	snapshotPath, ok := record["snapshot_path"].(string)
	if !ok {
		t.Fatal("snapshot path is missing from fixture template")
	}
	analysisPath, ok := record["analysis_path"].(string)
	if !ok {
		t.Fatal("analysis path is missing from fixture template")
	}
	snapshot := readCaptureObject(t, root, snapshotPath)
	snapshot["source_state"] = map[string]string{
		"profile": "python-reference-source/v2", "base_revision": base, "checkout_state": "clean", "implementation_digest": digest,
	}
	snapshot["captured_at"] = "2026-03-01T00:00:00Z"
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	writeCaptureFile(t, root, snapshotFile, raw)
	writeCaptureFile(t, root, analysisFile, readCaptureFile(t, root, analysisPath))
	return captureSuccess(t, root, "record", family, "--template", template, "--snapshot", snapshotFile, "--analysis", analysisFile)
}

func assertCapturePublication(t *testing.T, root, receipt, target string, original []byte) {
	t.Helper()

	want := map[string]any{"revision": "76.0.0", "capture_path": target, "capture_sha256": testFileDigest(original)}
	if got := readCaptureObject(t, root, receipt); !cmp.Equal(got, want) {
		t.Fatalf("publication receipt = %v; want %v", got, want)
	}
	if !bytes.Equal(original, readCaptureFile(t, root, target)) {
		t.Fatal("publication changed the capture manifest")
	}
}

func writePythonSourceFixture(t *testing.T, root string) string {
	t.Helper()

	pins := [][2]string{}
	for _, file := range []struct{ path, contents string }{
		{"implementations/python/packages/fixture.py", "fixture = 1\n"},
		{"implementations/python/pyproject.toml", "[project]\nname = \"fixture\"\n"},
		{"implementations/python/uv.lock", "version = 1\n"},
	} {
		data := []byte(file.contents)
		writeCaptureFile(t, root, file.path, data)
		pins = append(pins, [2]string{file.path, testFileDigest(data)})
	}
	raw, err := json.Marshal(pins)
	if err != nil {
		t.Fatal(err)
	}
	return testFileDigest(raw)
}

func captureGit(t *testing.T, root string, args ...string) string {
	t.Helper()

	options := []string{"-C", root, "-c", "user.name=Capture Test", "-c", "user.email=capture-test@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}
	command := exec.CommandContext(t.Context(), "/usr/bin/git", append(options, args...)...) // #nosec G204 -- Fixed test Git commands on a temporary checkout.
	command.Env = []string{"PATH=/usr/bin", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func newCaptureTestRoot(t *testing.T, family string) (string, string) {
	t.Helper()

	root := t.TempDir()
	folder := filepath.Join("docs", "research", family)
	if err := os.CopyFS(filepath.Join(root, folder), os.DirFS(filepath.Join(testCaptureCheckout, folder))); err != nil {
		t.Fatal(err)
	}
	writeCaptureFile(t, root, ".gitignore", []byte("/.cache/\n"))
	return root, family
}

func readCaptureObject(t *testing.T, root, name string) map[string]any {
	t.Helper()

	var data map[string]any
	if err := json.Unmarshal(readCaptureFile(t, root, name), &data); err != nil {
		t.Fatal(err)
	}
	return data
}

func readCaptureFile(t *testing.T, root, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name))) // #nosec G304 G703 -- Tests read their repository fixtures or temporary checkout.
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeCaptureFile(t *testing.T, root, name string, data []byte) {
	t.Helper()

	location := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(location), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(location, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func testFileDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func captureSuccess(t *testing.T, root string, args ...string) string {
	t.Helper()

	var stdout, stderr bytes.Buffer
	if status := run(t.Context(), append([]string{"--repo-root", root}, args...), &stdout, &stderr); status != 0 {
		t.Fatalf("%v = %d, stdout %q, stderr %q; want success", args, status, &stdout, &stderr)
	}
	return strings.TrimSpace(stdout.String())
}

func captureRefused(t *testing.T, root string, args ...string) string {
	t.Helper()

	var stdout, stderr bytes.Buffer
	status := run(t.Context(), append([]string{"--repo-root", root}, args...), &stdout, &stderr)
	if status != 1 || strings.Contains(stdout.String(), "publications/") {
		t.Fatalf("%v = %d, stdout %q, stderr %q; want refusal 1", args, status, &stdout, &stderr)
	}
	return strings.TrimSpace(stderr.String())
}
