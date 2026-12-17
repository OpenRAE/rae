package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/profile"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

func checkerRoot(t *testing.T) *os.Root {
	t.Helper()
	root, err := openRoot("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func TestClosedModelDomainsRejectUndeclaredValues(t *testing.T) {
	for _, doc := range []map[string]any{
		{}, {"parameters": map[string]any{}},
		{"parameters": map[string]any{"domains": map[string]any{}}},
		{"parameters": map[string]any{"domains": map[string]any{}, "visible_labels": []any{1}}},
	} {
		if _, err := readModelParameters(doc); err == nil {
			t.Fatal("invalid model parameters accepted")
		}
	}
	for _, doc := range []map[string]any{{}, {"parameters": map[string]any{}}, {"parameters": map[string]any{"domains": map[string]any{"phase": true}}}} {
		if _, err := profileDomainCounts(doc); err == nil {
			t.Fatal("invalid profile domains accepted")
		}
	}
	a, err := readProfile(checkerRoot(t), true)
	if err != nil {
		t.Fatal(err)
	}
	p, err := readModelParameters(a.doc)
	if err != nil {
		t.Fatal(err)
	}
	base := multiState{Phase: termIdle, Cut: "p0", Decision: termNone, Gate: termUnresolved, Capability: termUnresolved}
	for _, edit := range []func(*multiState){
		func(s *multiState) { s.Phase = "foreign" },
		func(s *multiState) { s.Gate = "foreign" },
		func(s *multiState) { s.HasIntent = true; s.Slot = 2 },
		func(s *multiState) { s.Count = 1; s.Ledger[0].Outcome = termNone },
	} {
		s := base
		edit(&s)
		if checkMultiDomains(graph[multiState]{States: []multiState{s}}, termConcrete, p) == nil {
			t.Fatal("undeclared model state accepted", s)
		}
	}
	if checkLedgerEntry(ledgerEntry{Input: "plain", Body: "original", Outcome: termPermit, Before: 0, After: 0, Policy: "p0"}, p) == nil {
		t.Fatal("permitted ledger entry made no history progress")
	}
	if _, err := abstractNext(singleState{Phase: "foreign"}); err == nil {
		t.Fatal("unknown abstract phase accepted")
	}
	if _, err := concreteNext(singleState{Phase: "foreign"}); err == nil {
		t.Fatal("unknown concrete phase accepted")
	}
}

func TestModelClosureRejectsDuplicateMissingAndUnreachableStates(t *testing.T) {
	next := func(s int) ([]transition[int], error) {
		if s == 0 {
			return []transition[int]{{Label: "step", Target: 1}}, nil
		}
		return nil, nil
	}
	for _, g := range []graph[int]{
		{States: []int{1}}, {States: []int{0, 0}},
		{States: []int{0, 1}, Edges: []edge{{0, "wrong", 1}}},
		{States: []int{0, 1}, Edges: []edge{{0, "step", 1}, {0, "step", 1}}},
		{States: []int{0, 1, 2}, Edges: []edge{{0, "step", 1}}},
	} {
		if closure(g, 0, next) == nil {
			t.Fatal("incomplete closure accepted", g)
		}
	}
	failure := errors.New("successor unavailable")
	failing := func(int) ([]transition[int], error) { return nil, failure }
	if !errors.Is(closure(graph[int]{States: []int{0}}, 0, failing), failure) {
		t.Fatal("successor error hidden")
	}
	if _, err := enumerate(t.Context(), 0, failing, func(int) string { return "0" }, 2); !errors.Is(err, failure) {
		t.Fatal("enumeration error hidden")
	}
}

func TestFormulaFailureBoundariesPreserveOrderedEvidence(t *testing.T) {
	for _, text := range []string{"true &&", "true ||", "(true", "!", "<tau*>", strings.Repeat("true || ", 260) + "true"} {
		if _, err := parseFormula([]byte(text)); err == nil {
			t.Fatal("invalid or over-budget formula accepted")
		}
	}
	for _, pair := range [][2][]byte{{[]byte("invalid"), formulaRight()}, {formulaLeft(), []byte("invalid")}} {
		if _, err := checkFormula(pair[0], pair[1], []byte("<crossing.decision.deny>true")); err == nil {
			t.Fatal("invalid witness graph accepted")
		}
		if checkDivergence(pair[0], pair[1], divergence{}) == nil {
			t.Fatal("invalid divergence graph accepted")
		}
	}
	if _, err := divergenceWitness(formulaRight()); err == nil {
		t.Fatal("an acyclic internal edge became divergence")
	}
	if _, err := divergenceWitness([]byte("invalid")); err == nil {
		t.Fatal("malformed divergence model accepted")
	}
	left := []byte("des (0, 0, 2)\n")
	right := []byte("des (0, 1, 2)\n(0,\"internal\",1)\n")
	if checkDivergence(left, right, divergence{Cycle: []edge{{0, termInternal, 1}}}) == nil {
		t.Fatal("an open internal path became a cycle")
	}
	f := formulaGraph{graph: autGraph{States: 1}, reverse: map[string]map[int][]int{}, work: 2000000}
	if _, err := f.predecessors(termTau, []bool{true}); err == nil {
		t.Fatal("work budget ignored")
	}
	if _, err := f.evaluate(&formula{op: termTrue}, 65); err == nil {
		t.Fatal("evaluation depth budget ignored")
	}
}

func TestProfileAndCountBindingsRejectSubstitution(t *testing.T) {
	root := checkerRoot(t)
	a, err := readProfile(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if checkProfileDocument(map[string]any{}, a.profiles, a.raw, false, profile.CrossingKind, a.selected.ID, a.selected.Revision) == nil {
		t.Fatal("profile identity omitted")
	}
	if checkProfileDocument(a.doc, a.profiles, append(append([]byte{}, a.raw...), '\n'), false, profile.CrossingKind, a.selected.ID, a.selected.Revision) == nil {
		t.Fatal("unapproved profile bytes accepted")
	}
	schemas, err := validation.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = catalogModel(schemas, []byte(`{}`)); err == nil {
		t.Fatal("unadmitted catalog accepted")
	}
	missing, err := openRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = missing.Close() }()
	if _, err := readProfile(missing, false); err == nil {
		t.Fatal("absent profile accepted")
	}
	if _, err := generateBundle(t.Context(), missing, false); err == nil {
		t.Fatal("generation without authority accepted")
	}
	if _, err := sourcePins(missing); err == nil {
		t.Fatal("missing source inventory accepted")
	}
	for _, identity := range []map[string]any{{}, {termModels: map[string]any{}}} {
		if _, err := machineCounts(identity, map[string][]byte{termAbstractAut: formulaLeft(), termConcreteAut: formulaRight()}, a); err == nil {
			t.Fatal("missing count binding accepted")
		}
	}
	if _, err := machineCounts(map[string]any{}, map[string][]byte{}, a); err == nil {
		t.Fatal("missing AUT accepted")
	}
	if _, err := machineResult(root, map[string][]byte{termManifestJSON: []byte("invalid")}, true, nil); err == nil {
		t.Fatal("malformed model manifest accepted")
	}
	if _, err := machineResult(missing, nil, true, nil); err == nil {
		t.Fatal("claim without authority accepted")
	}
}

func TestDecisionInventoryRejectsPartialAndUnexpectedOutput(t *testing.T) {
	root := checkerRoot(t)
	files, err := generateBundle(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(map[string]nativeDecision){
		func(d map[string]nativeDecision) { d[termBaseline] = nativeDecision{} },
		func(d map[string]nativeDecision) { delete(d, "control.bisim") },
		func(d map[string]nativeDecision) { d["control.bisim"] = nativeDecision{} },
		func(d map[string]nativeDecision) {
			d["hidden-denial.diagnostic"] = nativeDecision{Equivalent: new(false)}
		},
		func(d map[string]nativeDecision) {
			d["control.bisim"] = nativeDecision{Equivalent: new(true), Formula: []byte("true")}
		},
		func(d map[string]nativeDecision) {
			d["hidden-denial.diagnostic"] = nativeDecision{Equivalent: new(false), Formula: []byte("true")}
		},
	} {
		decisions := fixtureDecisions(t)
		edit(decisions)
		if _, err := checkDecisions(maps.Clone(files), decisions); err == nil {
			t.Fatal("incomplete or unexpected checker output accepted")
		}
	}
	if checkMachineInputs(files, map[string][]byte{}) == nil {
		t.Fatal("missing model inventory accepted")
	}
	if _, err := machineArtifacts(root, files, files, nil, false); err == nil {
		t.Fatal("unwitnessed baseline refusal accepted")
	}
	for _, name := range []string{termCasesJSON, termManifestJSON} {
		bad := maps.Clone(files)
		bad[name] = []byte("invalid")
		if _, err := corpusBundle(root, bad, maps.Clone(files)); err == nil {
			t.Fatal("malformed corpus binding accepted", name)
		}
	}
}

func TestStageOutputAndCommandBoundariesRejectUnsafeHandoffs(t *testing.T) {
	root := checkerRoot(t)
	for _, args := range [][]string{{"--bad-option"}, {"generate", "--bad-option"}, {"generate", "extra"}} {
		if run(t.Context(), args, io.Discard, io.Discard) != 2 {
			t.Fatal("invalid option accepted")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := generateBundle(ctx, root, false); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled generation continued", err)
	}
	if _, err := executeStage(t.Context(), root, "admit", t.TempDir(), false); err == nil {
		t.Fatal("missing comparison handoff accepted")
	}
	if _, err := executeStage(t.Context(), root, "mapping", t.TempDir(), false); err == nil {
		t.Fatal("missing native report accepted")
	}
}

func TestStageOutputRequiresExclusiveFlatArtifacts(t *testing.T) {
	dir := t.TempDir()
	destination, err := openRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = destination.Close() }()
	if writeBundle(destination, map[string][]byte{"../escape": nil}) == nil {
		t.Fatal("unsafe output name accepted")
	}
	if err = writeBundle(destination, map[string][]byte{"result": []byte("retained")}); err != nil {
		t.Fatal(err)
	}
	if writeBundle(destination, map[string][]byte{"result": []byte("replacement")}) == nil {
		t.Fatal("retained output replaced")
	}
	if boundedBundle(map[string][]byte{"a": []byte("a"), "b": []byte("b")}, 1, 1) == nil {
		t.Fatal("aggregate artifact budget ignored")
	}
}

func TestStageMetadataAndNestedOutputsRemainClosed(t *testing.T) {
	dir := t.TempDir()
	destination, err := openRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = destination.Close() }()
	if _, err = jsonDigest(make(chan int)); err == nil {
		t.Fatal("unencodable identity accepted")
	}
	if _, err = encoded(json.RawMessage(`invalid`)); err == nil {
		t.Fatal("invalid raw JSON encoded")
	}
	if _, err = openRoot(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing rooted directory accepted")
	}
	if writeStage(filepath.Join(dir, "missing", "output"), nil) == nil {
		t.Fatal("stage without a parent directory accepted")
	}
	if writeStage(dir, map[string][]byte{"foreign/output": nil}) == nil {
		t.Fatal("undeclared output folder accepted")
	}
	if err = destination.WriteFile("machine", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if writeStage(dir, map[string][]byte{"machine/model": nil}) == nil {
		t.Fatal("non-directory model output reused")
	}
	readOnly, err := destination.Open("machine")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = readOnly.Close() }()
	if stageReport(map[string][]byte{"result": nil}, readOnly) != 1 {
		t.Fatal("stage report ignored output failure")
	}
	if checkMappingCaseShapes(map[string]any{}) == nil {
		t.Fatal("empty native mapping inventory accepted")
	}
	if checkMappingCaseFields(map[string]any{}, reflect.TypeFor[nativeObservation]()) == nil {
		t.Fatal("missing native mapping fields accepted")
	}
	if checkMappingScalar(json.Number("1.5"), reflect.Int) == nil {
		t.Fatal("fractional mapping count accepted")
	}
}

func TestProfileReadRejectsMalformedReboundAndUnboundAuthority(t *testing.T) {
	source := checkerRoot(t)
	raw, err := readFile(source, profilePath(false), 256<<10)
	if err != nil {
		t.Fatal(err)
	}
	root, err := openRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err = root.MkdirAll(filepath.Dir(profilePath(false)), 0700); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range [][]byte{[]byte("invalid"), append(append([]byte{}, raw...), '\n'), raw} {
		if err = root.WriteFile(profilePath(false), candidate, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readProfile(root, false); err == nil {
			t.Fatal("malformed profile, rebound bytes, or absent catalog accepted")
		}
	}
}
