package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const proofRequirement = "SEM-231"

const (
	proofLimit   = 2 << 20
	formalDir    = "specs/formal/participant-semantics"
	manifestPath = formalDir + "/participant-opacity-proof-evidence.json"
	sessionDir   = formalDir + "/isabelle"
	sessionRoot  = sessionDir + "/ROOT"
	theoryPath   = sessionDir + "/Participant_Opacity.thy"
	sessionSHA   = "9b1646b56177b1129fffe9a72d44ebf257b0695e446b215ac3eab06fbebcd87e"
	theorySHA    = "0d7d268ebabb41ce7f13d167b47e54285ccd10d53f93f0357e4d23f552ee414d"
)

type proofObject = map[string]any

type proofSession struct {
	root, theory []byte
}

func runProof(ctx context.Context, root, operation string, args []string, out io.Writer) error {
	if operation == "inputs" {
		return proofInputs(ctx, root, args, out)
	}
	if operation != "check" {
		return usageError("unknown proof command")
	}
	var only bool
	var sourceRecord, sourceSHA, output string
	if err := options(operation, args, func(flags *flag.FlagSet) {
		flags.BoolVar(&only, "manifest-only", false, "validate inputs without starting the prover")
		flags.StringVar(&sourceRecord, "build-record", "", "verified Go build input record")
		flags.StringVar(&sourceSHA, "build-record-sha256", "", "expected digest from the approved build")
		flags.StringVar(&output, "output", "", "path for the completed replay record")
	}); err != nil {
		return err
	}
	if err := validateRecordOptions(only, sourceRecord, sourceSHA, output); err != nil {
		return err
	}
	repo, err := os.OpenRoot(root)
	if err != nil {
		return refusal("participant-opacity proof manifest is invalid")
	}
	defer func() { _ = repo.Close() }()
	manifest, err := proofJSON(repo, manifestPath)
	if err != nil {
		return refusal("participant-opacity proof manifest is invalid")
	}
	session, err := validateProof(root, repo, manifest)
	if err != nil {
		return err
	}
	if !only {
		if replayErr := completeProof(ctx, root, repo, manifest, session, proofRecordOptions{sourceRecord, sourceSHA, output}); replayErr != nil {
			return replayErr
		}
	}
	_, err = fmt.Fprintln(out, "participant-opacity-proof: verified")
	return err
}

func validateRecordOptions(only bool, source, digest, output string) error {
	if source == "" && digest == "" && output == "" {
		return nil
	}
	if only || source == "" || output == "" || !digestPattern.MatchString(digest) {
		return usageError("use --build-record, --build-record-sha256 and --output together with replay")
	}
	return nil
}

func validateProof(root string, repo *os.Root, manifest proofObject) (proofSession, error) {
	if err := checkProofIdentity(manifest); err != nil {
		return proofSession{}, err
	}
	for _, check := range []func() error{
		func() error { return verifyClaims(repo, manifest) },
		func() error { return verifyBindings(repo, manifest) },
		func() error { return verifyToolchain(root, repo, manifest["toolchain"]) },
		func() error { return verifyReproduction(manifest["independent_reproduction"]) },
	} {
		if err := check(); err != nil {
			return proofSession{}, err
		}
	}
	return verifySession(repo, manifest)
}

func checkProofIdentity(manifest proofObject) error {
	if !sameKeys(manifest, "schema_version", "evidence_id", "requirements", "taxonomy", "profiles",
		"semantic_sources", "dependencies", "assumptions", "positive_theorems", "supporting_theorems",
		"negative_theorems", "toolchain", "session", "independent_reproduction", "limitations", "explicit_non_claims") {
		return refusal("participant-opacity proof manifest has an open or incomplete shape")
	}
	if manifest["schema_version"] != "participant-opacity-proof-evidence/repo-v1" ||
		manifest["evidence_id"] != "participant-opacity-proof:sem-231/rev1" ||
		!equalProofJSON(manifest["requirements"], texts("ASR-535", proofRequirement)) {
		return refusal("proof evidence identity or requirements drifted")
	}
	if len(items(manifest["limitations"])) == 0 || len(items(manifest["explicit_non_claims"])) == 0 {
		return refusal("proof boundaries are incomplete")
	}
	return nil
}

func equalProofJSON(left, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

func sameKeys(object proofObject, keys ...string) bool {
	if len(object) != len(keys) {
		return false
	}
	for _, key := range keys {
		if _, ok := object[key]; !ok {
			return false
		}
	}
	return true
}

func object(value any) proofObject {
	typed, _ := value.(proofObject)
	return typed
}

func items(value any) []any {
	typed, _ := value.([]any)
	return typed
}

func text(value any) string {
	typed, _ := value.(string)
	return typed
}

func texts(values ...string) []any {
	list := make([]any, len(values))
	for i, value := range values {
		list[i] = value
	}
	return list
}

func insideRepo(path string) bool {
	return path != "" && filepath.IsLocal(path) && !strings.ContainsAny(path, "\\\x00") &&
		!slices.Contains(strings.Split(path, "/"), "..") && !slices.Contains(strings.Split(path, "/"), ".secrets")
}

func openProofFile(repo *os.Root, path string) (*os.File, error) {
	if !insideRepo(path) {
		return nil, refusal("proof evidence contains an unsafe repository path")
	}
	file, err := repo.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, refusal("proof evidence references a missing or unsafe repository file")
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, refusal("proof evidence references a missing or unsafe repository file")
	}
	return file, nil
}

func proofFile(repo *os.Root, path string) ([]byte, error) {
	file, err := openProofFile(repo, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return readLimited(file, proofLimit)
}

func proofJSON(repo *os.Root, path string) (proofObject, error) {
	data, err := proofFile(repo, path)
	if err != nil {
		return nil, err
	}
	value, err := ingress.Parse(data, ingress.Limits{MaxBytes: proofLimit}, ingress.Object)
	if err != nil {
		return nil, err
	}
	return object(value), nil
}

func verifyBindings(repo *os.Root, manifest proofObject) error {
	requirements := map[string]bool{"SEM-230": false, proofRequirement: false}
	for _, value := range items(manifest["semantic_sources"]) {
		entry := object(value)
		key := text(entry["requirement"])
		seen, known := requirements[key]
		if !sameKeys(entry, "requirement", "revision", "path") || !known || seen {
			return refusal("proof evidence semantic sources do not cover SEM-230 and SEM-231")
		}
		requirements[key] = true
		if err := checkReadable(repo, text(entry["path"])); err != nil {
			return err
		}
	}
	if !requirements["SEM-230"] || !requirements[proofRequirement] {
		return refusal("proof evidence must bind SEM-230 and SEM-231 sources")
	}
	return verifyDependencies(repo, manifest["dependencies"])
}

func checkReadable(repo *os.Root, path string) error {
	file, err := openProofFile(repo, path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	var first [1]byte
	if _, err := file.Read(first[:]); err != nil && err != io.EOF {
		return refusal("proof evidence references an unreadable repository file")
	}
	return nil
}

func verifyDependencies(repo *os.Root, raw any) error {
	seen := map[string]bool{"810": false, "961": false, "962": false}
	for _, value := range items(raw) {
		entry := object(value)
		issue, _ := entry["issue"].(json.Number)
		number, _ := issue.Float64()
		key := fmt.Sprintf("%g", number)
		if _, known := seen[key]; !known || !sameKeys(entry, "issue", "artifact_revision", "path", "evidence_boundary") {
			return refusal("proof evidence dependency set is incomplete")
		}
		seen[key] = true
		if err := checkReadable(repo, text(entry["path"])); err != nil {
			return err
		}
	}
	if !seen["810"] || !seen["961"] || !seen["962"] {
		return refusal("proof evidence dependency set is incomplete")
	}
	return nil
}

func checkedSession(root string) (proofSession, error) {
	repo, err := os.OpenRoot(root)
	if err != nil {
		return proofSession{}, refusal("the fixed Isabelle session root is unavailable")
	}
	defer func() { _ = repo.Close() }()
	return readSession(repo)
}

func readSession(repo *os.Root) (proofSession, error) {
	root, err := proofFile(repo, sessionRoot)
	if err != nil || !utf8.Valid(root) {
		return proofSession{}, refusal("proof session source is unreadable or not UTF-8")
	}
	theory, err := proofFile(repo, theoryPath)
	if err != nil || !utf8.Valid(theory) {
		return proofSession{}, refusal("proof session source is unreadable or not UTF-8")
	}
	return proofSession{root: root, theory: theory}, nil
}

func forbiddenFeatures() []string {
	return []string{"axiomatization", "axioms", "nitpick", "oops", "oracle", "quick_and_dirty", "skip_proofs", "sorry"}
}

func verifySession(repo *os.Root, manifest proofObject) (proofSession, error) {
	expected := proofObject{
		"session_id": sessionID, "root_path": sessionRoot, "theory_path": theoryPath, "imports": texts("Main"),
		"forbidden_features": texts(forbiddenFeatures()...), "generated_artifacts": texts(),
	}
	if !equalProofJSON(expected, manifest["session"]) {
		return proofSession{}, refusal("proof session declaration drifted")
	}
	session, err := readSession(repo)
	if err != nil {
		return proofSession{}, err
	}
	if !strings.Contains(string(session.root), "session Participant_Opacity = HOL +") {
		return proofSession{}, refusal("proof session root does not bind the fixed HOL session")
	}
	if !regexp.MustCompile(`theory\s+Participant_Opacity\s+imports\s+Main\s+begin`).Match(session.theory) {
		return proofSession{}, refusal("proof theory does not import exactly Isabelle/HOL Main")
	}
	if err := verifyTheoremInventory(manifest, session.theory); err != nil {
		return proofSession{}, err
	}
	if bytesDigest(session.root) != sessionSHA || bytesDigest(session.theory) != theorySHA {
		return proofSession{}, refusal("proof session differs from the reviewed Isabelle sources")
	}
	return session, nil
}
