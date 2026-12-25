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

- **`conditions`** declare executable probes. A probe gives a command and an
  interval, or a library source. A probe result is not a truth claim. A
  condition can name the proposition that it observes. Each binding on a node
  compiles to the address `evaluation.condition.<node>.<condition>`. If no
  condition with that name is declared, compilation reports
  `evaluation.condition-template-ref-unbound`.
- **`propositions`** and **`assertions`** state truth claims that do not depend
  on a backend. A proposition states the claim. An assertion gives the claim a
  role and a polarity. The roles are `precondition`, `invariant`, and
  `postcondition`. The outcome is `true`, `false`, `unknown`, or `unsupported`.
- **`objectives`** are participant intent. The `success.assertions` field of an
  objective refers only to `invariant` or `postcondition` assertions. It never
  refers to a probe or a graded score.
  [objective-semantics.md](objective-semantics.md) gives the full semantics of
  objective success.
- **Workflow predicates** can refer to `precondition` assertions, objectives,
  and the state of earlier steps. They never refer to a probe or a graded score.

[ADR-079](../../decisions/adrs/adr-079-backend-neutral-proposition-and-truth-semantics.md)
separates probes from truth claims. The formal rule is
{download}`specs/formal/objectives/declarative-objective-semantics.md <../../../specs/formal/objectives/declarative-objective-semantics.md>`.

### Example

This extract is from
{download}`reconciliation-demo-v2.sdl.yaml <../../../examples/scenarios/reconciliation-demo-v2.sdl.yaml>`.
The two assertions use one proposition in different roles. The workflow branch
uses the precondition. The objective uses the postcondition.

```yaml
assertions:
  health:
    proposition: health
    role: postcondition
    polarity: positive
  pre-health:
    proposition: health
    role: precondition
    polarity: positive

workflows:
  flow:
    description: primary
    start: branch
    steps:
      branch:
        type: decision
        when:
          assertions:
            - pre-health
        then: finish
        else: finish
      finish:
        type: end

objectives:
  initial:
    owner: blue
    success:
      assertions:
        - health
    window:
      scripts:
        - timeline
      events:
        - kickoff
      workflows:
        - flow
      steps:
        - flow.branch
```

The scenario also declares a condition with the name `health`. That condition
does not name a proposition. Thus, its result is not evidence for either
assertion.

### Migrate from `conditions`

The parser rejects the earlier `conditions` field in these locations:

| Rejected field | Diagnostic |
| --- | --- |
| `success.conditions` in an objective | `objective success.conditions cannot state backend-neutral truth; declare propositions and assertions, then reference success.assertions` |
| `conditions` in a workflow predicate | `workflow predicate conditions cannot state backend-neutral truth; reference precondition assertions` |

The Python parser and the `sdl_diagnostics` MCP tool show this text. The
`raes semantic` commands show the code `sdl.model.invalid` without this text.
With `--output json`, the `address` field gives the location of the object that
contains the rejected field.

Declare a proposition for the claim. Then declare an assertion with the correct
role, and refer to that assertion. To keep the probe, name the proposition in
the `proposition` field of the condition.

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
`EvaluationResultContract`, `EvaluationExecutionContract`, and
`validate_evaluation_result()`. Score fields stay in evaluator resources that
support scores, and in measures derived from experiments. They are not in SDL
objectives or participant outcomes.

## Participant outcome interpretation

The SEM-215 layer interprets participant outcomes. It keeps its
`reward_signal` and `evaluation_result` layers as a governed interpretation
relation. These layers do not bind to an SDL `evaluations` section now. A
governed `reward_signal` interpretation is not an authored reward calculator.
It does not add a score or reward field to participant outcome reports.
