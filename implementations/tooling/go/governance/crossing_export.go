package governance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/concept"
	"github.com/OpenRAE/rae/implementations/go/contract/profile"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/tooling/go/internal/researchcapture"
)

const crossingProfileFile = "contracts/profiles/behavioral-relation/participant-crossing-dpbb-finite-v1.json"
const crossingMultiProfileFile = "contracts/profiles/behavioral-relation/participant-crossing-multi-operation-dpbb-finite-v1.json"
const crossingTaxonomyFile = "contracts/concept-authority/history/behavioral-relations-v1-rev8.json"

func crossingJSON(value any) ([]byte, error) {
	data, err := canonicalJSON(value, false)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
func crossingDigest(data []byte) string { return "sha256:" + researchDigest(data) }
func crossingDocumentDigest(value any) string {
	raw, err := canonicalJSON(value, false)
	if err != nil {
		return ""
	}
	return crossingDigest(raw)
}
func crossingDecode(data []byte, maxBytes int) (map[string]any, error) {
	if _, err := ingress.Parse(data, ingress.Limits{MaxBytes: maxBytes, MaxDepth: 32}, ingress.Object); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var out map[string]any
	if checkErr := decoder.Decode(&out); checkErr != nil {
		return nil, checkErr
	}
	return out, nil
}

// Model inputs reject even contained links, unlike the more permissive prose
// reader. Keep that reference boundary before the shared bounded read.
func crossingRead(repo *repository, name string, limit int64) ([]byte, error) {
	if len(name) > 256 || name == "" || strings.Contains(name, "\\") || path.Clean(name) != name || !repositoryPath(name) {
		return nil, crossingInvalid("unsafe model artifact path")
	}
	cursor := ""
	for part := range strings.SplitSeq(name, "/") {
		if part == "." || part == ".." || part == "" {
			return nil, crossingInvalid("unsafe model artifact path")
		}
		cursor = path.Join(cursor, part)
		info, err := repo.root.Lstat(cursor)
		if err != nil || info.Mode()&fs.ModeSymlink != 0 {
			return nil, crossingInvalid("model artifact is unavailable or unsafe")
		}
	}
	return researchBytesWithin(repo, name, limit)
}

func crossingSourcePins(ctx context.Context, repo *repository) (map[string]string, error) {
	collector := crossingSourceCollector{repo: repo, pins: map[string]string{}}
	for _, root := range []string{"implementations/go", "implementations/tooling/go", "contracts"} {
		if err := collector.walk(ctx, root); err != nil {
			return nil, err
		}
	}
	if err := crossingExecutingSourcesMatch(collector.pins); err != nil {
		return nil, err
	}
	for _, name := range []string{"implementations/tooling/schemas/artifact-lock.schema.json", "implementations/tooling/schemas/profiles.schema.json", "implementations/tooling/schemas/admission-policy.schema.json", "implementations/tooling/schemas/selector-bindings.schema.json", crossingProfileFile, crossingMultiProfileFile, crossingTaxonomyFile, "contracts/schemas/profiles/behavioral-relation-profile-v1.json", "contracts/schemas/participant-runtime/participant-crossing-occurrence-v1.json", "specs/formal/participant-semantics/participant-crossing-models.md", "specs/formal/participant-semantics/information-flow-control.md", "specs/formal/participant-semantics/participant-crossing-multi-operation-models.md", "implementations/tooling/artifacts.lock.json", "implementations/tooling/profiles/development-profiles.json", "implementations/tooling/selector-bindings.json", "implementations/tooling/admission-policy.json", "specs/formal/participant-semantics/participant-crossing-runtime-mapping.md", ".ground-control.yaml", "tools/policy/adr_policy.yaml", "tools/policy/requirement_order.yaml", "docs/governance/requirement-scopes/972.json"} {
		raw, err := collector.read(name)
		if err != nil {
			return nil, err
		}
		collector.pins[name] = crossingDigest(raw)
	}
	return collector.pins, nil
}

type crossingSourceCollector struct {
	repo  *repository
	pins  map[string]string
	bytes int
}

func (c *crossingSourceCollector) walk(ctx context.Context, root string) error {
	return fs.WalkDir(c.repo.root.FS(), root, func(name string, entry fs.DirEntry, err error) error { return c.visit(ctx, name, entry, err) })
}
func (c *crossingSourceCollector) visit(ctx context.Context, name string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if entry.Type()&fs.ModeSymlink != 0 {
		return crossingInvalid("unsafe crossing source directory or file")
	}
	if entry.IsDir() {
		if crossingSourceExcluded(name, entry.Name()) {
			return fs.SkipDir
		}
		return nil
	}
	if !crossingSourceFile(name) {
		return nil
	}
	if len(c.pins) >= 10000 {
		return crossingInvalid("crossing source inventory exceeds limit")
	}
	raw, err := c.read(name)
	if err != nil {
		return err
	}
	sourceSHA, err := researchcapture.SourceDigest(name, raw)
	if err != nil {
		return err
	}
	c.pins[name] = "sha256:" + sourceSHA
	return nil
}
func crossingSourceExcluded(name, base string) bool {
	return base == ".git" || base == ".cache" || name == "implementations/go/internal/parity/testdata" || name == "contracts/schema-publication/tombstones"
}
func crossingSourceFile(name string) bool {
	return strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "/go.mod") || strings.HasSuffix(name, "/go.sum") || strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".yaml")
}
func (c *crossingSourceCollector) read(name string) ([]byte, error) {
	raw, err := crossingRead(c.repo, name, 16<<20)
	if err != nil {
		return nil, err
	}
	c.bytes += len(raw)
	if c.bytes > 128<<20 {
		return nil, crossingInvalid("crossing source bytes exceed limit")
	}
	return raw, nil
}

func crossingAuthorities(repo *repository, multi bool) (map[string]any, map[string]any, error) {
	name, id, revision := crossingProfileFile, "participant-crossing-dpbb-finite-v1", crossingTextRev2
	if multi {
		name, id, revision = crossingMultiProfileFile, "participant-crossing-multi-operation-dpbb-finite-v1", "rev1"
	}
	raw, err := crossingRead(repo, name, 256<<10)
	if err != nil {
		return nil, nil, err
	}
	schemas, err := validation.New(nil)
	if err != nil {
		return nil, nil, err
	}
	profiles, err := profile.Load(schemas)
	if err != nil {
		return nil, nil, err
	}
	selected, err := profiles.RelationProfile(id, revision)
	if err != nil {
		return nil, nil, err
	}
	authority, err := concept.Load(schemas)
	if err != nil {
		return nil, nil, err
	}
	validator, err := admission.New()
	if err != nil {
		return nil, nil, fmt.Errorf("construct full admission: %w", err)
	}
	if err = validator.CheckPortable("behavioral-relation-profile-v1", raw, ingress.Limits{MaxBytes: 256 << 10, MaxDepth: 32}); err != nil {
		return nil, nil, fmt.Errorf("validate crossing profile: %w", err)
	}
	packaged := crossingPackagedDocument(profiles.Documents(), name)
	if !bytes.Equal(raw, packaged) || selected.TaxonomyRevision != "rev8" {
		return nil, nil, crossingInvalid("crossing profile differs from its admitted authority")
	}
	catalogRaw, err := crossingRead(repo, crossingTaxonomyFile, 2<<20)
	if err != nil {
		return nil, nil, err
	}
	packaged = crossingPackagedDocument(authority.Documents(), crossingTaxonomyFile)
	if !bytes.Equal(catalogRaw, packaged) {
		return nil, nil, crossingInvalid("crossing catalog revision does not resolve")
	}
	return normalizeCrossingAuthorities(schemas, validator, raw, catalogRaw)
}

func normalizeCrossingAuthorities(schemas *validation.Validator, validator *admission.Validator, raw, catalogRaw []byte) (map[string]any, map[string]any, error) {
	defaulted, err := schemas.Defaulted("behavioral-relation-profile-v1", raw, ingress.Limits{MaxBytes: 256 << 10, MaxDepth: 32})
	if err != nil {
		return nil, nil, err
	}
	normalized, err := json.Marshal(defaulted)
	if err != nil {
		return nil, nil, err
	}
	p, err := crossingDecode(normalized, 256<<10)
	if err != nil {
		return nil, nil, err
	}
	if err = validator.CheckPortable("behavioral-relations-v1", catalogRaw, ingress.Limits{MaxBytes: 2 << 20, MaxDepth: 32}); err != nil {
		return nil, nil, err
	}
	catalogValue, err := schemas.Defaulted("behavioral-relations-v1", catalogRaw, ingress.Limits{MaxBytes: 2 << 20, MaxDepth: 32})
	if err != nil {
		return nil, nil, err
	}
	catalogBytes, err := json.Marshal(catalogValue)
	if err != nil {
		return nil, nil, err
	}
	catalog, err := crossingDecode(catalogBytes, 2<<20)
	return p, catalog, err
}

func buildCrossingModelBundle(ctx context.Context, repo *repository, multi bool) (map[string][]byte, error) {
	p, catalog, err := crossingAuthorities(repo, multi)
	if err != nil {
		return nil, err
	}
	if err = crossingModelIndependence(repo); err != nil {
		return nil, err
	}
	pins, err := crossingSourcePins(ctx, repo)
	if err != nil {
		return nil, err
	}
	domains, domainCounts, err := crossingModelDomains(p)
	if err != nil {
		return nil, err
	}
	bundle := map[string][]byte{}
	counts, err := crossingModelArtifacts(bundle, multi, domains)
	if err != nil {
		return nil, err
	}
	manifest := crossingModelManifest(p, catalog, pins, domainCounts, counts, bundle, multi)
	bundle[crossingTextManifestJSON], err = crossingJSON(manifest)
	if err != nil {
		return nil, err
	}
	current, err := crossingSourcePins(ctx, repo)
	if err != nil {
		return nil, err
	}
	if !maps.Equal(current, pins) {
		return nil, crossingInvalid("crossing executing source identity drift")
	}
	if err = crossingModelBundleBounded(bundle, multi); err != nil {
		return nil, err
	}
	return bundle, nil
}
func crossingModelIndependence(repo *repository) error {
	for _, spec := range []struct {
		name     string
		concrete bool
	}{{"crossing_abstract.go", false}, {"crossing_concrete.go", true}} {
		raw, err := crossingRead(repo, "implementations/tooling/go/governance/"+spec.name, 1<<20)
		if err != nil {
			return err
		}
		if err = crossingIndependentSource(raw, spec.concrete); err != nil {
			return err
		}
	}
	return nil
}
func crossingModelDomains(profile map[string]any) (map[string]any, map[string]int, error) {
	parameters, _ := profile["parameters"].(map[string]any)
	domains, _ := parameters["domains"].(map[string]any)
	counts := map[string]int{}
	for name, raw := range domains {
		rows, ok := raw.([]any)
		if !ok {
			return nil, nil, crossingInvalid("invalid crossing domains")
		}
		counts[name] = len(rows)
	}
	return domains, counts, nil
}
func crossingModelArtifacts(bundle map[string][]byte, multi bool, domains map[string]any) (map[string]any, error) {
	counts := map[string]any{}
	for _, concrete := range []bool{false, true} {
		name := "abstract"
		if concrete {
			name = crossingTextConcrete
		}
		info, err := crossingOneModel(bundle, name, multi, concrete, domains)
		if err != nil {
			return nil, err
		}
		counts[name] = info
	}
	return counts, nil
}
func crossingOneModel(bundle map[string][]byte, name string, multi, concrete bool, domains map[string]any) (map[string]any, error) {
	maxStates, maxBytes := 4096, 2<<20
	if multi {
		maxStates, maxBytes = 100000, 32<<20
	}
	graph, err := buildCrossingGraph(multi, concrete, maxStates)
	if err != nil {
		return nil, err
	}
	if err = validateCrossingGraph(graph, multi, concrete, domains); err != nil {
		return nil, err
	}
	aut, err := renderCrossingAUT(graph, multi, maxStates, maxBytes)
	if err != nil {
		return nil, err
	}
	if multi {
		return crossingMultiArtifacts(bundle, name, graph, concrete, aut)
	}
	bundle[name+".aut"] = aut
	bundle[name+".json"], err = crossingJSON(graph.document(false, concrete))
	if err != nil {
		return nil, err
	}
	phases := map[string]bool{}
	for _, state := range graph.states {
		phases[state.phase] = true
	}
	return map[string]any{crossingTextStates: len(graph.states), "transitions": len(graph.edges), "initial_states": 1, "initial_state": graph.states[0].document(false, concrete), "reachable_phases": slices.Sorted(maps.Keys(phases))}, nil
}
func crossingModelSubject(pins map[string]string, multi bool) map[string]string {
	subject := map[string]string{}
	for name, pin := range pins {
		if strings.HasPrefix(name, "implementations/tooling/go/governance/crossing_") && !strings.HasSuffix(name, "_test.go") {
			subject[name] = pin
		}
	}
	for _, name := range []string{"specs/formal/participant-semantics/participant-crossing-models.md", "specs/formal/participant-semantics/information-flow-control.md"} {
		subject[name] = pins[name]
	}
	if multi {
		subject["specs/formal/participant-semantics/participant-crossing-multi-operation-models.md"] = pins["specs/formal/participant-semantics/participant-crossing-multi-operation-models.md"]
	}

	return subject
}
func crossingModelManifest(p, catalog map[string]any, pins map[string]string, domainCounts map[string]int, counts map[string]any, bundle map[string][]byte, multi bool) map[string]any {
	subject := crossingModelSubject(pins, multi)
	profileFile := crossingProfileFile
	schema := "participant-crossing-model-bundle/v2"
	if multi {
		profileFile = crossingMultiProfileFile
		schema = "participant-crossing-model-bundle/v1"
	}
	manifest := map[string]any{jsonSchemaMode: schema, "profile_id": p["profile_id"], "profile_revision": p["profile_revision"], crossingTextProfileDigest: crossingDocumentDigest(p), "profile_file_digest": pins[profileFile], crossingTextProjection: fmt.Sprint(p["observation_projection_ref"], "@", p["observation_projection_revision"]), "catalog_revision": p["taxonomy_revision"], "catalog_digest": crossingDocumentDigest(catalog), "source_revision": crossingDocumentDigest(subject), crossingTextSourceDigests: subject, "domain_counts": domainCounts, crossingTextModels: counts, "complete_reachable_fixed_point": true, crossingTextArtifactDigests: crossingArtifactPins(bundle), crossingTextEquivalenceResult: crossingTextNotEstablished, crossingTextRuntimeRealization: crossingTextNotEstablished, crossingTextLimitations: p[crossingTextLimitations], "explicit_non_claims": p["explicit_non_claims"]}
	if multi {
		manifest["fresh_operation_budget"] = 2
		manifest["identity_map"] = map[string]any{"a": map[string]any{"operation": "operation-a", "receipt": "receipt-a", crossingTextKey: "key-a"}, "b": map[string]any{"operation": "operation-b", "receipt": "receipt-b", crossingTextKey: "key-b"}}
	}

	return manifest
}
func crossingModelBundleBounded(bundle map[string][]byte, multi bool) error {
	perFile, totalLimit := 2<<20, 8<<20
	if multi {
		perFile, totalLimit = 32<<20, 64<<20
	}
	total := 0
	for _, data := range bundle {
		total += len(data)
		if len(data) > perFile || total > totalLimit {
			return crossingInvalid("model bundle exceeds resource limit")
		}
	}
	return nil
}

func crossingArtifactPins(bundle map[string][]byte) map[string]string {
	pins := make(map[string]string, len(bundle))
	for name, data := range bundle {
		if name != crossingTextManifestJSON {
			pins[name] = crossingDigest(data)
		}
	}
	return pins
}

func validateCrossingGraph(g crossingGraph, multi, concrete bool, domains map[string]any) error {
	initial := crossingState{phase: crossingTextIdle, cut: "p0", decision: catalogNoIdentity, delivery: catalogNoIdentity, gate: crossingTextUnresolved, capability: crossingTextUnresolved}
	if g.initial != 0 || len(g.states) == 0 || g.states[0] != initial {
		return crossingInvalid("invalid model initial state")
	}
	index, err := crossingStateIndex(g, multi, concrete, domains)
	if err != nil {
		return err
	}
	expected, err := crossingExpectedEdges(g, index, multi, concrete)
	if err != nil {
		return err
	}
	if len(expected) != len(g.edges) || !maps.Equal(expected, crossingEdgeSet(g.edges)) || len(crossingReachable(g)) != len(g.states) {
		return crossingInvalid("incomplete model transition closure")
	}
	return nil
}
func crossingStateIndex(g crossingGraph, multi, concrete bool, domains map[string]any) (map[crossingState]int, error) {
	index := map[crossingState]int{}
	for i, s := range g.states {
		if _, exists := index[s]; exists {
			return nil, crossingInvalid("duplicate model states")
		}
		index[s] = i
		if err := crossingStateDomain(s, multi, concrete, domains); err != nil {
			return nil, err
		}
		if !crossingAllowedPhase(s.phase, multi, concrete, domains) {
			return nil, crossingInvalid("model state outside complete declared domain")
		}
	}
	return index, nil
}
func crossingAllowedPhase(phase string, multi, concrete bool, domains map[string]any) bool {
	label := "abstract_phase"
	if concrete {
		label = "concrete_phase"
	}
	if multi {
		return crossingDomainContains(domains, label, phase)
	}
	allowed := []string{crossingTextIdle, crossingTextTerminal, crossingTextOffered, crossingTextDecided, crossingTextDeliveryPending}
	if concrete {
		allowed = []string{crossingTextIdle, crossingTextTerminal, crossingTextValidating, crossingTextResolvingCut, crossingTextResolvingCapability, crossingTextGating, crossingTextPreparingRecord, crossingTextCommitting, crossingTextDeliveryPending}
	}
	return slices.Contains(allowed, phase)
}
func crossingRules(multi, concrete bool) func(crossingState) ([]crossingStep, error) {
	if multi {
		if concrete {
			return crossingMultiConcrete
		}
		return crossingMultiAbstract
	}
	if concrete {
		return crossingConcrete
	}
	return crossingAbstract
}
func crossingExpectedEdges(g crossingGraph, index map[crossingState]int, multi, concrete bool) (map[crossingEdge]bool, error) {
	rules := crossingRules(multi, concrete)
	expected := map[crossingEdge]bool{}
	for i, s := range g.states {
		steps, err := rules(s)
		if err != nil {
			return nil, err
		}
		for _, step := range steps {
			edge, edgeErr := crossingExpectedEdge(i, s, step, index, multi, concrete)
			if edgeErr != nil {
				return nil, edgeErr
			}
			expected[edge] = true
		}
	}
	return expected, nil
}
func crossingExpectedEdge(source int, state crossingState, step crossingStep, index map[crossingState]int, multi, concrete bool) (crossingEdge, error) {
	if concrete && crossingHidden(step.label) && crossingInternalRank(step.target, multi) >= crossingInternalRank(state, multi) {
		return crossingEdge{}, crossingInvalid("hidden crossing step does not decrease its finite rank")
	}
	target, exists := index[step.target]
	if !exists {
		return crossingEdge{}, crossingInvalid("incomplete model transition closure")
	}
	return crossingEdge{source, step.label, target}, nil
}

func crossingStateDomain(s crossingState, multi, concrete bool, domains map[string]any) error {
	var valid bool
	if multi {
		valid = crossingMultiStateValid(s, concrete, domains)
	} else {
		valid = crossingSingleStateValid(s, concrete)
	}
	if !valid {
		return crossingInvalid("model state outside complete declared domain")
	}
	return nil
}
func crossingDomainContains(domains map[string]any, name, value string) bool {
	values, _ := domains[name].([]any)
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
func crossingMultiStateValid(s crossingState, concrete bool, domains map[string]any) bool {
	if s.count < 0 || s.count > 2 || s.head < 0 || s.head > 2 || s.effects < 0 || s.effects > 2 || s.known < 0 || s.known >= (1<<s.count) || !crossingDomainContains(domains, "policy_cut", s.cut) || !crossingDomainContains(domains, crossingTextDecision, s.decision) {
		return false
	}
	if concrete && (!crossingDomainContains(domains, "gate", s.gate) || !crossingDomainContains(domains, "capability", s.capability)) {
		return false
	}
	if s.hasIntent && (s.intent.slot < 0 || s.intent.slot > 1 || !crossingDomainContains(domains, "input_class", s.intent.item) || !crossingDomainContains(domains, "request_body", s.intent.body) || !crossingDomainContains(domains, "replay", s.intent.mode)) {
		return false
	}
	for _, entry := range s.ledger[:s.count] {
		if !crossingLedgerEntryValid(entry, domains) {
			return false
		}
	}
	return true
}
func crossingLedgerEntryValid(entry crossingEntry, domains map[string]any) bool {
	delta := 1
	if entry.outcome == crossingTextUnresolved {
		delta = 0
	}
	if !crossingDomainContains(domains, "input_class", entry.item) || entry.body != crossingTextOriginal || (entry.policy != "" && entry.policy != "p0" && entry.policy != "p1") || entry.outcome == catalogNoIdentity || !crossingDomainContains(domains, crossingTextDecision, entry.outcome) {
		return false
	}
	return entry.before >= 0 && entry.before <= entry.after && entry.after <= 2 && entry.after-entry.before == delta && (entry.policy == "") == (entry.outcome == crossingTextUnresolved)
}
func crossingSingleStateValid(s crossingState, concrete bool) bool {
	if s.count < 0 || s.count > 1 || s.head < 0 || s.head > 3 || !slices.Contains([]string{"p0", "p1"}, s.cut) || !slices.Contains([]string{catalogNoIdentity, crossingTextPermit, crossingTextDeny, researchUnsupported, crossingTextTransform, crossingTextDeclassify}, s.decision) || !slices.Contains([]string{catalogNoIdentity, crossingTextPending, crossingTextDelivered, crossingTextWithheld}, s.delivery) {
		return false
	}
	if concrete && (!slices.Contains([]string{crossingTextUnresolved, crossingTextPermit, crossingTextDeny}, s.gate) || !slices.Contains([]string{crossingTextUnresolved, crossingTextSupported, researchUnsupported}, s.capability)) {
		return false
	}
	if s.hasIntent && (!slices.Contains(crossingInputs, s.intent.item) || !slices.Contains([]string{crossingTextFresh, crossingTextSameCut, crossingTextLaterCut}, s.intent.mode) || !slices.Contains([]string{"p0", "p1"}, s.intent.cut)) {
		return false
	}
	if s.count == 1 && (!slices.Contains([]string{"p0", "p1"}, s.ledger[0].policy) || !slices.Contains([]string{crossingTextPermit, crossingTextDeny, researchUnsupported, crossingTextTransform, crossingTextDeclassify}, s.ledger[0].outcome)) {
		return false
	}
	return true
}

func crossingInternalRank(state crossingState, multi bool) int {
	if state.phase == crossingTextCommitting {
		if multi || state.count == 0 {
			return 1
		}
		return 0
	}
	return map[string]int{crossingTextValidating: 6, crossingTextResolvingCut: 5, crossingTextResolvingCapability: 4, crossingTextGating: 3, crossingTextPreparingRecord: 2}[state.phase]
}

// Refusals carry a closed operational category. Unexpected implementation errors
// remain errors, separate from a rejected experiment or malformed evidence.
type crossingRefusalError string

func (e crossingRefusalError) Error() string          { return string(e) }
func (crossingRefusalError) Category() fault.Category { return fault.InvalidInput }
func crossingInvalid(message string) error            { return crossingRefusalError(message) }
func crossingExpectedRefusal(err error) bool {
	if _, ok := fault.CategoryOf(err); ok {
		return true
	}
	var pathError *fs.PathError
	return errors.As(err, &pathError)
}
func crossingModelReport(err error) (Report, error) {
	if err == nil {
		return Report{Text: "participant-crossing model bundle verified; no equivalence result claimed"}, nil
	}
	if crossingExpectedRefusal(err) {
		return Report{ExitCode: 1, Text: "participant-crossing model export failed validation"}, nil
	}
	return Report{}, fault.New(fault.Operational, "crossing-model-defect", err)
}

func crossingPackagedDocument(documents []concept.Document, name string) []byte {
	var raw []byte
	for _, document := range documents {
		if "contracts/"+document.Path == name {
			raw = document.JSON
		}
	}
	return raw
}
