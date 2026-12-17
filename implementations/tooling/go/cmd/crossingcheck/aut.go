package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type autGraph struct {
	Initial, States int
	Edges           []edge
}

func singleVisible() []string {
	return []string{termCrossingRequest, termCrossingDecisionPermit, "crossing.decision.deny", "crossing.decision.unsupported", "crossing.transform", "crossing.declassify", termCrossingDelivery, termCrossingObservation, termCrossingReplayReject, termPolicyCutAdvance}
}
func hiddenLabels() []string {
	return []string{termInternalValidate, termInternalResolvePolicyCut, termInternalResolveCapability, termInternalPrepareRecord, termInternalAtomicCommit}
}

func parseAUT(raw []byte, visible []string, maxStates, maxBytes int) (autGraph, error) {
	if len(raw) > maxBytes {
		return autGraph{}, invalid("AUT exceeds byte limit")
	}
	for _, b := range raw {
		if b > 127 {
			return autGraph{}, invalid("invalid AUT encoding")
		}
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	text = strings.Map(func(r rune) rune {
		if strings.ContainsRune("\r\v\f\x1c\x1d\x1e", r) {
			return '\n'
		}
		return r
	}, text)
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	header := regexp.MustCompile(`^des \(([0-9]{1,6}), ([0-9]{1,7}), ([0-9]{1,6})\)$`)
	if len(lines) == 0 {
		return autGraph{}, invalid("invalid AUT header")
	}
	m := header.FindStringSubmatch(lines[0])
	if m == nil {
		return autGraph{}, invalid("invalid AUT header")
	}
	decimal := func(s string) int { n, _ := strconv.Atoi(s); return n }
	g := autGraph{Initial: decimal(m[1]), States: decimal(m[3]), Edges: []edge{}}
	if g.Initial >= g.States || g.States > maxStates || decimal(m[2]) != len(lines)-1 {
		return autGraph{}, invalid("invalid AUT counts")
	}
	var err error
	g.Edges, err = parseAUTEdges(lines[1:], visible, g.States)
	return g, err
}

func renderAUT(states int, edges []edge, visible []string, maxStates, maxBytes int) ([]byte, error) {
	projected := make([]edge, 0, len(edges))
	seen := map[edge]bool{}
	for _, e := range edges {
		if slices.Contains(hiddenLabels(), e.Label) {
			e.Label = termInternal
		} else if !slices.Contains(visible, e.Label) {
			return nil, invalid("undeclared semantic label")
		}
		if !seen[e] {
			projected = append(projected, e)
			seen[e] = true
		}
	}
	slices.SortFunc(projected, edgeOrder)
	var out strings.Builder
	fmt.Fprintf(&out, "des (0, %d, %d)\n", len(projected), states)
	for _, e := range projected {
		fmt.Fprintf(&out, "(%d,\"%s\",%d)\n", e.From, e.Label, e.To)
	}
	raw := []byte(out.String())
	g, err := parseAUT(raw, visible, maxStates, maxBytes)
	if err != nil {
		return nil, err
	}
	if g.Initial != 0 || g.States != states || !slices.Equal(g.Edges, projected) {
		return nil, invalid("AUT readback mismatch")
	}
	return raw, nil
}

func parseAUTEdges(lines, visible []string, states int) ([]edge, error) {
	decimal := func(s string) int { n, _ := strconv.Atoi(s); return n }
	edges := []edge{}
	pattern := regexp.MustCompile(`^\(([0-9]{1,6}),"([a-z.-]{1,48})",([0-9]{1,6})\)$`)
	seen := map[edge]bool{}
	for _, line := range lines {
		m := pattern.FindStringSubmatch(line)
		if m == nil {
			return nil, invalid("invalid AUT edge")
		}
		e := edge{decimal(m[1]), m[2], decimal(m[3])}
		if e.From >= states || e.To >= states || e.Label != termInternal && !slices.Contains(visible, e.Label) {
			return nil, invalid("invalid AUT label or endpoint")
		}
		if seen[e] {
			return nil, invalid("duplicate AUT edge")
		}
		seen[e] = true
		edges = append(edges, e)
	}
	return edges, nil
}
