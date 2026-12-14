package governance

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	semanticCoverageTool  = "semantic-coverage"
	semanticCoverageADR   = "docs/decisions/adrs/adr-016-semantic-layer-scope-and-coverage-model.md"
	semanticTestPrefix    = "implementations/python/tests/test_"
	semanticActive        = "active"
	semanticPartial       = researchPartial
	semanticPlanned       = "planned"
	semanticArtifactRoots = "specs/, implementations/, contracts/, docs/, tools/, examples/"
	semanticArtifactFiles = "Dockerfile, Makefile, noxfile.py"
)

func semanticStatuses() [3]string { return [3]string{semanticActive, semanticPartial, semanticPlanned} }

func checkSemanticCoverage(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	note := request.NotePath
	if note == "" {
		note = semanticCoverageNote
	}
	text, err := researchText(repo, note)
	if errors.Is(err, fs.ErrNotExist) {
		message := "coverage note not found: " + note
		if request.Mode == string(Inventory) {
			return Report{Text: message}, nil
		}
		return researchVerdict(repo, []Finding{finding("coverage-note-missing", message, note)})
	}
	if err != nil {
		return Report{}, err
	}
	rows, issue := semanticCoverageRows(text)
	if request.Mode == string(Inventory) {
		if issue != "" {
			return Report{Text: "coverage note unparseable: " + issue}, nil
		}
		return semanticCoverageInventory(ctx, repo, rows)
	}
	return semanticCoverageEvaluate(ctx, repo, note, rows, issue)
}

func semanticCoverageEvaluate(ctx context.Context, repo *repository, note string, rows []semanticCoverageRow, issue string) (Report, error) {
	findings, err := semanticADRFindings(repo)
	if err != nil {
		return Report{}, err
	}
	if issue != "" {
		return researchVerdict(repo, append(findings, finding("coverage-model-parse", issue, note)))
	}
	resolver, err := newSemanticCoverageImports(ctx, repo)
	if err != nil {
		return Report{}, err
	}
	for _, row := range rows {
		findings = append(findings, row.check(repo)...)
		if row.status == semanticActive {
			findings = append(findings, resolver.integration(ctx, row)...)
		}
	}
	findings = append(findings, resolver.stubFindings()...)
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	return researchVerdict(repo, findings)
}

func semanticADRFindings(repo *repository) ([]Finding, error) {
	adr, err := researchText(repo, semanticCoverageADR)
	if errors.Is(err, fs.ErrNotExist) {
		return []Finding{finding("coverage-adr-missing", "ADR-016 not found at "+semanticCoverageADR+"; the coverage note must be governed by an ADR", semanticCoverageADR)}, nil
	}
	if err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(filepath.Dir(semanticCoverageADR), semanticCoverageNote)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(adr, semanticCoverageNote) && !strings.Contains(adr, relative) {
		message := fmt.Sprintf("%s no longer references the coverage note by path (%s or %s)", semanticCoverageADR, semanticCoverageNote, relative)
		return []Finding{finding("coverage-adr-unlinked", message, semanticCoverageADR)}, nil
	}
	return nil, nil
}

func (row semanticCoverageRow) check(repo *repository) []Finding {
	findings := row.checkFields()
	artifacts, realizing, tests := row.checkArtifacts(repo)
	findings = append(findings, artifacts...)
	return append(findings, row.checkStatus(realizing, tests)...)
}

func (row semanticCoverageRow) checkFields() []Finding {
	var findings []Finding
	if row.family == "" {
		findings = append(findings, finding("coverage-family", fmt.Sprintf("line %d: construct family cell is empty", row.line), semanticCoverageNote))
	}
	if len(row.owners) == 0 {
		findings = append(findings, row.finding("coverage-owner", "no owning requirement UID"))
	}
	uid := regexp.MustCompile(`^[A-Z]{2,4}-\p{Nd}{3}$`)
	for _, owner := range row.owners {
		if !uid.MatchString(owner) {
			findings = append(findings, row.finding("coverage-owner", "invalid requirement UID '"+owner+"'"))
		}
	}
	phases := []string{"authoring", exampleValidationField, "instantiation", "compilation", "planning", "execution", "observation"}
	for _, phase := range row.phases {
		if !slices.Contains(phases, phase) {
			findings = append(findings, row.finding("coverage-phase", fmt.Sprintf("unknown lifecycle phase '%s' (expected one of %s)", phase, strings.Join(phases, ", "))))
		}
	}
	return findings
}

func (row semanticCoverageRow) checkStatus(realizing, tests int) []Finding {
	switch row.status {
	case semanticActive, semanticPartial:
		return row.checkRealized(realizing, tests)
	case semanticPlanned:
		var findings []Finding
		if len(row.phases) != 0 {
			findings = append(findings, row.finding("coverage-planned", "status 'planned' must not list lifecycle phases"))
		}
		if len(row.evidence) != 0 {
			findings = append(findings, row.finding("coverage-planned", "status 'planned' must not list realizing artifacts"))
		}
		return findings
	default:
		statuses := semanticStatuses()
		return []Finding{row.finding("coverage-status", fmt.Sprintf("unknown status '%s' (expected one of %s)", row.status, strings.Join(statuses[:], ", ")))}
	}
}

func (row semanticCoverageRow) checkRealized(realizing, tests int) []Finding {
	var findings []Finding
	status := "status '" + row.status + "' requires at least one "
	if len(row.phases) == 0 {
		findings = append(findings, row.finding("coverage-incomplete", status+"lifecycle phase"))
	}
	if realizing == 0 {
		findings = append(findings, row.finding("coverage-incomplete", status+"existing non-test realizing artifact (spec/helper/code)"))
	}
	if row.status == semanticActive && tests == 0 {
		findings = append(findings, row.finding("coverage-untested", status+"existing test under "+semanticTestPrefix+"*.py"))
	}
	return findings
}

func semanticFixturePath(token string) bool {
	return strings.HasPrefix(token, semanticTestPrefix) && strings.HasSuffix(token, ".py")
}

func (row semanticCoverageRow) checkArtifacts(repo *repository) ([]Finding, int, int) {
	var findings []Finding
	var realizing, tests int
	for _, token := range row.evidence {
		exists, failure := row.artifact(repo, token)
		if failure.RuleID != "" {
			findings = append(findings, failure)
		}
		if exists {
			if semanticFixturePath(token) {
				tests++
			} else {
				realizing++
			}
		}
	}
	return findings, realizing, tests
}

func (row semanticCoverageRow) artifact(repo *repository, token string) (bool, Finding) {
	top := strings.Split(semanticArtifactFiles, ", ")
	roots := strings.Split(semanticArtifactRoots, ", ")
	exact := slices.Contains(top, token)
	extensions := strings.Fields(".py .md .rst .txt .yaml .yml .json .toml .ini .cfg .rego .sh .sql")
	pathLike := !strings.Contains(token, " ") && (strings.Contains(token, "/") || slices.Contains(extensions, filepath.Ext(token)))
	if !exact && !pathLike {
		return false, Finding{}
	}
	if !exact && !slices.ContainsFunc(roots, func(root string) bool { return strings.HasPrefix(token, root) }) {
		message := fmt.Sprintf("artifact '%s' looks like a path but is not under a supported root (%s, %s)", token, semanticArtifactRoots, semanticArtifactFiles)
		return false, row.finding("coverage-artifact-unsupported", message)
	}
	name, err := researchPath(repo, token)
	if err != nil {
		return false, row.finding("coverage-artifact-escape", "artifact path escapes the repo root: "+token)
	}
	if _, err := repo.root.Stat(name); err != nil {
		return false, row.finding("coverage-artifact-missing", "artifact path does not exist: "+token)
	}
	return true, Finding{}
}

func semanticCoverageInventory(ctx context.Context, repo *repository, rows []semanticCoverageRow) (Report, error) {
	resolver, err := newSemanticCoverageImports(ctx, repo)
	if err != nil {
		return Report{}, err
	}
	sorted := slices.Clone(rows)
	sort.SliceStable(sorted, func(i, j int) bool { return strings.ToLower(sorted[i].family) < strings.ToLower(sorted[j].family) })
	var report strings.Builder
	report.WriteString("Semantic coverage report (SEM-200, ADR-016)\n\n")
	for _, status := range semanticStatuses() {
		group := slices.DeleteFunc(slices.Clone(sorted), func(row semanticCoverageRow) bool { return row.status != status })
		_, _ = fmt.Fprintf(&report, "## %s (%d)\n", status, len(group))
		for _, row := range group {
			owners := strings.Join(row.owners, ", ")
			if owners == "" {
				owners = "—"
			}
			_, _ = fmt.Fprintf(&report, "  - %s [%s]: %d test(s), %d phase(s), %s\n", row.family, owners, len(row.tests()), len(row.phases), resolver.inventory(ctx, row))
		}
		report.WriteByte('\n')
	}
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	return Report{Text: strings.TrimRight(report.String(), " \t\r\n") + "\n"}, nil
}
