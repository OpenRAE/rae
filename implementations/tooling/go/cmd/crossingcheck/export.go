package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

func sourcePins(root *os.Root) (map[string]string, error) {
	dir := "implementations/tooling/go/cmd/crossingcheck"
	directory, err := openDirectoryPath(root, dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = directory.Close() }()
	entries, err := directory.Open(".")
	if err != nil {
		return nil, err
	}
	names, err := entries.ReadDir(10001)
	_ = entries.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(names) > 10000 {
		return nil, invalid("source-inventory-exceeds-limit")
	}
	paths := []string{"implementations/tooling/go/go.mod", "implementations/tooling/go/go.sum", "specs/formal/participant-semantics/participant-crossing-models.md", "specs/formal/participant-semantics/information-flow-control.md", "specs/formal/participant-semantics/participant-crossing-multi-operation-models.md"}
	for _, e := range names {
		if strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
			paths = append(paths, dir+"/"+e.Name())
		}
	}
	if len(paths) > 10000 {
		return nil, invalid("mapping source inventory exceeds limit")
	}
	pins := map[string]string{}
	for _, name := range paths {
		raw, err := readFile(root, name, 2<<20)
		if err != nil {
			return nil, err
		}
		pins[name] = digest(raw)
	}
	return pins, nil
}

func generateBundle(ctx context.Context, root *os.Root, multi bool) (map[string][]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	authority, err := readProfile(root, multi)
	if err != nil {
		return nil, err
	}
	pins, err := sourcePins(root)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	counts := map[string]any{}
	parameters, err := readModelParameters(authority.doc)
	if err != nil {
		return nil, err
	}
	if err = exportModels(ctx, files, counts, multi, parameters); err != nil {
		return nil, err
	}
	domainCounts, err := profileDomainCounts(authority.doc)
	if err != nil {
		return nil, err
	}
	identity, err := jsonDigest(pins)
	if err != nil {
		return nil, err
	}
	manifest := map[string]any{termSchema: "participant-crossing-model-bundle/v2", "profile_id": authority.selected.ID, "profile_revision": authority.selected.Revision, termProfileDigest: authority.digest, "profile_file_digest": digest(authority.raw), termProjection: authority.selected.ObservationProjectionRef + "@" + authority.selected.ObservationProjectionRevision, termCatalogRevision: authority.selected.TaxonomyRevision, termCatalogDigest: authority.catalogDigest, "source_revision": identity, termSourceDigests: pins, termDomainCounts: domainCounts, termModels: counts, "complete_reachable_fixed_point": true, termArtifactDigests: artifactPins(files), termEquivalenceResult: termNotEstablished, termRuntimeRealization: termNotEstablished, termLimitations: authority.doc[termLimitations], termExplicitNonClaims: authority.doc[termExplicitNonClaims]}
	if multi {
		manifest[termSchema] = "participant-crossing-model-bundle/v1"
		manifest["fresh_operation_budget"] = 2
		manifest["identity_map"] = map[string]any{"a": map[string]string{"operation": "operation-a", "receipt": "receipt-a", "key": "key-a"}, "b": map[string]string{"operation": "operation-b", "receipt": "receipt-b", "key": "key-b"}}
	}
	files[termManifestJSON], err = encoded(manifest)
	if err != nil {
		return nil, err
	}
	if !multi {
		if err = exportMutations(ctx, files); err != nil {
			return nil, err
		}
	}
	limit, total := 2<<20, 8<<20
	if multi {
		limit, total = 32<<20, 64<<20
	}
	if err = boundedBundle(files, limit, total); err != nil {
		return nil, err
	}
	return files, nil
}
func artifactPins(files map[string][]byte) map[string]string {
	pins := map[string]string{}
	for name, raw := range files {
		if name != termManifestJSON {
			pins[name] = digest(raw)
		}
	}
	return pins
}

func exportSingle(ctx context.Context, files map[string][]byte, counts map[string]any, side string) error {
	g, err := singleModel(ctx, side, 4096)
	if err != nil {
		return err
	}
	if err = validateSingle(g, side); err != nil {
		return err
	}
	files[side+termAut], err = renderAUT(len(g.States), g.Edges, singleVisible(), 4096, 2<<20)
	if err != nil {
		return err
	}
	files[side+termJSON], err = singleSidecar(g, side)
	if err != nil {
		return err
	}
	phases := map[string]bool{}
	for _, s := range g.States {
		phases[s.Phase] = true
	}
	counts[side] = map[string]any{termStates: len(g.States), termTransitions: len(g.Edges), "initial_states": 1, "initial_state": singleDocument(g.States[0], side), "reachable_phases": slices.Sorted(maps.Keys(phases))}
	return nil
}
func exportMutations(ctx context.Context, files map[string][]byte) error {
	g, err := singleModel(ctx, termConcrete, 4096)
	if err != nil {
		return err
	}
	mutations, err := buildMutations(g)
	if err != nil {
		return err
	}
	cases := map[string]any{}
	for _, m := range mutations {
		raw, renderErr := renderAUT(len(m.Graph.States), m.Graph.Edges, singleVisible(), 4096, 2<<20)
		if renderErr != nil {
			return renderErr
		}
		files[m.ID+termAut] = raw
		files[m.ID+termJSON], err = singleSidecar(m.Graph, termConcrete)
		if err != nil {
			return err
		}
		row := mutationDocument(m)
		row["expected"] = expectedModes(m.ID)
		row["baseline_digest"] = digest(files[termConcreteAut])
		row["mutant_digest"] = digest(raw)
		cases[m.ID] = row
	}
	for _, c := range calibrations() {
		files[c.ID+".left.aut"], files[c.ID+".right.aut"] = c.Left, c.Right
	}
	files[termCasesJSON], err = encoded(cases)
	return err
}
func expectedModes(id string) map[string]bool {
	result := map[string]bool{}
	for _, mode := range modes() {
		result[mode] = id == termHiddenDivergence && (mode == "weak-bisim" || mode == termBranchingBisim)
	}
	return result
}

func exportMulti(ctx context.Context, files map[string][]byte, counts map[string]any, side string, parameters modelParameters) error {
	g, err := multiModel(ctx, side, 100000)
	if err != nil {
		return err
	}
	if err = checkMultiDomains(g, side, parameters); err != nil {
		return err
	}
	visible := parameters.visible
	raw, err := renderAUT(len(g.States), g.Edges, visible, 100000, 32<<20)
	if err != nil {
		return err
	}
	aut, err := parseAUT(raw, visible, 100000, 32<<20)
	if err != nil {
		return err
	}
	parts := []string{}
	lines := strings.SplitAfter(string(raw), "\n")
	lines = lines[:len(lines)-1]
	for first := 0; first < len(lines); first += 5000 {
		name := fmt.Sprintf("%s.aut-%03d.part", side, first/5000)
		files[name] = []byte(strings.Join(lines[first:min(first+5000, len(lines))], ""))
		parts = append(parts, name)
	}
	edgeMaps, err := exportEdgeMaps(files, side, g.Edges)
	if err != nil {
		return err
	}
	stateMaps, err := multiStateMaps(g, side)
	if err != nil {
		return err
	}
	maps.Copy(files, stateMaps)
	names := []string{}
	for name := range stateMaps {
		if strings.Contains(name, ".states-") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	initial := map[string]any{termPhase: termIdle, termCut: "p0", termHead: 0, "ledger": []any{}, "effects": 0, "known": 0, termIntent: nil, termDecision: termNone}
	if side == termConcrete {
		initial[termGate], initial[termCapability], initial[termChanged] = termUnresolved, termUnresolved, false
	}
	counts[side] = map[string]any{termStates: len(g.States), termTransitions: len(g.Edges), "projected_transitions": len(aut.Edges), "initial_states": 1, "initial_ordinal": 0, "initial_state": initial, "state_maps": names, "ledger_map": side + ".ledgers.json", "aut_parts": parts, "aut_digest": digest(raw), "aut_bytes": len(raw), "edge_maps": edgeMaps}
	return nil
}

func exportModels(ctx context.Context, files map[string][]byte, counts map[string]any, multi bool, parameters modelParameters) error {
	var err error
	for _, side := range []string{termAbstract, termConcrete} {
		if multi {
			if err = exportMulti(ctx, files, counts, side, parameters); err != nil {
				return err
			}
		} else {
			if err = exportSingle(ctx, files, counts, side); err != nil {
				return err
			}
		}
	}
	return nil
}

func profileDomainCounts(doc map[string]any) (map[string]int, error) {
	parameters, ok := doc["parameters"].(map[string]any)
	if !ok {
		return nil, invalid(errorInvalidProfileDomains)
	}
	domains, ok := parameters["domains"].(map[string]any)
	if !ok {
		return nil, invalid(errorInvalidProfileDomains)
	}
	counts := map[string]int{}
	for key, v := range domains {
		domain, valid := v.([]any)
		if !valid {
			return nil, invalid(errorInvalidProfileDomains)
		}
		counts[key] = len(domain)
	}
	return counts, nil
}

func exportEdgeMaps(files map[string][]byte, side string, edges []edge) ([]string, error) {
	var err error
	edgeMaps := []string{}
	for first := 0; first < len(edges); first += 5000 {
		name := fmt.Sprintf("%s.edges-%03d.json", side, first/5000)
		files[name], err = encoded(map[string]any{"first_edge": first, "semantic_edges": edgeRows(edges[first:min(first+5000, len(edges))])})
		if err != nil {
			return nil, err
		}
		edgeMaps = append(edgeMaps, name)
	}
	return edgeMaps, nil
}
