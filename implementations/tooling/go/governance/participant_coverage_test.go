package governance

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// These tests keep the participant semantic coverage matrix in agreement with
// its clause sources, in both directions. A review decides whether a cited test
// exercises the whole clause.

const (
	coverageDir      = "specs/formal/participant-semantics/"
	coverageReadme   = coverageDir + "README.md"
	coverageIndex    = coverageDir + "semantic-coverage.md"
	coverageParts    = coverageDir + "semantic-coverage"
	coverageBehavior = "specs/formal/participant-behavior-model/README.md"
	coverageRuntime  = "specs/formal/participant-runtime/README.md"
	coverageHeader   = "| Facet | Clause | Requirement(s) | Excerpt | Normative location | Contract | Implementation | Tests | Evidence class | Coverage | Owner | Acceptance test |"
	coverageDash     = "—"
	runtimeModule    = "OpenRAE/runtime/implementations/go/runtime/"
	formalModelDir   = "implementations/tooling/go/internal/formalmodel/"
	crossingModelDir = "implementations/tooling/go/cmd/crossingcheck/"
	classRuntime     = "runtime-test"
	classExecutable  = "executable-invariant"
	classProof       = "proof"
	coverageCovered  = "covered"
)

var (
	coverageCode     = regexp.MustCompile("`([^`]+)`")
	coverageUID      = regexp.MustCompile(`\b[A-Z]{3}-\d{3}\b`)
	coveragePath     = regexp.MustCompile(`^[\w./-]+(?:\.[a-z]+|/)$`)
	coverageOwner    = regexp.MustCompile(`#(\d+)`)
	coverageRelation = regexp.MustCompile("relation `([a-z0-9-]+)`")
	coverageTestRef  = regexp.MustCompile(`^[\w./-]+_test\.go::Test\w+$`)
	coverageSection  = regexp.MustCompile(`^## (SEM-\d{3}.*?) - `)
	coverageClause   = regexp.MustCompile(`(?ms)^### (I\d+) - .+?\n\n(.+?)\n\n`)
	coverageModel    = regexp.MustCompile(`(?m)^\| (PBM-\d+) \| (.+?) \| (.+?) \|$`)
	coverageOracle   = regexp.MustCompile(`\{"(I\d+)", "[^"]+", \[\]string\{([^}]*)\}`)
)

type participantCoverageRow struct {
	part, facet, clause, requirements, excerpt, location, contract string
	implementation, tests, classes, coverage, owner, acceptance    string
}

type coverageMatrix struct {
	root fs.FS
	rows []participantCoverageRow
}

func loadCoverageMatrix(t *testing.T) coverageMatrix {
	t.Helper()
	m := coverageMatrix{root: os.DirFS("../../../..")}
	parts, err := fs.Glob(m.root, coverageParts+"/*.md")
	if err != nil || len(parts) == 0 {
		t.Fatalf("coverage parts = %v, %v", parts, err)
	}
	for _, part := range parts {
		for _, c := range coverageTable(m.text(t, part), coverageHeader) {
			if len(c) != 12 {
				t.Fatalf("%s: a row has %d cells", part, len(c))
			}
			m.rows = append(m.rows, participantCoverageRow{path.Base(part), c[0], strings.Trim(c[1], "`"), c[2], c[3], c[4], c[5], c[6], c[7], c[8], c[9], c[10], c[11]})
		}
	}
	return m
}

func (m coverageMatrix) text(t *testing.T, name string) string {
	t.Helper()
	raw, err := fs.ReadFile(m.root, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (m coverageMatrix) exists(name string) bool {
	_, err := fs.Stat(m.root, strings.TrimSuffix(name, "/"))
	return err == nil
}

// resolves reports whether a file or a test function exists. The runtime
// repository owns its tests, so a reference to it names only a package.
func (m coverageMatrix) resolves(t *testing.T, reference string) bool {
	t.Helper()
	if name, runtime := strings.CutPrefix(reference, runtimeModule); runtime {
		return slices.Contains([]string{"conformance", "control", "httpapi", "result"}, name)
	}
	name, function, named := strings.Cut(reference, "::")
	if !m.exists(name) {
		return false
	}
	return !named || strings.HasSuffix(name, "_test.go") && strings.Contains(m.text(t, name), "\nfunc "+function+"(")
}

func coverageTable(text, header string) [][]string {
	var rows [][]string
	inside := false
	for line := range strings.SplitSeq(text, "\n") {
		switch {
		case line == header:
			inside = true
		case !inside || strings.HasPrefix(line, "| ---"):
		case strings.HasPrefix(line, "|"):
			cells := strings.Split(strings.Trim(line, "|"), "|")
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			rows = append(rows, cells)
		default:
			inside = false
		}
	}
	return rows
}

func coveragePlain(text string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(text, "`", "")), " ")
}

func coverageTokens(cell string) []string {
	var tokens []string
	for _, match := range coverageCode.FindAllStringSubmatch(cell, -1) {
		tokens = append(tokens, match[1])
	}
	return tokens
}

func coveragePaths(cell string) []string {
	return slices.DeleteFunc(coverageTokens(cell), func(token string) bool {
		return !strings.Contains(token, "/") || !coveragePath.MatchString(token)
	})
}

func (row participantCoverageRow) owners() []string {
	declared, _, _ := strings.Cut(row.owner, "(")
	return coverageOwner.FindAllString(declared, -1)
}

func (row participantCoverageRow) evidence() (map[string][]string, []string) {
	groups, order := map[string][]string{}, []string{}
	if row.tests == coverageDash {
		return groups, order
	}
	for part := range strings.SplitSeq(row.tests, "; ") {
		class, references, _ := strings.Cut(part, ": ")
		groups[class], order = coverageTokens(references), append(order, class)
	}
	return groups, order
}

func (m coverageMatrix) readmeSections(t *testing.T) map[string][]string {
	t.Helper()
	sections, current := map[string][]string{}, ""
	for line := range strings.SplitSeq(m.text(t, coverageReadme), "\n") {
		if strings.HasPrefix(line, "## ") {
			current = ""
			if match := coverageSection.FindStringSubmatch(line); match != nil {
				current = match[1]
			}
		} else if current != "" {
			sections[current] = append(sections[current], line)
		}
	}
	return sections
}

// coverageList returns the items of the list that follows a label.
func coverageList(t *testing.T, lines []string, label string) []string {
	t.Helper()
	start := slices.Index(lines, label)
	if start < 0 {
		t.Fatalf("the source has no %q", label)
	}
	var items []string
	for _, line := range lines[start+1:] {
		switch item, listed := strings.CutPrefix(line, "- "); {
		case listed:
			items = append(items, item)
		case strings.HasPrefix(line, "  ") && len(items) != 0:
			items[len(items)-1] += " " + line
		case strings.TrimSpace(line) != "" || len(items) != 0:
			return items
		}
	}
	return items
}

func (m coverageMatrix) expectedClauses(t *testing.T) map[string]string {
	t.Helper()
	expected, sections := map[string]string{}, m.readmeSections(t)
	for _, uid := range []string{"SEM-208", "SEM-209", "SEM-210", "SEM-212", "SEM-213", "SEM-215"} {
		for i, text := range coverageList(t, sections[uid], "Design commitments:") {
			expected[uid+".C"+strconv.Itoa(i+1)] = coveragePlain(text)
		}
	}
	for i, label := range []string{"Precondition classes:", "Effect classes:", "Failure classes:"} {
		if len(coverageList(t, sections["SEM-211"], label)) == 0 {
			t.Errorf("SEM-211 has no %s", label)
		}
		expected["SEM-211.C"+strconv.Itoa(i+1)] = strings.TrimSuffix(label, ":")
	}
	for _, match := range coverageClause.FindAllStringSubmatch(m.text(t, coverageReadme), -1) {
		expected[match[1]] = coveragePlain(match[2])
	}
	for _, match := range coverageModel.FindAllStringSubmatch(m.text(t, coverageBehavior), -1) {
		expected[match[1]] = coveragePlain(match[2])
	}
	return expected
}

func TestParticipantCoverageClausesMatchTheirSources(t *testing.T) {
	m := loadCoverageMatrix(t)
	expected := m.expectedClauses(t)
	seen := map[string]bool{}
	for _, row := range m.rows {
		if seen[row.clause] {
			t.Errorf("%s has two rows", row.clause)
		}
		seen[row.clause] = true
		if strings.HasSuffix(row.clause, ".F") || strings.HasPrefix(row.clause, "PRT-") {
			continue
		}
		text, known := expected[row.clause]
		if !known || row.excerpt == "" || !strings.HasPrefix(text, coveragePlain(row.excerpt)) {
			t.Errorf("%s: excerpt %q differs from %q", row.clause, row.excerpt, text)
		}
	}
	for clause := range expected {
		if !seen[clause] {
			t.Errorf("%s has no row", clause)
		}
	}
}

func TestParticipantCoverageNamesEachSpecification(t *testing.T) {
	m := loadCoverageMatrix(t)
	var locations, families, requirements strings.Builder
	for _, row := range m.rows {
		locations.WriteString(row.location + " ")
		requirements.WriteString(row.requirements + " ")
		if strings.HasSuffix(row.clause, ".F") {
			families.WriteString(row.location + " ")
		}
	}
	for label := range m.readmeSections(t) {
		if !regexp.MustCompile(`§ ` + regexp.QuoteMeta(label) + `(?:[^\w-]|$)`).MatchString(locations.String()) {
			t.Errorf("section %s has no row", label)
		}
	}
	specifications, err := fs.Glob(m.root, coverageDir+"*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range specifications {
		if name != coverageReadme && name != coverageIndex && !strings.Contains(families.String(), name+"`") {
			t.Errorf("%s has no family row", name)
		}
	}
	for _, item := range coverageList(t, strings.Split(m.text(t, coverageReadme), "\n"), "This document is the issue #71 formal design artifact for:") {
		if uid := coverageUID.FindString(item); uid == "" || !strings.Contains(requirements.String(), uid) {
			t.Errorf("declared scope %q has no row", item)
		}
	}
}

func TestParticipantCoverageIndexMatchesItsParts(t *testing.T) {
	m := loadCoverageMatrix(t)
	index := m.text(t, coverageIndex)
	counts, open := map[string]int{}, map[string]string{}
	for _, row := range m.rows {
		counts["["+row.part+"](semantic-coverage/"+row.part+")"]++
		if row.coverage != coverageCovered {
			open["`"+row.clause+"`"] = row.part + " " + strings.Join(row.owners(), ", ")
		}
	}
	listed, listedOpen := map[string]int{}, map[string]string{}
	for _, c := range coverageTable(index, "| Part | Rows | Clauses |") {
		listed[c[0]], _ = strconv.Atoi(c[1])
	}
	for _, c := range coverageTable(index, "| Clause | Part | Owner(s) |") {
		listedOpen[c[0]] = c[1] + " " + c[2]
	}
	if !maps.Equal(counts, listed) {
		t.Errorf("part counts = %v; the index has %v", counts, listed)
	}
	if !maps.Equal(open, listedOpen) {
		t.Errorf("open rows = %v; the index has %v", open, listedOpen)
	}
	total := "Of the " + strconv.Itoa(len(m.rows)) + " rows, " + strconv.Itoa(len(m.rows)-len(open)) + " are `covered`"
	if !strings.Contains(index, total) || len(coverageTable(index, coverageHeader)) != 0 {
		t.Errorf("the index must state %q and hold no matrix row", total)
	}
}

func TestParticipantCoverageUsesClosedVocabularies(t *testing.T) {
	facets := map[string]bool{"behavior": false, "interaction": false, "visibility": false, "timing": false, "causality": false, "outcomes": false}
	for _, row := range loadCoverageMatrix(t).rows {
		if _, known := facets[row.facet]; !known {
			t.Errorf("%s: facet %q", row.clause, row.facet)
		}
		facets[row.facet] = true
		_, order := row.evidence()
		for _, class := range order {
			if !slices.Contains([]string{classExecutable, "bounded-model-check", classRuntime, classProof}, class) {
				t.Errorf("%s: evidence class %q", row.clause, class)
			}
		}
		if want := strings.Join(order, ", "); row.classes != want {
			t.Errorf("%s: classes %q; want %q", row.clause, row.classes, want)
		}
	}
	for facet, used := range facets {
		if !used {
			t.Errorf("facet %s has no row", facet)
		}
	}
}

// checkEvidenceClass keeps tests of an abstract model apart from tests that
// drive shipped code.
func checkEvidenceClass(t *testing.T, clause, class string, tests []string) {
	t.Helper()
	for _, test := range tests {
		abstract := strings.HasPrefix(test, formalModelDir) || strings.HasPrefix(test, crossingModelDir)
		if class == classRuntime && abstract || class == classExecutable && !abstract {
			t.Errorf("%s: %s is not %s evidence", clause, test, class)
		}
	}
}

func TestParticipantCoverageReferencesResolve(t *testing.T) {
	m := loadCoverageMatrix(t)
	for _, row := range m.rows {
		evidence, _ := row.evidence()
		references := slices.Concat(coveragePaths(row.location), coveragePaths(row.contract), coverageTokens(row.implementation))
		for class, tests := range evidence {
			references = append(references, tests...)
			checkEvidenceClass(t, row.clause, class, tests)
		}
		for _, reference := range references {
			if !m.resolves(t, reference) {
				t.Errorf("%s: %s does not resolve", row.clause, reference)
			}
		}
	}
}

func TestParticipantCoverageFollowsItsEvidence(t *testing.T) {
	for _, row := range loadCoverageMatrix(t).rows {
		evidence, _ := row.evidence()
		if row.coverage == coverageCovered {
			if row.contract == coverageDash || row.implementation == coverageDash || len(evidence[classRuntime]) == 0 || row.owner != coverageDash || row.acceptance != coverageDash {
				t.Errorf("%s: a covered row needs a contract, an implementation and a runtime test, and no owner", row.clause)
			}
			continue
		}
		want := "uncovered"
		if row.contract != coverageDash || row.implementation != coverageDash || row.tests != coverageDash {
			want = "partial"
		}
		if row.coverage != want {
			t.Errorf("%s: coverage %q; want %q", row.clause, row.coverage, want)
		}
		acceptance := coverageTokens(row.acceptance)
		if owners := row.owners(); len(owners) == 0 || slices.Contains(owners, "#219") || len(acceptance) == 0 || !coverageTestRef.MatchString(acceptance[0]) {
			t.Errorf("%s: an open row needs an open owner and a Go acceptance test", row.clause)
		}
	}
}

func TestParticipantCoverageRelationsAreCatalogued(t *testing.T) {
	m := loadCoverageMatrix(t)
	var catalog struct {
		Relations map[string]json.RawMessage `json:"relations"`
	}
	if err := json.Unmarshal([]byte(m.text(t, "contracts/concept-authority/behavioral-relations-v1.json")), &catalog); err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, row := range m.rows {
		for _, match := range coverageRelation.FindAllStringSubmatch(row.location, -1) {
			named++
			if catalog.Relations[match[1]] == nil {
				t.Errorf("%s: relation %s is not in the catalog", row.clause, match[1])
			}
		}
	}
	if named == 0 {
		t.Error("no row names a relation")
	}
}

// coverageUIDs returns the sorted distinct requirement identities of a text.
func coverageUIDs(text string) string {
	uids := coverageUID.FindAllString(text, -1)
	slices.Sort(uids)
	return strings.Join(slices.Compact(uids), ", ")
}

func TestParticipantCoverageRequirementsComeFromTheirSources(t *testing.T) {
	m := loadCoverageMatrix(t)
	want := map[string]string{}
	for _, match := range coverageOracle.FindAllStringSubmatch(m.text(t, formalModelDir+"progression_test.go"), -1) {
		want[match[1]] = coverageUIDs(match[2])
	}
	for _, match := range coverageModel.FindAllStringSubmatch(m.text(t, coverageBehavior), -1) {
		want[match[1]] = coverageUIDs(match[3])
	}
	scope := coverageUIDs(strings.Join(coverageList(t, strings.Split(m.text(t, coverageRuntime), "\n"), "This document is the issue #74 formal design artifact for:"), " "))
	checked := 0
	for _, row := range m.rows {
		source, known := want[row.clause]
		if strings.HasPrefix(row.clause, "PRT-") {
			source, known = scope, true
		}
		if !known {
			continue
		}
		checked++
		if got := coverageUIDs(row.requirements); got != source {
			t.Errorf("%s: requirements %s; want %s", row.clause, got, source)
		}
	}
	if checked != 34 {
		t.Errorf("%d rows have a requirement source; want 34", checked)
	}
}

func TestBehaviorSpecificationMatchesItsPublishedSchema(t *testing.T) {
	m := loadCoverageMatrix(t)
	_, block, _ := strings.Cut(m.text(t, coverageBehavior), "BehaviorSpecification =\n")
	block, _, _ = strings.Cut(block, "```")
	var documented []string
	for entry := range strings.FieldsSeq(block) {
		if stem, plural := strings.CutSuffix(entry, "y*"); plural {
			entry = stem + "ies"
		} else if stem, plural := strings.CutSuffix(entry, "*"); plural {
			entry = stem + "s"
		}
		// The mapping key holds spec_id, so it is not a field of the model.
		if entry = strings.TrimSuffix(entry, "?"); entry != "spec_id" {
			documented = append(documented, entry)
		}
	}
	slices.Sort(documented)
	var schema struct {
		Definitions map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal([]byte(m.text(t, "contracts/schemas/sdl/sdl-authoring-input-v1.json")), &schema); err != nil {
		t.Fatal(err)
	}
	if published := slices.Sorted(maps.Keys(schema.Definitions["ParticipantBehaviorSpecification"].Properties)); !slices.Equal(documented, published) {
		t.Errorf("documented fields = %v; the schema has %v", documented, published)
	}
}

func TestParticipantSpecificationPathsExist(t *testing.T) {
	m := loadCoverageMatrix(t)
	for _, document := range []string{coverageReadme, coverageBehavior} {
		checked := 0
		// A code span without a space, so that a code fence cannot shift the pairs.
		for _, match := range regexp.MustCompile("`([^`\\s]+)`").FindAllStringSubmatch(m.text(t, document), -1) {
			name := match[1]
			if !strings.Contains(name, "/") || !coveragePath.MatchString(name) || strings.HasPrefix(name, "OpenRAE/") {
				continue
			}
			checked++
			if !m.exists(name) && !m.exists(path.Join(path.Dir(document), name)) {
				t.Errorf("%s: %s does not exist", document, name)
			}
		}
		if checked == 0 {
			t.Errorf("%s names no path", document)
		}
	}
}

func TestParticipantWaiversHaveMatrixOwners(t *testing.T) {
	m := loadCoverageMatrix(t)
	var owners []string
	for _, row := range m.rows {
		if row.coverage != coverageCovered {
			owners = append(owners, row.owners()...)
		}
	}
	var ledger struct {
		Entries []struct {
			Subsystem string `yaml:"subsystem"`
			Waived    []struct {
				Tracking []string `yaml:"tracking"`
			} `yaml:"waived_artifacts"`
		} `yaml:"entries"`
	}
	if err := yaml.Unmarshal([]byte(m.text(t, "specs/formal/assurance-fulfillment.yaml")), &ledger); err != nil {
		t.Fatal(err)
	}
	for _, entry := range ledger.Entries {
		if !slices.Contains([]string{"participant-semantics", "participant-behavior-model", "participant-runtime"}, entry.Subsystem) {
			continue
		}
		var tracked []string
		for _, waiver := range entry.Waived {
			tracked = append(tracked, waiver.Tracking...)
		}
		for _, issue := range tracked {
			if !slices.Contains(owners, "#"+strings.TrimPrefix(issue, "#")) {
				t.Errorf("%s: waiver issue %s owns no open row", entry.Subsystem, issue)
			}
		}
	}
}

func TestParticipantDecisionCrosswalkIsCurrent(t *testing.T) {
	m := loadCoverageMatrix(t)
	var decisions []string
	for _, c := range coverageTable(m.text(t, coverageIndex), "| Decision | ADR file | Status | Normative surface | Evidence |") {
		decision := strings.Trim(c[0], "`")
		decisions = append(decisions, decision)
		source := coverageTokens(c[1])[0]
		if number, _ := assuranceADRNumber(path.Base(source)); decision != "ADR-"+strings.Repeat("0", 3-len(strconv.Itoa(number)))+strconv.Itoa(number) {
			t.Errorf("%s names %s", decision, source)
		}
		if live := regexp.MustCompile(`(?m)^## Status\s+(\w+)`).FindStringSubmatch(m.text(t, source)); live == nil || !strings.EqualFold(live[1], c[2]) {
			t.Errorf("%s status %q differs from its record %v", decision, c[2], live)
		}
		evidence, normative := coverageTokens(c[4]), coveragePaths(c[3])
		if len(evidence) == 0 || len(normative) == 0 {
			t.Errorf("%s needs a normative path and evidence", decision)
		}
		for _, reference := range append(normative, evidence...) {
			if !m.resolves(t, reference) {
				t.Errorf("%s: %s does not resolve", decision, reference)
			}
		}
	}
	if want := []string{"ADR-067", "ADR-083", "ADR-095", "ADR-108", "ADR-109", "ADR-110", "ADR-111", "ADR-112", "ADR-113", "ADR-114", "ADR-115"}; !slices.Equal(decisions, want) {
		t.Errorf("decisions = %v; want %v", decisions, want)
	}
}
