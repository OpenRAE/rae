# Author execution and recovery requirements

The optional SDL section `execution_policy` gives complete, scoped requirements.
It uses `execution-policy/v1`.
The [normative specification](../../../specs/sdl/execution-recovery.md) defines the fields
and the supported scope owners.

Existing documents need no edit.
An omitted section gives no new permission to repeat an effect.
Workflow retries and trial cleanup keep their meaning.
Do not turn transport or service restart settings into permission for a second effect.

To state one invocation explicitly, write:

```yaml
name: one-shot
nodes:
  host: {type: compute, os: linux}
execution_policy:
  default:
    policy_id: one-invocation
    revision: '1'
    response: terminate
```

This default has one attempt in total and `after_effect_policy: disallow`.
The selected provider must support the policy explicitly.
Older backend manifests do not state that support, so they reject the request.
Do not remove the diagnostic or drop the field to avoid this refusal.

## Bounded retries

1. Set `response: retry`.
2. Set the total `max_attempts` in the `retry` record.
3. Declare `budget_ms`, `effect_classes` and `evidence_refs` that resolve.

A retry after an absent effect can use `disallow`.
Applied or partial effects need an explicit choice that the provider supports.
An idempotent backend cannot override a policy of one invocation.
A narrower scope replaces the whole policy, and no field is inherited.
Thus, state each choice again.

## Imports and plans

Import expansion binds the module defaults and references to the imported definition.
An explicit node or application policy can override a template policy.
An unrelated default of the caller cannot.
The plan shows the policy, its scope, its version and the evidence that it needs.
Nested imports keep these policies when a declaration gets a new name.
Node binding keys change together with their policy pointers.

All three native phase plans keep the policies. The HTTP plan does too.
An edit to a policy changes the plan digests.
Recovery must use the admitted plan. It must not read a policy again from edited source.

## Unsupported responses

A document can request `resume`, a fresh trial, `reset` or `compensate`.
The native carrier keeps these requests and refuses to run them.
Each one needs an owner for continuation, allocation or cleanup.
A limit on fresh trials is different from a limit on attempts.
This section adds no automatic recovery.
An ordinary scenario needs no experiment.

## Providers and schema readers

A provider can use the [backend operation protocol](backend-operation-supervision.md).
Resolve the native command artifact first.
Then use `admission.BackendAdmissionContext`.

It checks the exact native commitment and the declared policy support.
It asks for the current willingness of the provider only after that.
It calls no effect and gives no authorization.
Keep the existing authorization and terminal-result gates.

If you read the schemas, update these together:

- the draft SDL
- the native plan
- the backend manifest
- the operation capability
- the embedding schemas

The fields stay closed and optional. An omitted field keeps the existing wire payload.
The published schemas and publication records include the extension and its semantic annotations.
JSON Schema checks the shape only. It does not check those semantic rules.
