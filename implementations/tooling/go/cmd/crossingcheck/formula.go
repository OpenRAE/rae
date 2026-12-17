package main

import (
	"regexp"
	"slices"
	"strings"
)

type formula struct {
	op, label   string
	left, right *formula
}
type formulaParser struct {
	tokens          []string
	position, nodes int
}

func parseFormula(raw []byte) (*formula, error) {
	if len(raw) > 65536 {
		return nil, invalid(errorFormulaBudgetExceeded)
	}
	for _, b := range raw {
		if b > 127 {
			return nil, invalid(errorInvalidFormulaSyntax)
		}
	}
	text := strings.TrimSpace(string(raw))
	tokens := []string{}
	pattern := regexp.MustCompile(`^[ \t\r\n\v\f]*(true|false|&&|\|\||[!()]|[<\[][a-z.*-]{1,48}[>\]])`)
	for len(text) > 0 {
		m := pattern.FindStringSubmatchIndex(text)
		if m == nil {
			return nil, invalid(errorInvalidFormulaSyntax)
		}
		tokens = append(tokens, text[m[2]:m[3]])
		text = text[m[1]:]
		if len(tokens) > 1536 {
			return nil, invalid(errorFormulaBudgetExceeded)
		}
	}
	p := formulaParser{tokens: tokens}
	node, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	if p.position != len(tokens) {
		return nil, invalid(errorInvalidFormulaSyntax)
	}
	return node, nil
}

func (p *formulaParser) peek() string {
	if p.position >= len(p.tokens) {
		return ""
	}
	return p.tokens[p.position]
}
func (p *formulaParser) node(op, label string, left, right *formula) (*formula, error) {
	p.nodes++
	if p.nodes > 512 {
		return nil, invalid(errorFormulaBudgetExceeded)
	}
	return &formula{op, label, left, right}, nil
}
func (p *formulaParser) expression(depth int) (*formula, error) {
	return p.binary("||", depth, p.conjunction)
}
func (p *formulaParser) conjunction(depth int) (*formula, error) {
	return p.binary("&&", depth, p.atom)
}
func (p *formulaParser) binary(op string, depth int, operand func(int) (*formula, error)) (*formula, error) {
	left, err := operand(depth + 1)
	if err != nil {
		return nil, err
	}
	for p.peek() == op {
		p.position++
		right, err := operand(depth + 1)
		if err != nil {
			return nil, err
		}
		left, err = p.node(op, "", left, right)
		if err != nil {
			return nil, err
		}
	}
	return left, nil
}
func (p *formulaParser) atom(depth int) (*formula, error) {
	if depth > 64 {
		return nil, invalid(errorFormulaBudgetExceeded)
	}
	token := p.peek()
	if token == "" {
		return nil, invalid(errorInvalidFormulaSyntax)
	}
	p.position++
	switch token {
	case termTrue, termFalse:
		return p.node(token, "", nil, nil)
	case "!":
		child, err := p.atom(depth + 1)
		if err != nil {
			return nil, err
		}
		return p.node("!", "", child, nil)
	case "(":
		child, err := p.expression(depth + 1)
		if err != nil {
			return nil, err
		}
		if p.peek() != ")" {
			return nil, invalid(errorInvalidFormulaSyntax)
		}
		p.position++
		return child, nil
	default:
		return p.modality(token, depth)
	}
}

func renderFormula(n *formula) string {
	switch n.op {
	case termTrue, termFalse:
		return n.op
	case "!":
		return "!(" + renderFormula(n.left) + ")"
	case "&&", "||":
		return "(" + renderFormula(n.left) + n.op + renderFormula(n.right) + ")"
	case "<":
		return "<" + n.label + ">" + renderFormula(n.left)
	default:
		return "[" + n.label + "]" + renderFormula(n.left)
	}
}

type formulaGraph struct {
	graph   autGraph
	reverse map[string]map[int][]int
	work    int
}

func witnessGraph(raw []byte) (autGraph, error) {
	g, err := parseAUT(raw, singleVisible(), 512, 65536)
	if err != nil {
		return g, err
	}
	if len(g.Edges) > 4096 {
		return autGraph{}, invalid("witness graph budget exceeded")
	}
	return g, nil
}
func formulaTruth(raw []byte, n *formula) (bool, error) {
	g, err := witnessGraph(raw)
	if err != nil {
		return false, err
	}
	eval := formulaGraph{graph: g, reverse: map[string]map[int][]int{}}
	for _, e := range g.Edges {
		label := e.Label
		if label == termInternal {
			label = termTau
		}
		if eval.reverse[label] == nil {
			eval.reverse[label] = map[int][]int{}
		}
		eval.reverse[label][e.To] = append(eval.reverse[label][e.To], e.From)
	}
	truth, err := eval.evaluate(n, 0)
	if err != nil {
		return false, err
	}
	return truth[g.Initial], nil
}
func (f *formulaGraph) predecessors(label string, targets []bool) ([]bool, error) {
	set := make([]bool, f.graph.States)
	queue := formulaTargets(targets, set, label == termTauClosure)
	key := label
	if key == termTauClosure {
		key = termTau
	}
	for cursor := 0; cursor < len(queue); cursor++ {
		sources := f.reverse[key][queue[cursor]]
		f.work += len(sources) + 1
		if f.work > 2000000 {
			return nil, invalid("formula evaluation budget exceeded")
		}
		for _, source := range sources {
			if label == termTauClosure && !set[source] {
				queue = append(queue, source)
			}
			set[source] = true
		}
	}
	return set, nil
}
func (f *formulaGraph) evaluate(n *formula, depth int) ([]bool, error) {
	if depth > 64 {
		return nil, invalid(errorFormulaBudgetExceeded)
	}
	result := make([]bool, f.graph.States)
	if n.op == termTrue {
		for i := range result {
			result[i] = true
		}
		return result, nil
	}
	if n.op == termFalse {
		return result, nil
	}
	left, err := f.evaluate(n.left, depth+1)
	if err != nil {
		return nil, err
	}
	switch n.op {
	case "!":
		negate(left)
		return left, nil
	case "&&", "||":
		return f.boolean(n, left, depth)
	case "[":
		negate(left)
		pre, err := f.predecessors(n.label, left)
		if err != nil {
			return nil, err
		}
		negate(pre)
		return pre, nil
	default:
		return f.predecessors(n.label, left)
	}
}
func checkFormula(left, right, candidate []byte) ([]byte, error) {
	n, err := parseFormula(candidate)
	if err != nil {
		return nil, err
	}
	l, err := formulaTruth(left, n)
	if err != nil {
		return nil, err
	}
	r, err := formulaTruth(right, n)
	if err != nil {
		return nil, err
	}
	if !l || r {
		return nil, invalid("formula does not distinguish ordered inputs")
	}
	return []byte(renderFormula(n) + "\n"), nil
}

func (p *formulaParser) modality(token string, depth int) (*formula, error) {
	if len(token) < 3 || (token[0] != '<' && token[0] != '[') {
		return nil, invalid(errorInvalidFormulaSyntax)
	}
	label := token[1 : len(token)-1]
	closing := byte('>')
	if token[0] == '[' {
		closing = ']'
	}
	if token[len(token)-1] != closing || label != termTau && label != termTauClosure && !slices.Contains(singleVisible(), label) {
		return nil, invalid("invalid formula label")
	}
	child, err := p.atom(depth + 1)
	if err != nil {
		return nil, err
	}
	return p.node(token[:1], label, child, nil)
}

func formulaTargets(targets, set []bool, closure bool) []int {
	queue := []int{}
	for id, yes := range targets {
		if yes {
			queue = append(queue, id)
			if closure {
				set[id] = true
			}
		}
	}
	return queue
}

func negate(set []bool) {
	for i := range set {
		set[i] = !set[i]
	}
}
func (f *formulaGraph) boolean(n *formula, left []bool, depth int) ([]bool, error) {
	result := make([]bool, f.graph.States)
	right, err := f.evaluate(n.right, depth+1)
	if err != nil {
		return nil, err
	}
	for i := range result {
		if n.op == "&&" {
			result[i] = left[i] && right[i]
		} else {
			result[i] = left[i] || right[i]
		}
	}
	return result, nil
}
