package governance

import (
	"slices"
	"strings"
	"testing"
)

const (
	codeQLWorkflow     = ".github/workflows/codeql.yml"
	codeQLInitialize   = "      - name: Initialize CodeQL\n"
	codeQLNextJob      = "\n  analyze-go:\n"
	codeQLInitializer  = "github/codeql-action/init@536ab0cf61cdc964bbc218ac93b5274e7c297b2c # v4"
	workflowDispatch   = "  workflow_dispatch:\n"
	finalizeGuard      = "    if: ${{ github.event_name == 'workflow_dispatch' || github.event.pull_request.merged == true }}\n"
	finalizeJobRunner  = finalizeGuard + "    runs-on: ubuntu-latest\n"
	finalizeIssueWrite = "      issues: write\n"
	queueLabelTrigger  = "    types: [enqueued, dequeued, closed]\n    branches: [dev]\n"
	queueLabelWrite    = "      pull-requests: write\n"
	queueLabelTimeout  = "    timeout-minutes: 5\n"
	queueLabelToken    = "          GH_TOKEN: ${{ github.token }}\n"
	pullRequestTarget  = "  pull_request_target:\n"
	foreignJobEnv      = "    env:\n      TOKEN: ${{ secrets.TOKEN }}\n"
	readJobEnv         = "    env:\n      READ: " + phaseECredential + "\n"
)

// privilegedCase changes one live workflow that holds a reviewed exception.
type privilegedCase struct{ name, workflow, old, replacement, rule string }

func (c privilegedCase) toolingCase() toolingCase {
	return toolingCase{name: c.name, mutate: fileReplace(c.workflow, c.old, c.replacement), rules: []string{c.rule}}
}

func codeQLPrivilegeCases() []privilegedCase {
	return []privilegedCase{
		{"codeql extra write", codeQLWorkflow, "      contents: read\n      security-events: write\n", "      contents: write\n      security-events: write\n", ruleActionPerms},
		{"codeql command", codeQLWorkflow, codeQLNextJob, "      - run: echo custom command\n" + codeQLNextJob, ruleActionPerms},
		{"codeql foreign action", codeQLWorkflow, codeQLInitializer, "unrelated/action@" + strings.Repeat("a", 40), ruleActionPerms},
		{"codeql build", codeQLWorkflow, "build-mode: none", "build-mode: autobuild", ruleActionPerms},
		{"codeql call", codeQLWorkflow, workflowDispatch, workflowDispatch + "  workflow_call:\n", ruleActionPerms},
		{"codeql target", codeQLWorkflow, workflowDispatch, workflowDispatch + pullRequestTarget, ruleActionPerms},
		{"codeql secret", codeQLWorkflow, "    runs-on: ubuntu-24.04\n", "    runs-on: ubuntu-24.04\n" + foreignJobEnv, ruleActionPerms},
		{"codeql runner", codeQLWorkflow, "    runs-on: ubuntu-24.04\n", "    runs-on: self-hosted\n", ruleActionPerms},
		{"codeql mutable action", codeQLWorkflow, codeQLInitializer, "github/codeql-action/init@v4", ruleActionPerms},
		{"codeql extra input", codeQLWorkflow, "          build-mode: none\n", "          build-mode: none\n          queries: +unreviewed/query-pack\n", ruleActionPerms},
		{"codeql step environment", codeQLWorkflow, codeQLInitialize, codeQLInitialize + "        env:\n          TOKEN: ${{ github.token }}\n", ruleActionPerms},
		{"codeql step command", codeQLWorkflow, codeQLInitialize, codeQLInitialize + "        run: echo custom command\n", ruleActionPerms},
		{"codeql step condition", codeQLWorkflow, codeQLInitialize, codeQLInitialize + "        if: always()\n", ruleActionPerms},
		{"codeql step failure", codeQLWorkflow, codeQLInitialize, codeQLInitialize + "        continue-on-error: true\n", ruleActionPerms},
	}
}

func finalizerPrivilegeCases() []privilegedCase {
	return []privilegedCase{
		{"finalizer contents write", phaseEWorkflow, finalizeIssueWrite, finalizeIssueWrite + "      packages: write\n", ruleActionPerms},
		{"finalizer identity write", phaseEWorkflow, finalizeIssueWrite, finalizeIssueWrite + "      id-token: write\n", ruleActionPerms},
		{"finalizer without guard", phaseEWorkflow, finalizeGuard, "", ruleActionPerms},
		{"finalizer always", phaseEWorkflow, finalizeGuard, "    if: always()\n", ruleActionPerms},
		{"finalizer unmerged", phaseEWorkflow, finalizeGuard, "    if: github.event_name == 'pull_request'\n", ruleActionPerms},
		{"finalizer target", phaseEWorkflow, workflowDispatch, pullRequestTarget + workflowDispatch, ruleActionPerms},
		{"finalizer call", phaseEWorkflow, workflowDispatch, "  workflow_call:\n" + workflowDispatch, ruleActionPerms},
		{"finalizer push", phaseEWorkflow, workflowDispatch, "  push:\n" + workflowDispatch, ruleActionPerms},
		{"finalizer open pull request", phaseEWorkflow, "    types: [closed]\n", "    types: [opened, closed]\n", ruleActionPerms},
		{"finalizer repository secret", phaseEWorkflow, finalizeJobRunner, finalizeJobRunner + foreignJobEnv, ruleActionCreds},
		{"finalizer job token", phaseEWorkflow, finalizeJobRunner, finalizeJobRunner + readJobEnv, ruleActionCreds},
		{"finalizer step token", phaseEWorkflow, "          PR: ${{", "          READ: " + phaseECredential + "\n          PR: ${{", ruleActionCreds},
		{"finalizer other secret", phaseEWorkflow, phaseECredential, "${{ secrets.OTHER_TOKEN }}", ruleActionCreds},
		{"finalizer checkout before token", phaseEWorkflow, "    steps:\n", "    steps:\n      - uses: " + pinnedCheckout + "\n        with:\n          persist-credentials: false\n", ruleActionCreds},
	}
}

func queueLabelPrivilegeCases() []privilegedCase {
	return []privilegedCase{
		{"queue label contents write", queueLabelWorkflow, queueLabelWrite, queueLabelWrite + "      contents: write\n", ruleActionPerms},
		{"queue label issues write", queueLabelWorkflow, queueLabelWrite, queueLabelWrite + "      issues: write\n", ruleActionPerms},
		{"queue label checkout", queueLabelWorkflow, "    steps:\n", "    steps:\n      - uses: " + pinnedCheckout + "\n        with:\n          persist-credentials: false\n", ruleActionPerms},
		{"queue label synchronize", queueLabelWorkflow, "[enqueued, dequeued, closed]", "[enqueued, dequeued, closed, synchronize]", ruleActionPerms},
		{"queue label target", queueLabelWorkflow, queueLabelTrigger, queueLabelTrigger + pullRequestTarget, ruleActionPerms},
		{"queue label secret", queueLabelWorkflow, queueLabelToken, queueLabelToken + "          TOKEN: ${{ secrets.TOKEN }}\n", ruleActionPerms},
		{"queue label runner", queueLabelWorkflow, "ubuntu-latest", "self-hosted", ruleActionPerms},
		{"queue label container", queueLabelWorkflow, queueLabelTimeout, queueLabelTimeout + "    container: alpine@sha256:" + strings.Repeat("a", 64) + "\n", ruleActionPerms},
	}
}

func reportsRuleAt(findings []Finding, rule, path string) bool {
	return slices.ContainsFunc(findings, func(item Finding) bool {
		return item.RuleID == rule && item.Path != nil && *item.Path == path
	})
}

// Each reviewed exception admits one exact job. A wider job is refused.
func TestPrivilegedWorkflowsCannotExpand(t *testing.T) {
	t.Parallel()
	cases := slices.Concat(codeQLPrivilegeCases(), finalizerPrivilegeCases(), queueLabelPrivilegeCases())
	cases = append(cases, privilegedCase{"sonar other secret", canonicalWorkflow, "\n  sonar:\n", "\n  sonar:\n    env:\n      EXTRA: ${{ secrets.OTHER }}\n", ruleActionCreds})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			findings := goToolingFindings(t, toolingRepository(t, tc.toolingCase()))
			if !reportsRuleAt(findings, tc.rule, tc.workflow) {
				t.Errorf("findings = %v, want %s", findings, tc.rule)
			}
		})
	}
}

func TestPrivilegedWorkflowExceptionsBelongToOneFile(t *testing.T) {
	t.Parallel()
	for source, rule := range map[string]string{codeQLWorkflow: ruleActionPerms, queueLabelWorkflow: ruleActionPerms, phaseEWorkflow: ruleActionCreds} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			copied := toolingCase{mutate: func(_ *testing.T, f *toolingFixture) { f.files[caseWorkflow] = f.files[source] }}
			findings := goToolingFindings(t, toolingRepository(t, copied))
			if !reportsRuleAt(findings, rule, caseWorkflow) {
				t.Errorf("findings = %v, want %s for the copy", findings, rule)
			}
		})
	}
}
