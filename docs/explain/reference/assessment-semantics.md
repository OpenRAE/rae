# Assessment semantics

This is the reference for developers who implement `SEM-206` (Assessment
Semantics). ADR-016 governs it. The formal files are
{download}`specs/formal/assessment/README.md <../../../specs/formal/assessment/README.md>`
and
{download}`specs/formal/assessment/pipeline-consistency.md <../../../specs/formal/assessment/pipeline-consistency.md>`;
This note is the working summary.

## The SDL carries no scoring/assessment pipeline

[ADR-073](../../decisions/adrs/adr-073-scoring-reward-language-scope.md) removed
the scoring and assessment pipeline from the SDL authoring language. The SDL
got this pipeline from OCR. These items are not SDL surfaces now:

- The graded chain `conditions -> metrics -> evaluations -> tlos -> goals`.
- The CybORG `agents.reward_calculator` label.

The details are as follows:

- `metrics`, `evaluations`, `tlos` (Training Learning Objectives), and `goals`
  are removed. They gave graded values, thresholds, and trees of objectives and
  goals for training exercises. A grader read them. A participant did not read
  them in the horizon.
- `agents.reward_calculator` is removed. It was a free-text CybORG label that
  was not bound to anything. No validator checked its cross-references.

Authored SDL has no score aggregation. It has no rule that makes a metric
exclusive to one condition. It does not derive an order or a refresh for a
scoring chain.

## What the SDL keeps

- **`conditions`** are observable state. They stay a first-class SDL surface.
  A declared condition compiles to a runtime `evaluation.condition.*` address.
  After binding, the address is `evaluation.condition.<node>.<condition>`.
  Compilation reports a binding that is not bound as
  `evaluation.condition-ref-unbound`. It reports an ambiguous binding as
  `evaluation.condition-ref-ambiguous`.
- **`objectives`** are participant intent. They stay first-class. The `success`
  field of an objective refers **only** to `conditions`. Conditions are
  observable state, in the horizon, and reproducible. The field never refers
  to a graded score. Workflow predicates also refer to `conditions`.
  [objective-semantics.md](objective-semantics.md) gives the full semantics of
  objective success.

## Where graded scoring now lives

These items belong to the experiment and evaluator plane: graded scoring,
cumulative reward, pass/fail evaluation, leaderboard values, and evaluation
outputs. They are never in authored SDL. They are in these places:

- **experiment-core contracts**
  ([ADR-055](../../decisions/adrs/adr-055-experiment-core-contract-boundary.md)):
  `experiment-task-v1` metric definitions and `experiment-study-v1` analysis
  plans.
- **evidence/measure contracts**
  ([ADR-064](../../decisions/adrs/adr-064-experiment-evidence-and-measure-contract-boundary.md)):
  `experiment-evidence-record-v1` (raw evidence) and
  `experiment-derived-measure-v1` (a derived measure or evaluation output).
- **the backend Evaluator**
  ([ADR-069](../../decisions/adrs/adr-069-cage-2-replication-architecture.md)
  §3). It projects facts about reward, objectives, terminal conditions, and
  scoring. The output is OpenRAE evaluation results, evidence records, and
  derived measures.

The runtime contracts for evaluator results and execution stay the portable,
fail-closed observation boundary for evaluated success. These contracts are
the evaluation result and execution rules in
`implementations/go/internal/contract/runtimestate`. Score fields stay in evaluator resources that
support scores, and in measures derived from experiments. They are not in SDL
objectives or participant outcomes.

## Participant outcome interpretation

The SEM-215 layer interprets participant outcomes. It keeps its
`reward_signal` and `evaluation_result` layers as a governed interpretation
relation. These layers do not bind to an SDL `evaluations` section now. A
governed `reward_signal` interpretation is not an authored reward calculator.
It does not add a score or reward field to participant outcome reports.
