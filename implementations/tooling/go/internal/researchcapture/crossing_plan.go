package researchcapture

type crossingComparison struct {
	id, left, right, mode string
	formula               bool
}

func crossingModes() []string {
	return []string{"bisim", "weak-bisim", crossingBranchingMode, crossingDPBranchingMode}
}
func crossingCases() []string {
	return []string{"hidden-denial", "hidden-observation", "hidden-divergence", "removed-delivery", "later-cut-replay"}
}

// The trusted coordinator selects this closed inventory. No stage result or
// candidate manifest can add a command, comparison, or resource policy.
func crossingComparisons(negative bool) []crossingComparison {
	jobs := []crossingComparison{}
	for _, mode := range crossingModes() {
		jobs = append(jobs, crossingComparison{"control." + mode, crossingConcreteAUT, crossingConcreteAUT, mode, false})
	}
	for _, id := range crossingCases() {
		for _, mode := range crossingModes() {
			jobs = append(jobs, crossingComparison{id + "." + mode, crossingAbstractAUT, id + ".aut", mode, false})
		}
		jobs = append(jobs, crossingComparison{id + ".isolated", crossingConcreteAUT, id + ".aut", crossingDPBranchingMode, false})
		if id != "hidden-divergence" {
			jobs = append(jobs, crossingComparison{id + ".diagnostic", crossingAbstractAUT, id + ".aut", crossingBranchingMode, true})
		}
	}
	for _, id := range []string{"finite-stutter", "weak-choice", "internal-divergence"} {
		for _, mode := range crossingModes() {
			jobs = append(jobs, crossingComparison{id + "." + mode, id + ".left.aut", id + ".right.aut", mode, false})
		}
	}
	jobs = append(jobs, crossingComparison{"baseline", crossingAbstractAUT, crossingConcreteAUT, crossingDPBranchingMode, false})
	if negative {
		jobs = append(jobs, crossingComparison{"baseline.diagnostic", crossingAbstractAUT, crossingConcreteAUT, crossingBranchingMode, true})
	}
	return jobs
}

const (
	crossingBranchingMode = "branching-bisim"
	crossingConcreteAUT   = "concrete.aut"
	crossingAbstractAUT   = "abstract.aut"
)

const crossingDPBranchingMode = "dpbranching-bisim"

const crossingModelRole = "model"
