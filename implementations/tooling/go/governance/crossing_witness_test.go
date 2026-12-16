package governance

import (
	"strings"
	"testing"
)

func TestCrossingFormulaUsesOrderedGraphsAndClosedBoundedSyntax(t *testing.T) {
	left := []byte("des (0, 1, 2)\n(0,\"crossing.decision.deny\",1)\n")
	right := []byte("des (0, 1, 2)\n(0,\"internal\",1)\n")
	raw, err := checkCrossingFormula(left, right, []byte(" <tau*> <crossing.decision.deny> true \n"))
	if err != nil || string(raw) != "<tau*><crossing.decision.deny>true\n" {
		t.Fatalf("valid witness: %s %v", raw, err)
	}
	for _, pair := range [][2][]byte{{right, left}, {left, left}} {
		if _, err = checkCrossingFormula(pair[0], pair[1], raw); err == nil {
			t.Fatal("wrong witness order accepted")
		}
	}
	for _, raw := range []string{"<payload.secret>true", "/home/user/file", "<tau*>true\ncommand()", strings.Repeat("(", 80) + "true" + strings.Repeat(")", 80), strings.Repeat("true", 20000), "<tau*>nu X.X", "<tau*>true\x00", "<tau]true", "true || " + strings.Repeat("false || ", 600) + "false"} {
		if _, err = checkCrossingFormula(left, right, []byte(raw)); err == nil {
			t.Fatal("unsafe formula accepted")
		}
	}
	if _, err = checkCrossingFormula(right, left, []byte("[tau*][crossing.decision.deny]false")); err != nil {
		t.Fatal(err)
	}
	if _, err = checkCrossingFormula(left, right, []byte("!([tau*][crossing.decision.deny]false) && true")); err != nil {
		t.Fatal(err)
	}
}

func TestCrossingDivergenceRequiresReachablePrefixAndClosedNonemptyCycle(t *testing.T) {
	left := []byte("des (0, 1, 2)\n(0,\"crossing.request\",1)\n")
	right := []byte("des (0, 2, 2)\n(0,\"crossing.request\",1)\n(1,\"internal\",1)\n")
	prefix := []crossingEdge{{0, "crossing.request", 1}}
	cycle := []crossingEdge{{1, "internal", 1}}
	if err := checkCrossingDivergence(left, right, prefix, cycle); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		l, r []byte
		p, c []crossingEdge
	}{{left, right, nil, cycle}, {left, right, prefix, nil}, {left, left, prefix, cycle}, {right, right, prefix, cycle}, {[]byte("des (0, 0, 1)\n"), []byte("des (0, 1, 2)\n(1,\"internal\",1)\n"), nil, cycle}} {
		if err := checkCrossingDivergence(row.l, row.r, row.p, row.c); err == nil {
			t.Fatal("invalid divergence accepted")
		}
	}
}
