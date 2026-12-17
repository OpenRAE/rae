package main

import (
	"context"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestMachineRejectsAlwaysPositiveAndIncompleteDecisions(t *testing.T) {
	root, err := os.OpenRoot("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	files, err := generateBundle(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	decisions := map[string]nativeDecision{}
	for _, job := range comparisonJobs(false) {
		yes := true
		decisions[job.ID] = nativeDecision{Equivalent: &yes}
	}
	if _, _, err = admitMachine(context.Background(), root, files, decisions, false); err == nil {
		t.Fatal("always-positive checker admitted")
	}
	delete(decisions, "baseline")
	if _, _, err = admitMachine(context.Background(), root, files, decisions, false); err == nil {
		t.Fatal("missing decision admitted")
	}
	if _, _, err = admitMachine(context.Background(), root, files, decisions, true); err == nil {
		t.Fatal("unsigned result satisfied authenticity")
	}
	if len(comparisonJobs(false)) != 46 || len(comparisonJobs(true)) != 47 {
		t.Fatal("comparison budget drift")
	}
}

func TestMachineAdmitsCheckedWitnessFixturesAndClosedClaim(t *testing.T) {
	root, err := os.OpenRoot("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	files, err := generateBundle(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	decisions := fixtureDecisions(t)
	machine, corpus, err := admitMachine(t.Context(), root, files, decisions, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(machine) != 9 || len(corpus) != len(files)+6 {
		t.Fatal("wrong admitted inventory", len(machine), len(corpus))
	}
	result, err := decodeObject(machine["result.json"], 2<<20)
	if err != nil || result["equivalent"] != true || result["claim"] == nil {
		t.Fatal("positive finite claim was not admitted", err)
	}
	mutated := maps.Clone(files)
	mutated["concrete.aut"] = append(slices.Clone(files["concrete.aut"]), '\n')
	if _, _, err = admitMachine(t.Context(), root, mutated, decisions, false); err == nil {
		t.Fatal("admitted input drift")
	}
	if _, err = machineResult(root, files, true, "sha256:invalid"); err == nil {
		t.Fatal("positive claim carried a counterexample")
	}
	if _, err = machineResult(root, files, false, nil); err == nil {
		t.Fatal("negative decision lacked a checked witness")
	}
}

func fixtureDecisions(t *testing.T) map[string]nativeDecision {
	t.Helper()
	var err error
	decisions := map[string]nativeDecision{}
	for _, job := range comparisonJobs(false) {
		equivalent := job.Expected
		decision := nativeDecision{Equivalent: &equivalent}
		if job.Formula {
			decision.Formula, err = os.ReadFile("testdata/" + strings.TrimSuffix(job.ID, ".diagnostic") + ".mcf")
			if err != nil {
				t.Fatal(err)
			}
		}
		decisions[job.ID] = decision
	}
	return decisions
}
