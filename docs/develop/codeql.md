# Code scanning across branches

The CodeQL workflow replaces CodeQL default setup.
Main, dev and Go cutover contain the release helper's JavaScript source.
Actions, Python and JavaScript scans run on all three branches.
The rulesets of the three branches require each of these scan results.

The workflow also runs on each `dev` merge group, because default setup does not (#2026).
The current Go compiler, analyzer, Sonar and OSV checks stay required.
Update this language matrix as part of the hard cutover.

The workflow uses pinned GitHub actions and the default security query suite.
Pull request source flows through CodeQL to the existing GitHub scan store.
The token is read-only except for scan result publication in the analysis job.
Checkout stores no credentials.

The job needs no application secrets.
Use the pull request event, not the pull request target event.
The workflow policy admits this token only in the CodeQL analysis job.
That job may run only pinned checkout, CodeQL init and CodeQL analyze actions.
It may not add command steps, build source code or acquire other write scopes.

## Go analysis

The Go job runs the locked Go toolchain and builds both Go modules under CodeQL.
It runs independently of the publishing job.
The job installs Go from a pinned, reviewed bootstrap revision.
It then replaces that checkout with the exact event commit and verifies a clean tree.
Update the bootstrap revision when the Go toolchain lock changes.

The build has `contents: read`, with checkout credentials disabled.
The analyzer saves its SARIF report as a GitHub Actions artifact for that run.
The Go job has no permission to publish Code Scanning alerts.

## Rollout

The workflow requires advanced setup, with default setup off.
Required analysis jobs have fixed check names and no job-level condition.
The obsolete `CODEQL_ADVANCED_ENABLED` variable does not control their execution.

1. Confirm that GitHub uses CodeQL advanced setup for this repository.
2. Confirm that the CodeQL workflow is enabled.
3. Check branch baselines and the current heads of open pull requests.
4. Use the manual trigger on main and dev to start missing baseline scans.
5. Verify the required CodeQL and analysis results before merging a workflow change.

Keep the required checks in place when a scan fails.
Retain the failure evidence, fix the workflow or source, and rerun the scan.
Default setup does not scan merge groups and cannot replace these required producers.

Promote workflow fixes from dev to main through the existing promotion pull request.
Keep the Go cutover copy aligned with the reviewed workflow.
Python scan removal remains part of the hard cutover.

[GitHub workflow configuration](https://docs.github.com/en/code-security/reference/code-scanning/workflow-configuration-options)
and [advanced setup](https://docs.github.com/en/code-security/how-tos/find-and-fix-code-vulnerabilities/configure-code-scanning/configuring-advanced-setup-for-code-scanning)
define the supported configuration.
