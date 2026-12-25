# Replacing failed or invalid experimental trials

An experiment can allow more trials for an original allocation slot. Add this
optional choice to its `run_plan`:

```yaml
replacement_policy:
  schema_version: trial-replacement-policy/v1
  max_replacements: 2
  replace_on: [failed, invalidated]
```

The choice works with `target_run_count` and with condition-based `allocation`.

The limit counts the added trials of each original slot. It does not count the
original. A failed replacement uses the same budget. The limit can be 0 to
1000, but the total compile work and byte limits also apply. The compiler
refuses booleans, strings and fractions. Each trigger can occur once.

Select only `invalidated` when failed scientific outcomes must stay in the study.

If you omit the policy, no replacement is allowed. To refuse replacement
explicitly, use `{max_replacements: 0, replace_on: []}`. Current documents need
no migration. An omitted field does not change their bytes, commitments or
identities. `replication_policy` and `stopping_rule` only describe the study.

A backend retry, stored data, replay or operation recovery never gives
permission. An SCE-007 retry keeps its entry and run identities. It has its own
attempt budget.

## Explicit allocation and execution

`trial.CompileReplacement` in `implementations/go/processor/trial` uses these inputs:

- the original `trial.Request`;
- the original sealed plan and the slot id;
- a `failed_run` that qualifies;
- all cleanup receipts;
- all `previous_allocations` of the coordinator for that slot, in order.

The result is a `trial.ReplacementResult`. It holds one sealed child plan with
one entry, and a new version of the parent that names its successor. A refusal
gives safe diagnostics and no allocation. The original plans and run versions
never change. A changed policy or other changed input needs a new admission.

The child has new plan, entry, coordinate, cleanup-plan and archive identities.
Use `trial.RealizeEntry` and the normal execution admission. They supply fresh
scenario, workflow, participant, time and credential state. Never copy a failed
snapshot, a credential cache or a history. The first archive version of the
child is `1`. The exact `superseded_by` reference of the parent reserves it.

The condition and the block do not change. A fixed selection keeps its original
row. A sampled policy uses the new coordinate in the current random-stream
engine. Thus a replacement can sample a different variation. Other streams do
not change.

A mixed child keeps the exact apparatus profile of the slot. If the
fresh selection does not agree with it, the compiler refuses and does not bind
again.

You can use a resource again only with cleanup evidence for the last attempt.
All necessary obligations must be successful. The clean-state claim must cover
each affected boundary. Failed, partial, unverified or missing cleanup blocks
reuse. The compiler refuses `fresh-range-required` here, because different
resources need their own admitted isolation evidence. A changed id, directory
or lease is not sufficient.

A portable check does not prove the state of the backend. Before any effect,
the allocator must establish these facts:

- the old trial stopped;
- the state is clean;
- the ownership is live and authorized;
- the backend accepts the work now.

## Coordinator persistence and duplicates

This compiler function has no store, service or automatic failure handler. The
experiment coordinator of the host must put its allocation decisions in one
order. Before dispatch, it must save the ordinal, the child plan and the new
parent version in one atomic step. It uses its own ownership, compare-and-swap
and scoped idempotency boundary.

Durable execution needs durable artifacts. After an uncertain commit, it also
needs a read from the authoritative store. A host without that boundary cannot
claim that its experiments survive a restart.

If two calls compile the same slot and ordinal, they get the same child
identity. A replay of a committed decision with its exact history returns that
decision. It uses no more budget and does not permit a second execution. After
a restart or an uncertain commit, read the committed history before you
allocate. An empty cache does not show an empty history.

The compiler refuses conflicting evidence, gaps, forks, a changed policy and a
history over the limit. A refused compile uses no allocation. Each committed
child uses one, although it was not dispatched.

The SDL `new-trial` response and `fresh_trial_limit` of #1361 ask for a native
failure response. They do not replace the authority of the experiment. An
operation request without that authority still fails admission with
`trial-allocation-authority-required`. This function does not pass that guard
and does not enable general backend recovery.

## Retention, analysis and exhaustion

Keep the exact parent version that the child names. Also keep the new parent
version. The new version keeps the timestamps, the outcome, the results, the
reason and the evidence. It adds the predecessor and successor references, and
it changes the archive status and version. It records admission, not success.

Evidence relations and validation statements belong to the exact original
version. The new version changes only the status. It gives them no new authority,
and it does not claim that the old validation applies to a new artifact.

`admission.ReconcileReplacementTrials` joins the plans, the retained run
versions and the cleanup evidence. For each original slot it returns at most one
eligible leaf. It also returns the shortfalls and the exhausted slots:

- A failed result stays eligible when the policy does not select its status.
- A selected failed leaf stays a shortfall at exhaustion.
- An invalidated, superseded or not-evaluated leaf is excluded.

Do not select the best descendant, and do not delete negative results.

Call `admission.ValidateTrialStudy` with the full retained run history. Supply
`admission.TrialStudyInputs` with `ReplacementPlans`, `CleanupReceipts` and the
normal study evidence. Without this history, it refuses a plan that allows
replacement. The evaluation membership names the eligible leaves. A parent needs
no calibration membership. The checks on tasks, conditions, stochastic control,
evidence content, metrics and target coverage still apply.

The original slots stay the scientific target. A membership that counts a
replaced parent is refused. The retained evidence stays in the current archive
graph.

At exhaustion, the compiler returns
`trial-compiler.replacement-limit-exhausted`. It gives no child and no new parent
version. If it refuses because of cleanup, the primary failure and the cleanup
failure both stay in the record. Keep the shortfalls. State the missing runs and
the replacement bias in the validity notes of the study. Do not increase the
target or claim completion.
