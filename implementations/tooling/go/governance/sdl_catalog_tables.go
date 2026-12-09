package governance

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	sdlCatalogTopHeading       = "## Complete top-level field catalog"
	sdlCatalogReferenceHeading = "## 6. Machine-checkable reference-edge index"
	sdlCatalogRuntimeHeading   = "## 2. Family index"
	sdlCatalogPhaseHeading     = "## Phase-specific member catalog"
)

var sdlCatalogSeparator = regexp.MustCompile(`^:?-{2,}:?$`)

type sdlCatalogRow struct {
	cells []string
	line  int
}

func sdlCatalogTable(text, heading, label string, columns int) ([]sdlCatalogRow, error) {
	const maxBytes = 512 << 10
	if len(text) > maxBytes {
		return nil, fmt.Errorf("catalog exceeds %d-byte size limit", maxBytes)
	}
	lines := pythonLines(text, false)
	start := slices.IndexFunc(lines, func(line string) bool { return strings.TrimFunc(line, pythonWhitespace) == heading })
	if start < 0 {
		return nil, fmt.Errorf("missing catalog heading: %s", heading)
	}
	table, err := sdlCatalogTableLines(lines[start+1:], start)
	if err != nil {
		return nil, err
	}
	return sdlCatalogValidateRows(table, heading, label, columns)
}

func sdlCatalogTableLines(lines []string, start int) ([]sdlCatalogRow, error) {
	const maxRows = 512
	var table []sdlCatalogRow
	for offset, line := range lines {
		if strings.HasPrefix(line, "## ") {
			break
		}
		trimmed := strings.TrimFunc(line, pythonWhitespace)
		if strings.HasPrefix(trimmed, "|") {
			cells := strings.Split(trimmed[1:], "|")
			for i := range cells {
				cells[i] = strings.TrimFunc(cells[i], pythonWhitespace)
			}
			if cells[len(cells)-1] == "" {
				cells = cells[:len(cells)-1]
			}
			table = append(table, sdlCatalogRow{cells: cells, line: start + offset + 2})
			if len(table) > maxRows+2 {
				return nil, fmt.Errorf("catalog exceeds %d-row limit", maxRows)
			}
		} else if len(table) > 0 {
			break
		}
	}
	return table, nil
}

func sdlCatalogValidateRows(table []sdlCatalogRow, heading, label string, columns int) ([]sdlCatalogRow, error) {
	quoted := pythonRepr(heading)
	if len(table) < 3 {
		return nil, fmt.Errorf("catalog under %s requires a header, separator, and data rows", quoted)
	}
	if actual := len(table[0].cells); actual != columns {
		return nil, fmt.Errorf("catalog under %s has %d columns; expected %d", quoted, actual, columns)
	}
	separator := table[1].cells
	if len(separator) != columns || slices.ContainsFunc(separator, func(cell string) bool { return !sdlCatalogSeparator.MatchString(cell) }) {
		return nil, fmt.Errorf("catalog under %s has a malformed separator row", quoted)
	}
	for _, row := range table[2:] {
		if actual := len(row.cells); actual != columns {
			return nil, fmt.Errorf("catalog row at line %d has %d columns; expected %d", row.line, actual, columns)
		}
	}
	seen := map[string]int{}
	for _, row := range table[2:] {
		key := sdlCatalogUnquote(row.cells[0])
		if prior := seen[key]; prior > 0 {
			return nil, fmt.Errorf("duplicate %s %s at lines %d and %d", label, pythonRepr(key), prior, row.line)
		}
		seen[key] = row.line
	}
	return table[2:], nil
}

func sdlCatalogUnquote(cell string) string {
	if len(cell) > 2 && cell[0] == '`' && cell[len(cell)-1] == '`' && !strings.ContainsRune(cell[1:len(cell)-1], '`') {
		return cell[1 : len(cell)-1]
	}
	return cell
}

func sdlCatalogSplit(value string) []string {
	tokens := strings.Split(value, ",")
	for i := range tokens {
		tokens[i] = strings.TrimFunc(tokens[i], pythonWhitespace)
	}
	return tokens
}
