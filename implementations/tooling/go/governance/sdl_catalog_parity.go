package governance

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
)

const (
	sdlCatalogTool        = "sdl-catalog-parity"
	sdlCatalogSections    = "specs/sdl/sections.md"
	sdlCatalogReferences  = "specs/sdl/references.md"
	sdlCatalogRuntime     = "specs/sdl/runtime-inventory.md"
	sdlCatalogDiagnostics = "specs/sdl/diagnostics.md"
	sdlCatalogPhases      = "specs/formal/sdl-phases/README.md"
	sdlCatalogSchema      = "contracts/schemas/sdl/sdl-authoring-input-v1.json"
)

func sdlCatalogProse() []string {
	return []string{sdlCatalogSections, sdlCatalogReferences, sdlCatalogRuntime, "specs/sdl/document-model.md", "specs/sdl/variables-and-instantiation.md", sdlCatalogDiagnostics, sdlCatalogPhases}
}

func sdlCatalogPhaseOrder() []string {
	return []string{"normalized", "expanded", "instantiated", "materialized"}
}

type sdlCatalogField struct {
	required bool
	value    any
	kind     string
	identity string
}

type sdlCatalogFacts struct {
	fields     map[string]sdlCatalogField
	maps       map[string]bool
	moduleMaps []string
	phases     map[string]*mapping
}

func checkSDLCatalog(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	var missing []Finding
	for _, path := range append(sdlCatalogProse(), sdlCatalogSchema) {
		if _, exists := researchRegularPath(repo, path); !exists {
			missing = append(missing, sdlCatalogFinding(path, researchMissing, "required catalog authority is missing: "+path))
		}
	}
	if len(missing) > 0 {
		return researchVerdict(repo, missing)
	}
	schema, err := sdlCatalogReadSchema(repo)
	if err != nil {
		return researchVerdict(repo, []Finding{sdlCatalogFinding(sdlCatalogSchema, "schema-parse", err.Error())})
	}
	observer, err := openResearchObserver(request.ObserverPath, request.ObserverSHA256)
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = observer.file.Close() }()
	facts, err := readSDLCatalogFacts(ctx, observer)
	if err != nil {
		return Report{}, err
	}
	references, err := readSDLCatalogReferences(ctx, observer)
	if err != nil {
		return Report{}, err
	}
	prose := map[string]string{}
	for _, path := range sdlCatalogProse() {
		text, readErr := researchText(repo, path)
		if readErr != nil {
			return Report{}, readErr
		}
		prose[path] = text
	}
	findings, top := facts.checkTop(prose[sdlCatalogSections], schema)
	referenceFindings, err := references.check(ctx, repo, observer, prose[sdlCatalogReferences], top)
	if err != nil {
		return Report{}, err
	}
	findings = append(findings, referenceFindings...)
	findings = append(findings, references.checkRuntime(prose[sdlCatalogRuntime])...)
	findings = append(findings, facts.checkPhases(prose[sdlCatalogPhases])...)
	findings = append(findings, sdlCatalogNormativeProse(prose[sdlCatalogDiagnostics])...)
	findings = append(findings, sdlCatalogLinks(repo, prose)...)
	return researchVerdict(repo, findings)
}

func sdlCatalogReadSchema(repo *repository) (*mapping, error) {
	const bounded = "schema is not UTF-8 JSON within the decoder limits"
	text, err := researchText(repo, sdlCatalogSchema)
	if err != nil {
		if errors.Is(err, errNotUTF8) {
			return nil, errors.New(bounded)
		}
		return nil, err
	}
	schema, err := decodeJSON([]byte(text), 0, false)
	if err != nil {
		if _, depth := errors.AsType[jsonDepthError](err); depth || err.Error() == researchIntegerLimitMessage {
			return nil, errors.New(bounded)
		}
		return nil, err
	}
	if value := object(schema); value != nil {
		return value, nil
	}
	return nil, errors.New("schema must be a JSON object")
}

func sdlCatalogFinding(path, rule, message string) Finding {
	return finding("sdl-catalog-"+rule, message, path)
}

func readSDLCatalogFacts(ctx context.Context, observer *researchObserver) (sdlCatalogFacts, error) {
	result, refusal, err := observer.request(ctx, "catalog-facts", struct{}{})
	if err != nil {
		return sdlCatalogFacts{}, err
	}
	if refusal != nil {
		return sdlCatalogFacts{}, errors.New("SDL catalog observation was refused")
	}
	return parseSDLCatalogFacts(result)
}

func parseSDLCatalogFacts(result *mapping) (sdlCatalogFacts, error) {
	rows, goodRows := scientificRows(result.get("fields"))
	maps, goodMaps := stringList(result.get("mapping_sections"), true)
	module, goodModule := stringList(result.get("module_sections"), true)
	phases := object(result.get("phase_fields"))
	if result.size() != 4 || !goodRows || len(rows) == 0 || !goodMaps || !goodModule || phases.size() != len(sdlCatalogPhaseOrder()) {
		return sdlCatalogFacts{}, errors.New("invalid SDL field catalog observation")
	}
	facts := sdlCatalogFacts{fields: map[string]sdlCatalogField{}, maps: sdlCatalogSet(maps), moduleMaps: module, phases: map[string]*mapping{}}
	if err := facts.parsePhases(phases); err != nil {
		return sdlCatalogFacts{}, err
	}
	for _, row := range rows {
		name, kind := scientificString(row, "name"), scientificString(row, researchKindField)
		identity := scientificString(row, "identity")
		required, goodRequired := row.get(catalogPhaseRequired).(bool)
		hasDefault, goodDefault := row.get("has_default").(bool)
		_, duplicate := facts.fields[name]
		if row.size() != 6 || !row.has("default") || name == "" || identity == "" || duplicate || !goodRequired || !goodDefault ||
			required == hasDefault || !hasDefault && row.get("default") != nil || !slices.Contains([]string{"metadata", "composition", catalogSectionKind}, kind) {
			return sdlCatalogFacts{}, fmt.Errorf("invalid SDL catalog field observation for %q", name)
		}
		facts.fields[name] = sdlCatalogField{required: required, value: row.get("default"), kind: kind, identity: identity}
	}
	return facts, nil
}

func (facts sdlCatalogFacts) parsePhases(phases *mapping) error {
	for _, phase := range sdlCatalogPhaseOrder() {
		row := object(phases.get(phase))
		if row.size() == 0 {
			return errors.New("missing SDL phase in catalog observation")
		}
		for _, raw := range row.keys {
			status := row.get(raw)
			if status != "optional" && status != catalogPhaseRequired && status != catalogPhaseForbidden {
				return errors.New("invalid SDL phase field status")
			}
		}
		facts.phases[phase] = row
	}
	return nil
}

func sdlCatalogSet(items []string) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, item := range items {
		set[item] = true
	}
	return set
}

func sdlCatalogMapKeys[T any](items map[string]T) map[string]bool {
	return sdlCatalogSet(slices.Collect(maps.Keys(items)))
}

func sdlCatalogDifference(left, right map[string]bool) []string {
	var difference []string
	for _, item := range slices.Sorted(maps.Keys(left)) {
		if !right[item] {
			difference = append(difference, item)
		}
	}
	return difference
}

func sdlCatalogSymmetric(left, right map[string]bool) []string {
	changed := append(sdlCatalogDifference(left, right), sdlCatalogDifference(right, left)...)
	slices.Sort(changed)
	return changed
}
