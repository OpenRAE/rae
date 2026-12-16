package governance

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var crossingAUTHeader = regexp.MustCompile(`^des \(([0-9]{1,6}), ([0-9]{1,7}), ([0-9]{1,6})\)$`)
var crossingAUTEdge = regexp.MustCompile(`^\(([0-9]{1,6}),"([a-z.-]{1,48})",([0-9]{1,6})\)$`)
var crossingAUTLines = regexp.MustCompile(`\r\n|[\n\r\v\f\x1c-\x1e]`)

func crossingHidden(label string) bool {
	switch label {
	case crossingTextInternalValidate, crossingTextInternalResolvePolicyCut, "internal.resolve-capability", "internal.prepare-record", crossingTextInternalAtomicCommit:
		return true
	default:
		return false
	}
}
func crossingVisible(label string, multi bool) bool {
	if label == "policy.cut.advance" {
		return true
	}
	if !multi {
		switch label {
		case crossingTextCrossingRequest, crossingTextCrossingDecisionPermit, crossingTextCrossingDecisionDeny, "crossing.decision.unsupported", "crossing.transform", "crossing.declassify", crossingTextCrossingDelivery, crossingTextCrossingObservation, "crossing.replay.reject":
			return true
		default:
			return false
		}
	}
	if label == crossingTextRuntimeRestart {
		return true
	}
	for _, key := range []string{"a", "b"} {
		for _, action := range []string{"request.fresh", "request.retry", "decision.permit", "decision.deny", "decision.unsupported", "decision.unresolved", crossingTextTransform, crossingTextDeclassify, "delivery", "result.permit", "result.transform", "result.declassify", "result.deny", "result.unsupported", "result.unresolved", "outcome.unknown", "replay.reject", "status.completed", "status.failed"} {
			if label == "crossing."+action+"."+key {
				return true
			}
		}
	}
	return false
}
func parseCrossingAUT(data []byte, multi bool, maxStates, maxBytes int) (crossingGraph, error) {
	fail := func(message string) (crossingGraph, error) { return crossingGraph{}, crossingInvalid(message) }
	if len(data) > maxBytes {
		return fail("AUT exceeds byte limit")
	}
	for _, b := range data {
		if b > 127 {
			return fail("invalid AUT encoding")
		}
	}
	lines := crossingAUTLines.Split(string(data), -1)
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	header := crossingAUTHeader.FindStringSubmatch(lines[0])
	if header == nil {
		return fail("invalid AUT header")
	}
	initial, _ := strconv.Atoi(header[1])
	count, _ := strconv.Atoi(header[2])
	states, _ := strconv.Atoi(header[3])
	if states < 1 || states > maxStates || initial >= states || count != len(lines)-1 {
		return fail("invalid AUT counts")
	}
	graph := crossingGraph{initial: initial, states: make([]crossingState, states), edges: make([]crossingEdge, 0, count)}
	seen := make(map[crossingEdge]bool, count)
	for _, line := range lines[1:] {
		edge, err := parseCrossingAUTEdge(line, multi, states)
		if err != nil {
			return crossingGraph{}, err
		}
		if seen[edge] {
			return fail("duplicate AUT edge")
		}
		seen[edge] = true
		graph.edges = append(graph.edges, edge)
	}
	return graph, nil
}
func renderCrossingAUT(graph crossingGraph, multi bool, maxStates, maxBytes int) ([]byte, error) {
	edges := slices.Clone(graph.edges)
	for i, edge := range edges {
		if crossingHidden(edge.label) {
			edges[i].label = crossingTextInternal
		} else if !crossingVisible(edge.label, multi) {
			return nil, crossingInvalid("undeclared semantic label")
		}
	}
	slices.SortFunc(edges, crossingEdgeCompare)
	edges = slices.Compact(edges)
	var text strings.Builder
	_, _ = fmt.Fprintf(&text, "des (%d, %d, %d)\n", graph.initial, len(edges), len(graph.states))
	for _, edge := range edges {
		_, _ = fmt.Fprintf(&text, "(%d,\"%s\",%d)\n", edge.source, edge.label, edge.target)
		if text.Len() > maxBytes {
			return nil, crossingInvalid("AUT exceeds byte limit")
		}
	}
	data := []byte(text.String())
	parsed, err := parseCrossingAUT(data, multi, maxStates, maxBytes)
	if err != nil {
		return nil, err
	}
	if parsed.initial != graph.initial || len(parsed.states) != len(graph.states) || !slices.Equal(parsed.edges, edges) {
		return nil, crossingInvalid("AUT readback mismatch")
	}
	return data, nil
}

func parseCrossingAUTEdge(line string, multi bool, states int) (crossingEdge, error) {
	parts := crossingAUTEdge.FindStringSubmatch(line)
	if parts == nil {
		return crossingEdge{}, crossingInvalid("invalid AUT edge")
	}
	left, _ := strconv.Atoi(parts[1])
	right, _ := strconv.Atoi(parts[3])
	label := parts[2]
	if left >= states || right >= states || (label != crossingTextInternal && !crossingVisible(label, multi)) {
		return crossingEdge{}, crossingInvalid("invalid AUT label or endpoint")
	}
	return crossingEdge{left, label, right}, nil
}
