package governance

import (
	"regexp"
	"slices"
	"strings"
)

const (
	errLicenseExpression = selectionError("license expression is missing or malformed")
	errLicenseSelection  = selectionError("selected license does not satisfy the original terms")

	licenseExpressionBytes  = 8192
	licenseExpressionTokens = 256

	licenseOr   = "OR"
	licenseAnd  = "AND"
	licenseWith = "WITH"
)

var licenseToken = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9.+:-]*|[()]`)

// licenseTerms is one node of an SPDX license expression. A grant has no
// operator. A nested node with the operator of its parent is flattened.
type licenseTerms struct {
	operator string
	grant    string
	children []licenseTerms
}

func (t licenseTerms) equal(other licenseTerms) bool {
	return t.operator == other.operator && t.grant == other.grant && slices.EqualFunc(t.children, other.children, licenseTerms.equal)
}

// parseLicense parses a bounded SPDX expression. WITH binds before AND, and
// AND binds before OR.
func parseLicense(value string) (licenseTerms, error) {
	if len(value) > licenseExpressionBytes {
		return licenseTerms{}, errLicenseExpression
	}
	tokens := licenseToken.FindAllString(value, -1)
	if len(tokens) == 0 || len(tokens) > licenseExpressionTokens || strings.Join(tokens, "") != strings.Join(strings.Fields(value), "") {
		return licenseTerms{}, errLicenseExpression
	}
	parser := licenseParser{tokens: tokens}
	terms, err := parser.expression(licenseOr)
	if err != nil {
		return licenseTerms{}, err
	}
	if len(parser.tokens) > 0 {
		return licenseTerms{}, errLicenseExpression
	}
	return terms, nil
}

// licenseParser holds the tokens that are not yet parsed.
type licenseParser struct{ tokens []string }

// accept consumes the next token when it is the given one.
func (p *licenseParser) accept(token string) bool {
	if len(p.tokens) == 0 || p.tokens[0] != token {
		return false
	}
	p.tokens = p.tokens[1:]
	return true
}

// identifier consumes one license or exception identifier.
func (p *licenseParser) identifier() (string, error) {
	if len(p.tokens) == 0 || slices.Contains([]string{licenseOr, licenseAnd, licenseWith, "(", ")"}, p.tokens[0]) {
		return "", errLicenseExpression
	}
	name := p.tokens[0]
	p.tokens = p.tokens[1:]
	return name, nil
}

func (p *licenseParser) atom() (licenseTerms, error) {
	if p.accept("(") {
		terms, err := p.expression(licenseOr)
		if err == nil && !p.accept(")") {
			err = errLicenseExpression
		}
		return terms, err
	}
	grant, err := p.identifier()
	if err != nil {
		return licenseTerms{}, err
	}
	if p.accept(licenseWith) {
		exception, err := p.identifier()
		if err != nil {
			return licenseTerms{}, err
		}
		grant += " " + licenseWith + " " + exception
	}
	return licenseTerms{grant: grant}, nil
}

func (p *licenseParser) operand(operator string) (licenseTerms, error) {
	if operator == licenseOr {
		return p.expression(licenseAnd)
	}
	return p.atom()
}

func (p *licenseParser) expression(operator string) (licenseTerms, error) {
	children := []licenseTerms{}
	for {
		child, err := p.operand(operator)
		if err != nil {
			return licenseTerms{}, err
		}
		if child.operator == operator {
			children = append(children, child.children...)
		} else {
			children = append(children, child)
		}
		if !p.accept(operator) {
			break
		}
	}
	if len(children) == 1 {
		return children[0], nil
	}
	return licenseTerms{operator: operator, children: children}, nil
}

// selectedGrants returns the sorted grants of a selection. The selection must
// be one complete OR branch and must keep every AND obligation.
func selectedGrants(original, selected licenseTerms) ([]string, error) {
	switch original.operator {
	case licenseOr:
		for _, branch := range original.children {
			if grants, err := selectedGrants(branch, selected); err == nil {
				return grants, nil
			}
		}
		return nil, errLicenseSelection
	case licenseAnd:
		return conjunctiveGrants(original, selected)
	default:
		if !original.equal(selected) {
			return nil, errLicenseSelection
		}
		return []string{original.grant}, nil
	}
}

// conjunctiveGrants pairs each AND branch with a different selected term. The
// augmenting search finds a pairing when OR alternatives overlap.
func conjunctiveGrants(original, selected licenseTerms) ([]string, error) {
	if selected.operator != licenseAnd || len(original.children) != len(selected.children) {
		return nil, errLicenseSelection
	}
	options := make([]map[int][]string, len(original.children))
	for branch, terms := range original.children {
		options[branch] = map[int][]string{}
		for choice, term := range selected.children {
			if grants, err := selectedGrants(terms, term); err == nil {
				options[branch][choice] = grants
			}
		}
	}
	matched := map[int]int{}
	for branch := range options {
		if !assignLicenseBranch(branch, options, matched, map[int]bool{}) {
			return nil, errLicenseSelection
		}
	}
	grants := []string{}
	for choice, branch := range matched {
		grants = append(grants, options[branch][choice]...)
	}
	slices.Sort(grants)
	return slices.Compact(grants), nil
}

func assignLicenseBranch(branch int, options []map[int][]string, matched map[int]int, visited map[int]bool) bool {
	for choice := range options {
		if _, allowed := options[branch][choice]; !allowed || visited[choice] {
			continue
		}
		visited[choice] = true
		holder, taken := matched[choice]
		if !taken || assignLicenseBranch(holder, options, matched, visited) {
			matched[choice] = branch
			return true
		}
	}
	return false
}
