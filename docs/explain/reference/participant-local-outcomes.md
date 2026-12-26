# Participant-local outcome reporting

A local outcome describes a declared task or effect of a participant.
It does not depend on an objective, an evaluator or a reward producer.
A successful action alone does not show that the outcome was reached.
The declared effect criteria need recorded evidence.

## Declare an outcome

1. Add `local_outcome` to a SEM-215 rule.
2. Set `semantic_version: 2.0.0` on the rule and `model_version: 1.0.0` on the local outcome.
3. Select `task_completion` or `effect_realization`.
4. Explain the basis of each criterion.
5. Bind each criterion to a declared action source or effect.

The policies are `retain_until_explicit_correction`, `exact_observation_cut` and
`reset_without_transfer`. These rules can have empty downstream targets.

Bind the rule through `outcome_interpretation_rule_refs` of a behavior specification.
Select the participant with `participant_refs`, or its entity role with `participant_role_refs`.
A shared action contract alone does not give permission to use a rule.

## Report an outcome

1. Supply the compiled model as `control.Options.Participants.OutcomeModel`.
2. Supply a `provider.AtomicStore`.
3. Read the snapshot and its revision together with `LoadSnapshotState`.
4. Make a typed `control.ParticipantOutcomeRequest`.
5. Send it with `ControlPlane.RecordParticipantOutcome`.

The caller must be an authenticated operator.
That identity must be bound to the target and the participant.
The request names the participant, episode, outcome, report event and rule.
It also gives the expected revisions of the outcome and the snapshot.
The runtime computes the result from recorded history.

The receipt names the durable operation and its audit record.
You can repeat an exact request safely.
A changed request with the same event ID fails.

After a revision conflict, read the state again and use a new event ID.
A correction adds a new report.
It names each excluded observation and gives a reason. It keeps the earlier exclusions.

## Read an outcome

The read takes a participant address and an outcome ID.
It returns the report of the current episode, with `current`, `stale` or `absent`.
A partial result can exist together with unknown knowledge.
The order of arrival does not settle evidence that conflicts.
A reset selects no report of an earlier episode, and it keeps the history.

These operations are for an embedding operator.
Participant views do not show outcome criteria, references or knowledge.
The generic HTTP snapshot also leaves out the private outcome history.
There is no HTTP route for outcomes.
An evidence reference gives no access to the evidence.

## Read historical reports

Use the report readers in `implementations/go/contract/admission`.
A version that is not supported fails.
A v1 report keeps its original meaning.
To adopt v2, make a new report from recorded history and keep the original.

The [normative semantics](../../../specs/formal/participant-semantics/local-outcomes.md)
define the category, evidence, transition, freshness and compatibility rules.
