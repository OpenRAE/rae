package governance

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const semanticCoverageNote = "docs/explain/reference/shared-semantic-integrity.md"
const semanticNoneToken = catalogNoIdentity

type semanticCoverageRow struct {
	family, status           string
	owners, phases, evidence []string
	line                     int
}

func (row semanticCoverageRow) label() string {
	return fmt.Sprintf("row '%s' (line %d): ", row.family, row.line)
}

func (row semanticCoverageRow) finding(rule, message string) Finding {
	return finding(rule, row.label()+message, semanticCoverageNote)
}

func semanticCoverageRows(source string) ([]semanticCoverageRow, string) {
	start := regexp.MustCompile(`^#{2,4}\s+Coverage Model\s*$`)
	heading := regexp.MustCompile(`^#{1,6}\s`)
	lineBreaks := strings.NewReplacer("\v", "\n", "\f", "\n", "\x1c", "\n", "\x1d", "\n", "\x1e", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n")
	lines := strings.Split(lineBreaks.Replace(source), "\n")
	index := slices.IndexFunc(lines, func(line string) bool { return start.MatchString(strings.TrimSpace(line)) })
	if index < 0 {
		return nil, "coverage note is missing the '## Coverage Model' section"
	}
	table := semanticCoverageTable(lines[index+1:], index+2, heading)
	if len(table) < 3 {
		return nil, "coverage note's Coverage Model section has no table (need header, separator, >=1 row)"
	}
	if issue := semanticCoverageHeader(table[0].cells, table[1].cells); issue != "" {
		return nil, issue
	}
	rows := make([]semanticCoverageRow, 0, len(table)-2)
	for _, entry := range table[2:] {
		row, issue := entry.row()
		if issue != "" {
			return nil, issue
		}
		rows = append(rows, row)
	}
	return rows, ""
}

type semanticTableLine struct {
	source string
	cells  []string
	number int
}

func semanticCoverageTable(source []string, line int, heading *regexp.Regexp) []semanticTableLine {
	var table []semanticTableLine
	for index, raw := range source {
		if heading.MatchString(raw) {
			break
		}
		text := strings.TrimSpace(raw)
		if body, ok := strings.CutPrefix(text, "|"); ok {
			cells := strings.Split(body, "|")
			if cells[len(cells)-1] == "" {
				cells = cells[:len(cells)-1]
			}
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			table = append(table, semanticTableLine{source: text, cells: cells, number: line + index})
		} else if len(table) != 0 {
			break
		}
	}
	return table
}

func semanticCellList(cells []string) string {
	list := make([]any, len(cells))
	for i, cell := range cells {
		list[i] = cell
	}
	return pythonRepr(list)
}

func semanticCoverageHeader(header, separator []string) string {
	if len(header) != 5 {
		return fmt.Sprintf("Coverage Model table header must have 5 columns, found %d: %s", len(header), semanticCellList(header))
	}
	dividingCell := regexp.MustCompile(`^:?-{2,}:?$`)
	if len(separator) != 5 || slices.ContainsFunc(separator, func(cell string) bool { return !dividingCell.MatchString(cell) }) {
		return "Coverage Model table separator row is malformed: " + semanticCellList(separator)
	}
	return ""
}

func (entry semanticTableLine) row() (semanticCoverageRow, string) {
	cells := entry.cells
	if len(cells) != 5 {
		return semanticCoverageRow{}, fmt.Sprintf("Coverage Model row at line %d has %d cells, expected 5: %s", entry.number, len(cells), entry.source)
	}
	phases := semanticTokens(cells[2])
	for i, phase := range phases {
		phases[i] = strings.ToLower(phase)
	}
	return semanticCoverageRow{
		family: cells[0], owners: semanticTokens(cells[1]), phases: phases,
		evidence: semanticArtifactTokens(cells[3]), status: strings.ToLower(cells[4]), line: entry.number,
	}, ""
}

func semanticEmpty(value string) bool {
	switch strings.ToLower(value) {
	case "", "-", "—", "–", "n/a", semanticNoneToken, "tbd":
		return true
	default:
		return false
	}
}

func semanticTokens(cell string) []string {
	if semanticEmpty(cell) {
		return nil
	}
	var result []string
	for token := range strings.SplitSeq(cell, ",") {
		if value := strings.TrimSpace(token); value != "" {
			result = append(result, value)
		}
	}
	return result
}

func semanticArtifactTokens(cell string) []string {
	spans := regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(cell, -1)
	if len(spans) == 0 {
		return slices.DeleteFunc(semanticTokens(cell), semanticEmpty)
	}
	var result []string
	for _, span := range spans {
		if token := strings.TrimSpace(span[1]); !semanticEmpty(token) {
			result = append(result, token)
		}
	}
	return result
}
