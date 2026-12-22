package verification

import (
	"context"
	"os"
	"path/filepath"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const repoRootArgument = "--repo-root"

func canonicalLane(lane string) string {
	switch lane {
	case "hook-pre-push", "verify-completion":
		return laneChanged
	case "tests", "verify-tests-lane":
		return laneVerifyTests
	case "verify-static-lane":
		return laneVerify
	case "verify-integration-lane":
		return laneIntegration
	default:
		return lane
	}
}

func laneArguments(lane string) bool {
	return lane == laneHygiene || lane == laneDocsProse || lane == laneOpacityProof || lane == laneCrossing
}

func (r runner) remainingSteps(lane string) []step {
	c := &ciRun{runner: r}
	switch lane {
	case laneContracts:
		steps := []step{
			{"build-contract-tool", func(ctx context.Context) stageResult { return c.build(ctx, "./cmd/contractgen") }},
			{"generated-contracts", c.repositoryTool("contractgen", "-check")},
		}
		for _, tool := range []string{policySchemaPublication, "schema-coverage", policyJSONArtifacts, "attack-tactic-vocabulary", "atlas-tactic-vocabulary", "nist-csf-defensive-vocabulary", "autonomous-behavior-vocabularies"} {
			steps = append(steps, step{tool, func(ctx context.Context) stageResult {
				return r.checkPolicy(ctx, governance.Request{Tool: tool, BaseRevision: r.base, BaseRevisionSet: r.base != ""})
			}})
		}
		return append(steps, r.contractResearchSteps()...)
	case laneLint:
		steps := []step{{"build-lint-tools", c.buildTools}}
		steps = append(steps, r.moduleSteps(laneLint, c.lint)...)
		return r.withModuleInventory(append(steps, r.moduleSteps("raesvet", c.vet)...))
	case laneDocs, laneDocsLocal, laneDocsLinks:
		steps := []step{}
		if lane != laneDocsLinks {
			steps = append(steps, r.proseSteps()...)
		}
		return append(steps, step{"documentation-build", func(ctx context.Context) stageResult {
			target := lane
			return runCommand(command(ctx, r.dir, "make", "-C", laneDocs, target))
		}})
	case laneDocsProse:
		return r.proseSteps()
	case laneOSV:
		return r.osvSteps(c)
	case laneIntegration:
		return r.withModuleInventory([]step{{"runtime-integration", r.integration}})
	case laneVerifyShard:
		// Native CI owns package grouping and coverage artifacts. This route
		// retains complete-module verification when no group selector is given.
		return r.ciSteps(laneVerifyTests)
	case laneQualifyInstall, laneQualifyProof:
		return r.qualificationSteps(c, lane)
	case laneOpacityProof:
		return r.commandSteps(c, "prooftool", append([]string{repoRootArgument, r.dir, "proof", "check"}, r.forward...))
	case laneCrossing:
		return r.commandSteps(c, "researchcapture", append([]string{repoRootArgument, r.dir, "crossing"}, r.forward...))
	default:
		return nil
	}
}

func (r runner) contractResearchSteps() []step {
	return r.researchSteps("sdl-catalog-parity", "sdl-lineage", "scientific-scenario-completeness", "related-work-comparison", "dsl-language-evaluation", "specification-coverage", "formal-semantic-validation")
}

func (r runner) commandSteps(c *ciRun, name string, args []string) []step {
	return []step{
		{"build-" + name, func(ctx context.Context) stageResult { return c.build(ctx, "./cmd/"+name) }},
		{name, func(ctx context.Context) stageResult { return r.commandEvidence(ctx, c, name, args) }},
	}
}

func (r runner) commandEvidence(ctx context.Context, c *ciRun, name string, args []string) stageResult {
	if !c.toolchain {
		return refusal(statusError, "required Go tool was not built", 1)
	}
	output, err := newEvidenceFile(r.outputDir, name)
	if err != nil {
		return refusal(statusError, "native command requires a safe -output-dir for retained evidence", 1)
	}
	if name == "prooftool" {
		args = append(args, "--output", output)
	}
	data, result := captureCommand(command(ctx, r.dir, filepath.Join(r.scratch, name), args...))
	if result.ExitCode != 0 {
		return result
	}
	if name == "prooftool" {
		if !validEvidenceJSON(ctx, output) {
			return refusal(statusError, "native proof did not produce its required replay file", 1)
		}
		result.Artifacts = []string{output}
		return result
	}
	if len(data) == 0 {
		return refusal(statusError, "native command did not produce its required report", 1)
	}
	if err := os.WriteFile(output, data, 0o600); err != nil { // #nosec G703 -- The report path is fixed within a new private evidence directory.
		return refusal(statusError, "native command report could not be retained", 1)
	}
	result.Artifacts = []string{output}
	return result
}

func (r runner) researchSteps(tools ...string) []step {
	steps := make([]step, 0, len(tools))
	for _, tool := range tools {
		steps = append(steps, step{tool, func(ctx context.Context) stageResult {
			request := r.research
			request.Tool, request.Root = tool, r.dir
			report, err := governance.CheckResearch(ctx, request)
			return nativeResult(report, err)
		}})
	}
	return steps
}

func (r runner) verifyRego(ctx context.Context) stageResult {
	binary, err := ensureDevelopmentTool(ctx, r.dir, "conftest", "")
	if err != nil {
		return refusal(statusError, "locked Conftest is unavailable", 1)
	}
	return runCommand(command(ctx, r.dir, binary, "verify", "--policy", filepath.Join(r.dir, "tools/policy/conftest")))
}

func (r runner) osvSteps(c *ciRun) []step {
	steps := []step{{"build-scanner-adapter", func(ctx context.Context) stageResult { return c.build(ctx, "./cmd/devartifact") }}}
	for _, module := range r.model.Modules {
		steps = append(steps, step{"osv/" + module.Dir, func(ctx context.Context) stageResult {
			return r.scanModule(ctx, c, module.Dir)
		}})
	}
	return steps
}

func (r runner) scanModule(ctx context.Context, c *ciRun, moduleDir string) stageResult {
	dir, ok := r.moduleDir(moduleDir)
	if !ok || !regularPath(r.root, moduleDir+"/go.sum") {
		return refusal(statusError, "expected Go module lock is unavailable", 1)
	}
	report, err := newEvidenceFile(r.outputDir, "osv")
	if err != nil {
		return refusal(statusError, "OSV requires a safe -output-dir for retained scanner evidence", 1)
	}
	result := c.nativeTool(ctx, r.dir, "devartifact", repoRootArgument, r.dir, "osv-scan", "--lockfile", filepath.Join(dir, "go.mod"), "--report", report)
	if result.ExitCode == 0 && !validEvidenceJSON(ctx, report) {
		return refusal(statusError, "expected OSV report is missing or invalid", 1)
	}
	result.Artifacts = []string{report}
	return result
}

type integrationTarget struct{ pkg, tests, timeout string }

func integrationTargets() []integrationTarget {
	return []integrationTarget{
		{"./runtime/temporal", "^TestTemporalReplay$", "90s"},
		{"./runtime/control", "^TestTemporal((Ledger|Sequence)Delivery|OperationProcessLoss)$", "180s"},
		{"./runtime/store", "^(TestRuntimeDecisionBatch|TestPostgreSQLCatalogRequiresTheConfiguredSchema|TestPostgreSQLIsolatesAndReopensLedgerSurfaces|TestPostgreSQLRefusesMiskeyedRuntimeDecision)$", "90s"},
	}
}

func (r runner) integration(ctx context.Context) stageResult {
	if os.Getenv("RAES_GO_TEMPORAL_INTEGRATION") != "1" || os.Getenv("RAES_TEST_PG_HOST") == "" || os.Getenv("RAES_TEST_TEMPORAL_ADDRESS") == "" {
		return refusal(statusError, "native integration requires the Temporal and PostgreSQL fixtures", 1)
	}
	dir, ok := r.moduleDir(productDir)
	if !ok {
		return refusal(statusError, "integration module is unavailable", 1)
	}
	for _, target := range integrationTargets() {
		if result := runCommand(command(ctx, dir, "go", "test", target.pkg, "-run", target.tests, "-count=1", "-timeout="+target.timeout)); result.ExitCode != 0 {
			return result
		}
	}
	return pass()
}

func (r runner) qualificationSteps(c *ciRun, lane string) []step {
	steps := []step{}
	if lane == laneQualifyProof {
		steps = append(steps, step{"build-proof-tool", func(ctx context.Context) stageResult { return c.build(ctx, "./cmd/prooftool") }})
	}
	return append(steps, step{lane, func(ctx context.Context) stageResult { return r.qualify(ctx, c, lane) }})
}

func (r runner) qualify(ctx context.Context, c *ciRun, lane string) stageResult {
	if r.outputDir == "" || lane == laneQualifyProof && !c.toolchain {
		return refusal(statusError, "qualification requires retained output and its proof tool", 1)
	}
	dir, ok := r.moduleDir(toolingDir)
	if !ok {
		return refusal(statusError, "qualification module is unavailable", 1)
	}
	name := "TestLocalInstallationQualification"
	if lane == laneQualifyProof {
		name = "TestProofInputQualification"
	}
	report, err := newEvidenceFile(r.outputDir, lane)
	if err != nil {
		return refusal(statusError, "qualification output directory could not be created", 1)
	}
	cmd := command(ctx, dir, "go", "test", "./install", "-json", "-run", "^"+name+"$", "-count=1", "-timeout=4m")
	cmd.Env = append(cmd.Env, "RAES_GO_QUALIFICATION_OUTPUT="+report, "RAES_GO_PROOF_TOOL="+filepath.Join(r.scratch, "prooftool"), "RAES_GO_PROOF_REPO="+r.dir)
	data, result := captureCommand(cmd)
	passed, _, err := observedTests(data, []string{name})
	if result.ExitCode == 0 && (err != nil || len(passed) != 1) {
		return refusal(statusFailed, "qualification did not record its required test pass", 1)
	}
	if result.ExitCode == 0 && !validEvidenceJSON(ctx, report) {
		return refusal(statusError, "qualification report is missing or invalid", 1)
	}
	result.Artifacts = []string{report}
	if result.ExitCode == 0 && lane == laneQualifyProof && !completeProofQualification(ctx, report) {
		result.Status, result.ExitCode = statusFailed, 1
		result.Reason = "proof qualification did not complete its required cases and preflight"
	}
	return result
}
