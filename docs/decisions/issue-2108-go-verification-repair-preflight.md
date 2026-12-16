# Go verification repair preflight

[#2108](https://github.com/OpenRAE/rae/issues/2108) repairs two delivery checks.
Gremlins needs a bounded timeout for baseline coverage. The Phase E job needs
a released Ground Control runner that preserves completion checks.
Both changes belong at the existing tool launch boundaries.

## Go mutation baseline

CI runs mutation tests only on open `dev` to `main` pull requests from this repository.
The reusable workflow derives this decision from the original GitHub event.
Manual dispatch and reusable inputs cannot enable mutation tests.
Mutation selection uses the pull request base commit.
Regression replay and other checks keep the ordinary `base-rev` comparison.

The `trust-ref` job admits the candidate before verification jobs start.
The native entry point is `goverify mutation` through
`internal/verification.Run`, `ciRun.selectBase`, and `ciRun.mutateModule`.
Reuse its runner context checks, Git revision resolution, and modeled module
inventory. The runner context checks select a lane. The hosted runner and its
permissions determine what that lane can access.

Set a finite Go test timeout in `GOFLAGS` for the Gremlins child in each lane.
Use the same duration in both bindings. A 30-minute timeout is a starting point
for hosted validation under `GOGC=10`. It applies per package test binary.

The 360-minute promotion mutation job limit also covers the rest of the job and the
mutants. Keep `-mod=readonly` in the same `GOFLAGS` value. The native runner
builds an allowlisted child environment in `commandEnvironment`. Apply the
setting to the mutation command, with one effective `GOFLAGS` value.

Gremlins v0.6.0 runs baseline coverage with `go test` without a timeout flag.
It supplies an explicit timeout and context deadline for each mutant. Go gives
explicit flags precedence over `GOFLAGS`. Gremlins uses the measured baseline
time to calculate mutant deadlines. Keep that calculation and flag precedence.
See the [baseline invocation](https://github.com/go-gremlins/gremlins/blob/v0.6.0/internal/coverage/coverage.go),
[mutant invocation](https://github.com/go-gremlins/gremlins/blob/v0.6.0/internal/engine/executor.go),
and [Go flag rules](https://pkg.go.dev/cmd/go#hdr-Environment_variables).

Keep the locked Go toolchain and Gremlins module. Keep the numeric efficacy and
mutant coverage thresholds in `implementations/.gremlins.yaml`. Preserve both
modules, full module baseline, changed production-line filter, and two workers.

Preserve the pinned test image, source root for fixture lookup, module-relative Git diff, and
the hosted runner's file descriptor adjustment. `GOGC=10` limits descriptor
pressure in Gremlins' copied worktrees. The native lane inherits host descriptor
limits.

Keep credentials outside mutation jobs and subprocesses. Retain the
native process group, cancellation, and safe stage report. Baseline failure,
surviving mutants, and job expiry are different outcomes.

The timeout seam is the Gremlins child binding. Keep it separate from grouped
race and coverage tests, the job deadline, and the mutation coefficient. An
assertion across the two launch paths can detect drift without adding a config
format or exposing an operator-supplied Go flag. Extend `TestCIFuzzAndMutationLanes`
to observe the child environment and arguments. Use `test_release_workflows.py`
to assert the corresponding step setting and its scope.

## Runtime race prerequisite

The historical diagnostic ran the required race tests before mutations.
Run `49229930707` exhausted the runtime package's cumulative 40-minute deadline while its current test was one second old.
Earlier tests were passing. The log reported no data race.

The runtime race group uses a 55-minute package deadline and an 80-minute job budget.
The native product-module race lane also uses a 55-minute package deadline.
Its tooling-module deadline stays at 20 minutes.
Other CI race groups keep their 40-minute package and 60-minute job budgets.
Coverage budgets, test selection, package inventory, and participant runtime code stay unchanged.

The existing real-Go fixture checks the native product deadline.
Parsed workflow tests check that only the runtime race group gets the larger CI budget.

## Delivery finalization

Keep `ground-control-phase-e.yml` as the transport for `grndctl finalize-merged-pr`.
Use v1.14.0. Treat its tag, resolved tag commit, archive SHA-256,
and npm lockfile SHA-256 as one reviewed pin. Derive the archive name from the version.
Obtain both files from the established Ground Control release source and bind the
lockfile URL to the resolved commit.

Preserve the pinned Node setup, verify both digests before extraction, and install
with `npm ci --omit=dev --ignore-scripts`
in runner temporary storage. The Go artifact lock owns the Go toolchain.
The Phase E workflow owns this private release and lockfile pin.

`tooling_artifact_policy_actions.py` and Go `governance/tooling_workflows.go` validate
the workflow shape, event guard, scoped permissions, action pins, and credential placement.
Keep `Download grndctl` as the sole holder of the private read token in `GH_TOKEN`,
before checkout. The policy test requires exactly that step environment mapping.

Keep both tokens out of process arguments, shell tracing, artifacts, and outputs.
The finalization step uses the separate GitHub job token and a quoted `PR` value
from its event or dispatch input. Keep the existing CLI checks and exit status.
Avoid adding an error envelope, marker parser, or waiver policy in the workflow.

Preserve the merged-PR guard, read-only checkout with credentials persistence
disabled, available merge history, and per-PR concurrency without cancellation.
The CLI owns handoff and waiver validation, merge revision binding, final-report
provenance, and idempotent closure. GitHub records and workflow runs supply the
durable evidence. Keep release pin data in workflow-owned configuration so a
future rotation uses the same source, credential boundary, and finalizer entry.
The post-merge closing issue audit reports open issues. Phase E owns closure.

### Released runner and manual finalization

Review finding `core-F1` rejected the v1.13.2 pin.
That release closes the issue without the required completion checks.
The delivery instead pins v1.14.0.

Ground Control v1.14.0 restores the full finalization path.
Its tag resolves to `f6314768a83882aadb14275df7b4b204b970c9f6`.
The downloaded archive matches SHA-256
`3a32b181166192ebf72bad95f8fb118f844fb514506f22fd3a816ea7ef3bc154`.
However, its waiver validator still depends on the current token's identity.
An Actions token cannot establish the human identity that posted the recorded waiver.

The released `readTrustedExecutionObligationState` calls `getAuthenticatedGitHubLogin`
when it finds a station resolution.
That helper calls `gh api user` and returns null when access fails.
`hasVerifiedStationWaiver` requires the comment author to match that login.
A direct released-library check used the
[actual cycle-4 waiver](https://github.com/OpenRAE/rae/issues/1794#issuecomment-7606424878).
The check accepted its human author and rejected `github-actions[bot]` and null.

The released obligation reader also evaluated the actual #1794 thread under the established human identity.
It returned `clear: true`, no open obligations, and the recorded cycle-4 waiver.
This verifies the actual waiver path. It does not establish a successful hosted replay.

The upstream repair must preserve the completion checks and validate the recorded waiver independently of the job token's identity.
It must preserve signer verification and the recorded user authorization.
Accepting every repository writer or bypassing completion checks would weaken that boundary.
The workflow must remain a transport for the released finalizer.

The user limited source changes to RAE.
[Ground Control #2141](https://github.com/autarchy-ai/Ground-Control/issues/2141) records the remaining Actions-token defect.
The user authorized manual finalization for this delivery while that issue remains open.
Run the released `grndctl finalize-merged-pr --pr 2104` under the established human identity.
This keeps merge, requirement-state, final-report, and closure checks in the released finalizer.
It requires no workflow parser, new credential, upstream source edit, or installed-tool patch.

Sources at the inspected v1.14.0 revision:
[finalization](https://github.com/autarchy-ai/Ground-Control/blob/f6314768a83882aadb14275df7b4b204b970c9f6/mcp/ground-control/implement/phase-e-automation.js),
[obligation reader](https://github.com/autarchy-ai/Ground-Control/blob/f6314768a83882aadb14275df7b4b204b970c9f6/mcp/ground-control/lib/execution-obligation-state.js),
[identity lookup](https://github.com/autarchy-ai/Ground-Control/blob/f6314768a83882aadb14275df7b4b204b970c9f6/mcp/ground-control/lib/grc-legacy-compat-3.js), and
[waiver validator](https://github.com/autarchy-ai/Ground-Control/blob/f6314768a83882aadb14275df7b4b204b970c9f6/mcp/ground-control/lib/execution-obligation-v2.js).

## Acceptance boundaries

- Use ordinary PR CI and Sonar for the repair.
  Run mutation acceptance only on the open `dev` to `main` promotion pull request.
  Feature pull requests, pushes, merge events, schedules, and manual runs cannot enable mutation tests.
  Verify the promotion comparison base and the completed result there.
- The historical [diagnostic run](https://github.com/OpenRAE/rae/actions/runs/49241121779) reached the six-hour job limit in both modules.
  Baseline coverage completed before mutation execution began.
  Partial results reported 35 surviving mutations and 72 mutations without test coverage.
  These partial results do not establish completed mutation acceptance.
  The promotion-only policy does not waive the historical test findings.
- Use the authorized manual finalization path for #2104 with the verified v1.14.0 release.
  The current issue thread
  has both the [waiver](https://github.com/OpenRAE/rae/issues/1794#issuecomment-7606424878)
  and a [final report](https://github.com/OpenRAE/rae/issues/1794#issuecomment-7612682658).
  An already-closed replay can establish idempotence. If it short-circuits,
  use the released runner's waiver-evaluation evidence to verify the manual path.
  Preserve the original records and issue state. Report manual success separately from automatic workflow behavior.
- Use the requirement-free route in `.ground-control.yaml` and `.gc/plan-rules.md`.
  The existing ADR-124 tooling package, CLI, imports, and API commitment cover
  the private mutation binding. Run the existing design check. Local tests stay
  targeted. CI owns full test, fuzz, and mutation runs.
- Scope ends at verification tooling and workflow pins. Runtime semantics,
  HTTP error envelopes, published schemas, stores, formal evidence, review
  policy, and scheduled mutation work under #1898 are outside the repair.
