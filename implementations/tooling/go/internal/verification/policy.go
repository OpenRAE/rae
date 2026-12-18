package verification

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const (
	policySchemaPublication = "schema-publication"
	policyJSONArtifacts     = "json-artifacts"
)

func (r runner) localPolicy(ctx context.Context, state *localRun, tool string) stageResult {
	if !state.available {
		return skip(needCI)
	}
	paths := make([]string, 0, len(state.changes))
	for _, entry := range state.changes {
		if entry.Kind != "D" {
			paths = append(paths, entry.Path)
		}
	}
	return r.checkPolicy(ctx, governance.Request{
		Tool: tool, Paths: paths, CheckSet: "file-local", BaseRevision: state.base, BaseRevisionSet: true,
	})
}

func (r runner) policySteps(base func() (string, bool)) []step {
	tools := []string{
		"tooling-artifact-policy", "merge-queue-policy", policyRepo, policyRequirements,
		"adr-immutability", "authority-boundary", "assurance-policy", policySchemaPublication,
		"schema-coverage", policyJSONArtifacts, "concept-authority-governance", "contract-requirement-tracing",
		"identity-cutover", "deprecation-lifecycle", "agent-guidance", "project-positioning", "public-docs",
		"attack-tactic-vocabulary", "atlas-tactic-vocabulary", "nist-csf-defensive-vocabulary",
		"autonomous-behavior-vocabularies",
	}
	steps := make([]step, 0, len(tools))
	for _, tool := range tools {
		steps = append(steps, step{tool, func(ctx context.Context) stageResult {
			req := governance.Request{Tool: tool}
			if tool == policyRepo || tool == policyRequirements || tool == "adr-immutability" || tool == policySchemaPublication || tool == policyJSONArtifacts {
				revision, ok := base()
				if !ok {
					return refusal(statusError, "policy comparison base is unavailable", 1)
				}
				req.BaseRevision, req.BaseRevisionSet = revision, revision != ""
			}
			return r.checkPolicy(ctx, req)
		}})
	}
	steps = append(steps, step{"conftest-self-verify", r.verifyRego})
	return append(steps, r.researchSteps("semantic-coverage", "behavioral-relation-claims", "example-library")...)
}

func (r runner) checkPolicy(ctx context.Context, request governance.Request) stageResult {
	request.Root = r.dir
	request.RequirementUID = r.requirement
	if request.Tool == policyRequirements && request.RequirementUID == "" {
		contextRequest := request
		contextRequest.Tool = "requirement-context"
		resolved, err := governance.Check(ctx, contextRequest)
		if err == nil && resolved.Text == "\n" {
			return skip("no requirement context in this checkout")
		}
	}
	report, err := governance.Check(ctx, request)
	return nativeResult(report, err)
}

func nativeResult(report governance.Report, err error) stageResult {
	if err != nil {
		category, known := fault.CategoryOf(err)
		reason := "policy could not be evaluated"
		if known {
			reason += ": " + category.String()
		}
		return refusal(statusError, reason, 1)
	}
	result := pass()
	result.PolicyStatus = report.Status
	result.Findings = report.Findings
	if report.ExitCode != 0 {
		result.Status = statusFailed
		result.ExitCode = report.ExitCode
	}
	return result
}
