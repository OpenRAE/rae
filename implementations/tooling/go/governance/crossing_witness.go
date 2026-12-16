package governance

import (
	"regexp"
	"strings"
)

type crossingFormula struct {
	op, label   string
	left, right *crossingFormula
}
type crossingFormulaParser struct {
	tokens    []string
	at, nodes int
}

var crossingFormulaToken = regexp.MustCompile(`^[ \t\r\n\v\f]*(true|false|&&|\|\||[!()]|[<\[][a-z.*-]{1,48}[>\]])`)

func parseCrossingFormula(raw []byte) (*crossingFormula, error) {
	if len(raw) > 65536 {
		return nil, crossingInvalid("formula budget exceeded")
	}
	for _, b := range raw {
		if b > 127 {
			return nil, crossingInvalid("invalid formula syntax")
		}
	}
	text := strings.TrimSpace(string(raw))
	p := crossingFormulaParser{}
	for len(text) > 0 {
		match := crossingFormulaToken.FindStringSubmatch(text)
		if match == nil {
			return nil, crossingInvalid("invalid formula syntax")
		}
		p.tokens = append(p.tokens, match[1])
		text = text[len(match[0]):]
		if len(p.tokens) > 1536 {
			return nil, crossingInvalid("formula budget exceeded")
		}
	}
	tree, err := p.binary("||", 0)
	if err != nil {
		return nil, err
	}
	if p.at != len(p.tokens) {
		return nil, crossingInvalid("invalid formula syntax")
	}
	return tree, nil
}
func (p *crossingFormulaParser) peek() string {
	if p.at >= len(p.tokens) {
		return ""
	}
	return p.tokens[p.at]
}
func (p *crossingFormulaParser) node(op, label string, left, right *crossingFormula) (*crossingFormula, error) {
	p.nodes++
	if p.nodes > 512 {
		return nil, crossingInvalid("formula budget exceeded")
	}
	return &crossingFormula{op, label, left, right}, nil
}
func (p *crossingFormulaParser) binary(op string, depth int) (*crossingFormula, error) {
	operand := p.atom
	if op == "||" {
		operand = func(d int) (*crossingFormula, error) { return p.binary("&&", d) }
	}
	left, err := operand(depth + 1)
	if err != nil {
		return nil, err
	}
	for p.peek() == op {
		p.at++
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
func (p *crossingFormulaParser) atom(depth int) (*crossingFormula, error) {
	if depth > 64 {
		return nil, crossingInvalid("formula budget exceeded")
	}
	token := p.peek()
	p.at++
	switch token {
	case trueLiteral, crossingTextFalse:
		return p.node(token, "", nil, nil)
	case "!":
		child, err := p.atom(depth + 1)
		if err != nil {
			return nil, err
		}
		return p.node(token, "", child, nil)
	case "(":
		tree, err := p.binary("||", depth+1)
		if err != nil {
			return nil, err
		}
		if p.peek() != ")" {
			return nil, crossingInvalid("invalid formula syntax")
		}
		p.at++
		return tree, nil
	}
	return p.modal(token, depth)
}

func (p *crossingFormulaParser) modal(token string, depth int) (*crossingFormula, error) {
	if len(token) >= 3 && (token[0] == '<' || token[0] == '[') {
		label := token[1 : len(token)-1]
		closing := byte('>')
		if token[0] == '[' {
			closing = ']'
		}
		if token[len(token)-1] != closing || (!crossingVisible(label, false) && label != crossingTextTau && label != crossingTextTauStar) {
			return nil, crossingInvalid("invalid formula label")
		}
		child, err := p.atom(depth + 1)
		if err != nil {
			return nil, err
		}
		return p.node(token[:1], label, child, nil)
	}
	return nil, crossingInvalid("invalid formula syntax")
}

func (f *crossingFormula) render() string {
	switch f.op {
	case trueLiteral, crossingTextFalse:
		return f.op
	case "!":
		return "!(" + f.left.render() + ")"
	case "&&", "||":
		return "(" + f.left.render() + f.op + f.right.render() + ")"
	case "<":
		return "<" + f.label + ">" + f.left.render()
	default:
		return "[" + f.label + "]" + f.left.render()
	}
}
func crossingWitnessGraph(raw []byte) (crossingGraph, error) {
	g, err := parseCrossingAUT(raw, false, 512, 65536)
	if err == nil && len(g.edges) > 4096 {
		return crossingGraph{}, crossingInvalid("witness graph budget exceeded")
	}
	return g, err
}
func checkCrossingFormula(left, right, candidate []byte) ([]byte, error) {
	tree, err := parseCrossingFormula(candidate)
	if err != nil {
		return nil, err
	}
	for index, raw := range [][]byte{left, right} {
		graph, err := crossingWitnessGraph(raw)
		if err != nil {
			return nil, err
		}
		work := 0
		truth, err := tree.evaluate(graph, 0, &work)
		if err != nil {
			return nil, err
		}
		if truth[graph.initial] != (index == 0) {
			return nil, crossingInvalid("formula does not distinguish ordered inputs")
		}
	}
	return []byte(tree.render() + "\n"), nil
}
func (f *crossingFormula) evaluate(g crossingGraph, depth int, work *int) ([]bool, error) {
	if depth > 64 {
		return nil, crossingInvalid("formula budget exceeded")
	}
	truth := make([]bool, len(g.states))
	if f.op == trueLiteral || f.op == crossingTextFalse {
		for i := range truth {
			truth[i] = f.op == trueLiteral
		}
		return truth, nil
	}
	child, err := f.left.evaluate(g, depth+1, work)
	if err != nil {
		return nil, err
	}
	switch f.op {
	case "!":
		crossingInvertTruth(truth, child)
		return truth, nil
	case "&&", "||":
		other, rightErr := f.right.evaluate(g, depth+1, work)
		if rightErr != nil {
			return nil, rightErr
		}
		crossingBooleanTruth(truth, child, other, f.op)
		return truth, nil
	default:
		return f.modalTruth(g, child, truth, work)
	}
}
func crossingInvertTruth(destination, source []bool) {
	for i := range destination {
		destination[i] = !source[i]
	}
}
func crossingBooleanTruth(truth, left, right []bool, op string) {
	for i := range truth {
		if op == "&&" {
			truth[i] = left[i] && right[i]
		} else {
			truth[i] = left[i] || right[i]
		}
	}
}
func (f *crossingFormula) modalTruth(g crossingGraph, child, truth []bool, work *int) ([]bool, error) {
	if f.op == "[" {
		crossingInvertTruth(child, child)
	}
	reverse := crossingFormulaReverse(g, f.label)
	queue := crossingFormulaQueue(child, truth, f.label == crossingTextTauStar)
	for cursor := 0; cursor < len(queue); cursor++ {
		sources := reverse[queue[cursor]]
		*work += len(sources) + 1
		if *work > 2000000 {
			return nil, crossingInvalid("formula evaluation budget exceeded")
		}
		for _, source := range sources {
			if f.label == crossingTextTauStar && !truth[source] {
				queue = append(queue, source)
			}
			truth[source] = true
		}
	}
	if f.op == "[" {
		crossingInvertTruth(truth, truth)
	}
	return truth, nil
}
func crossingFormulaReverse(g crossingGraph, label string) [][]int {
	reverse := make([][]int, len(g.states))
	if label == crossingTextTau || label == crossingTextTauStar {
		label = crossingTextInternal
	}
	for _, edge := range g.edges {
		if edge.label == label {
			reverse[edge.target] = append(reverse[edge.target], edge.source)
		}
	}
	return reverse
}
func crossingFormulaQueue(child, truth []bool, reflexive bool) []int {
	queue := make([]int, 0, len(child))
	for i, match := range child {
		if match {
			queue = append(queue, i)
			if reflexive {
				truth[i] = true
			}
		}
	}
	return queue
}

func checkCrossingDivergence(left, right []byte, prefix, cycle []crossingEdge) error {
	opposing, err := crossingWitnessGraph(left)
	if err != nil {
		return err
	}
	actual, err := crossingWitnessGraph(right)
	if err != nil {
		return err
	}
	for _, edge := range opposing.edges {
		if edge.label == crossingTextInternal {
			return crossingInvalid("opposing graph has internal transitions")
		}
	}
	if len(cycle) == 0 {
		return crossingInvalid("invalid divergence witness")
	}
	edges := map[crossingEdge]bool{}
	for _, edge := range actual.edges {
		edges[edge] = true
	}

	start, err := crossingWalkDivergence(prefix, actual.initial, false, edges)
	if err != nil {
		return err
	}
	end, err := crossingWalkDivergence(cycle, start, true, edges)
	if err != nil {
		return err
	}
	if end != start {
		return crossingInvalid("divergence cycle is not closed")
	}
	return nil
}

func crossingWalkDivergence(path []crossingEdge, start int, internal bool, edges map[crossingEdge]bool) (int, error) {
	if len(path) > 512 {
		return 0, crossingInvalid("invalid divergence path")
	}
	for _, edge := range path {
		if edge.source != start || !edges[edge] || (internal && edge.label != crossingTextInternal) {
			return 0, crossingInvalid("invalid divergence path")
		}
		start = edge.target
	}
	return start, nil
}
