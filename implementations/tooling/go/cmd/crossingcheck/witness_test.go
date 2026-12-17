package main

import (
	"bytes"
	"testing"
)

func formulaLeft() []byte  { return []byte("des (0, 1, 2)\n(0,\"crossing.decision.deny\",1)\n") }
func formulaRight() []byte { return []byte("des (0, 1, 2)\n(0,\"internal\",1)\n") }

func TestWitnessIndependentModalSemantics(t *testing.T) {
	got, err := checkFormula(formulaLeft(), formulaRight(), []byte(" <tau*> <crossing.decision.deny> true \n"))
	if err != nil || string(got) != "<tau*><crossing.decision.deny>true\n" {
		t.Fatal("invalid canonical witness", err)
	}
	for _, pair := range [][2][]byte{{formulaRight(), formulaLeft()}, {formulaLeft(), formulaLeft()}} {
		if _, err := checkFormula(pair[0], pair[1], got); err == nil {
			t.Fatal("accepted non-distinguishing or reversed witness")
		}
	}
	if _, err := checkFormula(formulaRight(), formulaLeft(), []byte("[tau*][crossing.decision.deny]false")); err != nil {
		t.Fatal(err)
	}
	if _, err := checkFormula(formulaLeft(), formulaRight(), []byte("!([tau*][crossing.decision.deny]false) && true")); err != nil {
		t.Fatal(err)
	}
}

func TestWitnessInputAndWorkLimits(t *testing.T) {
	for _, raw := range [][]byte{[]byte("<payload.secret>true"), []byte("/home/user/file"), []byte("<tau*>true\ncommand()"), bytes.Repeat([]byte("("), 80), bytes.Repeat([]byte("true"), 20000), []byte("<tau*>nu X.X"), []byte("<tau*>true\x00"), []byte("<tau]true")} {
		if _, err := checkFormula(formulaLeft(), formulaRight(), raw); err == nil {
			t.Fatal("accepted unsafe witness")
		}
	}
}

func TestDivergenceReachabilityAndNonemptyCycle(t *testing.T) {
	left := []byte("des (0, 1, 2)\n(0,\"crossing.request\",1)\n")
	right := []byte("des (0, 2, 2)\n(0,\"crossing.request\",1)\n(1,\"internal\",1)\n")
	w := divergence{Prefix: []edge{{0, "crossing.request", 1}}, Cycle: []edge{{1, "internal", 1}}}
	if err := checkDivergence(left, right, w); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []divergence{{Cycle: w.Cycle}, {Prefix: w.Prefix}, {Prefix: w.Prefix, Cycle: []edge{{1, "crossing.request", 1}}}} {
		if checkDivergence(left, right, bad) == nil {
			t.Fatal("accepted broken cycle")
		}
	}
	if checkDivergence(right, right, w) == nil {
		t.Fatal("accepted opposing internal transitions")
	}
	if checkDivergence(left, []byte("des (0, 1, 2)\n(1,\"internal\",1)\n"), divergence{Cycle: w.Cycle}) == nil {
		t.Fatal("accepted unreachable cycle")
	}
}
