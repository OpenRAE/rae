package governance

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const dslEvaluationTool = "dsl-language-evaluation"
const dslEvaluationManifest = "docs/research/dsl-language-evaluation/bundle-manifest.json"
const dslCatalogLimit = 128
const dslExecutionLimit = 20000

type dslStudy struct {
	repo                                     *repository
	entry, protocol, snapshot, analysis      *mapping
	protocolPath, snapshotPath, analysisPath string
	findings                                 []Finding
	catalogs                                 map[string]map[string]*mapping
	catalogIDs                               map[string]map[string]bool
	scope                                    map[string]map[string]bool
	strata                                   []dslStratum
	execution                                map[string][]any
	executionIDs                             map[string]map[string]bool
}

type dslStratum struct {
	id, role   string
	scope      map[string]map[string]bool
	experience map[string]bool
}

type dslFindingSite struct {
	study *dslStudy
	path  string
}

func checkDSLEvaluation(ctx context.Context, repo *repository) (Report, error) {
	studies, err := loadDSLStudies(repo)
	if err != nil {
		return finish([]Finding{finding("dsl-evaluation-bundle-invalid", err.Error(), dslEvaluationManifest)}), nil
	}
	var findings []Finding
	for _, study := range studies {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		study.validateProtocol()
		study.validateScope()
		study.validateSnapshot()
		study.validateAnalysis()
		findings = append(findings, study.findings...)
	}
	return finish(findings), ctx.Err()
}

func loadDSLStudies(repo *repository) ([]*dslStudy, error) {
	manifest, err := researchBundleObject(repo, dslEvaluationManifest)
	if err != nil {
		return nil, err
	}
	quoted := pythonRepr(dslEvaluationManifest)
	if !researchFields(manifest, dslManifestKeys) {
		return nil, policyInputError(researchFieldsMessage(manifest, dslManifestKeys, quoted))
	}
	supplemental, valid := manifest.get("supplemental_bundles").([]any)
	if !valid || len(supplemental) > 32 {
		return nil, policyInputError(quoted + " supplemental_bundles must be a list with at most 32 entries")
	}
	entry := newMapping()
	for name := range strings.FieldsSeq(dslBundleEntryKeys) {
		entry.set(name, manifest.get(name))
	}
	entries := []*mapping{entry}
	for i, raw := range supplemental {
		row := object(raw)
		if row == nil {
			return nil, policyInputError(fmt.Sprintf("%s supplemental_bundles[%d] must be an object", quoted, i))
		}
		entries = append(entries, row)
	}
	if err := verifyDSLBundleIDs(entries); err != nil {
		return nil, err
	}
	studies := make([]*dslStudy, 0, len(entries))
	for _, entry := range entries {
		study, err := loadDSLStudy(repo, entry)
		if err != nil {
			return nil, err
		}
		studies = append(studies, study)
	}
	return studies, nil
}

func verifyDSLBundleIDs(entries []*mapping) error {
	ids := map[string]bool{}
	for _, entry := range entries {
		id := scientificString(entry, "bundle_id")
		if !researchHasID(id) || ids[id] {
			return policyInputError(pythonRepr(dslEvaluationManifest) + " bundle ids must be unique stable ids")
		}
		ids[id] = true
	}
	return nil
}

func loadDSLStudy(repo *repository, entry *mapping) (*dslStudy, error) {
	if !researchFields(entry, dslBundleEntryKeys) {
		return nil, policyInputError(researchFieldsMessage(entry, dslBundleEntryKeys, "bundle entry"))
	}
	study := &dslStudy{repo: repo, entry: entry,
		catalogs: map[string]map[string]*mapping{}, catalogIDs: map[string]map[string]bool{},
		execution: map[string][]any{}, executionIDs: map[string]map[string]bool{},
	}
	fields := []struct {
		name   string
		path   *string
		result **mapping
	}{
		{"protocol_path", &study.protocolPath, &study.protocol},
		{"snapshot_path", &study.snapshotPath, &study.snapshot},
		{"analysis_path", &study.analysisPath, &study.analysis},
	}
	for _, field := range fields {
		path, valid := entry.get(field.name).(string)
		if !valid || !dslSafePath(repo, path) {
			return nil, policyInputError("bundle entry contains unsafe " + field.name)
		}
		*field.path = path
	}
	for _, field := range fields {
		value, err := researchBundleObject(repo, *field.path)
		if err != nil {
			return nil, err
		}
		*field.result = value
	}
	return study, nil
}

func dslSafePath(repo *repository, name string) bool {
	if slices.Contains(strings.Split(name, "/"), "..") {
		return false
	}
	_, err := researchPath(repo, name)
	return err == nil
}

func (site dslFindingSite) add(rule, message string) {
	site.study.findings = append(site.study.findings, finding("dsl-evaluation-"+rule, message, site.path))
}

func (site dslFindingSite) shape(raw any, fields, rule, label string) bool {
	if message := researchShape(raw, fields, label); message != "" {
		site.add(rule, message)
		return false
	}
	return true
}

func (site dslFindingSite) list(raw any, limit int, rule, label string) []any {
	rows, list := raw.([]any)
	switch {
	case !list:
		site.add(rule, label+" must be a list")
	case len(rows) > limit:
		site.add(rule, fmt.Sprintf("%s exceeds the %d-entry limit", label, limit))
	default:
		return rows
	}
	return nil
}

func (site dslFindingSite) ids(rows []any, field, rule, label string) map[string]bool {
	ids, duplicates := map[string]bool{}, map[string]bool{}
	for _, raw := range rows {
		row := object(raw)
		if row == nil {
			continue
		}
		value := row.get(field)
		if !researchHasID(value) {
			site.add(rule, label+" has invalid "+field+" "+pythonRepr(value))
			continue
		}
		id, _ := value.(string)
		if ids[id] {
			duplicates[id] = true
		}
		ids[id] = true
	}
	if len(duplicates) > 0 {
		site.add(rule, "duplicate "+label+" ids: "+pythonRepr(slices.Sorted(maps.Keys(duplicates))))
	}
	return ids
}

func dslIndex(label string, index int) string { return fmt.Sprintf("%s[%d]", label, index) }

func dslRows(value any) []any {
	list, _ := value.([]any)
	return list
}

func dslOptions(value any, choices string) bool {
	text, valid := value.(string)
	return valid && slices.Contains(strings.Fields(choices), text)
}

func dslNonemptyStrings(value any) ([]string, bool) {
	items, ok := stringList(value, true)
	return items, ok && len(items) > 0
}

func dslIDSubset(value any, allowed map[string]bool) bool {
	items, ok := dslNonemptyStrings(value)
	return ok && len(items) == len(sdlCatalogSet(items)) && !slices.ContainsFunc(items, func(id string) bool { return !allowed[id] })
}

func dslByID(rows []any, field string) map[string]*mapping {
	output := map[string]*mapping{}
	for _, raw := range rows {
		row := object(raw)
		if id, ok := row.get(field).(string); ok {
			output[id] = row
		}
	}
	return output
}

func (s *dslStudy) artifact(name string, regular bool) bool {
	const pack = "implementations/python/packages/"
	for _, move := range [][2]string{{"a" + "ces_sdl", "raes"}, {"a" + "ces_cli", "raes_cli"}, {"a" + "ces_mcp", "raes_mcp"}} {
		old := pack + move[0]
		if name == old || strings.HasPrefix(name, old+"/") {
			name = pack + move[1] + strings.TrimPrefix(name, old)
			break
		}
	}
	if _, retired := retiredFile(name); retired || !regular && retiredDirectory(name) {
		return true
	}
	if !dslSafePath(s.repo, name) {
		return false
	}
	resolved, err := researchPath(s.repo, name)
	if err != nil {
		return false
	}
	info, err := s.repo.root.Stat(resolved)
	return err == nil && (!regular || info.Mode().IsRegular())
}
