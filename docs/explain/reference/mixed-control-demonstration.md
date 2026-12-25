# Mixed-control test demonstration

Issue #1018 adds a test harness for RAE.
The harness uses test providers that meet the backend protocols.
It needs no backend distribution, daemon, credentials, or network service.
The [control reference](revised-control-semantics.md) connects these results to current semantics and migration.

## Run the demonstration

The runtime repository owns the live tests of these configurations.
In a checkout of [OpenRAE/runtime](https://github.com/OpenRAE/runtime), run these commands from the root:

```sh
bash tools/fixtures.sh
go -C implementations/go test ./runtime/conformance -run '^TestMixed'
```

The first command gets the pinned test inputs.
The second command runs the mixed probe catalog and the reusable-control cases.
It returns a nonzero exit code if a check fails.

The retained record comes from the Python collector of OpenRAE 11.0.2.
The Go repositories do not contain that collector.
The collector checked the source digest before and after execution.

## Executed configuration matrix

| Configuration | Test apparatus | Result required by the demonstration |
| --- | --- | --- |
| Simultaneous mixed execution | Two active component runtimes; separate bridge, clock coordinator, delivery reader, and observation reader | One mapped action executes and reaches participant history. |
| Staged execution | Transfer service with a separate owner reader | The phase advances after transfer and owner readback. |
| Reusable control | One policy-capable target and trusted live-cut resolver | Four control changes commit; exact retry adds nothing; a stale change is rejected. |
| Governed effect | Modular control providers and the existing handoff owner | A controller change agrees with independent history observation. |
| Strict denial | A denying modular provider | No participant action is dispatched. |
| Reusable control with mixed runtime | The same controlled inputs offered together | The unsupported configuration stays explicit. |
| Distributed dispatch with portable mixed services | A shaped dispatcher without worker authority | The unsupported configuration stays explicit. |

The mixed configuration runs both components in one admitted composition.
It does not infer mixed execution from two separate single-component runs.
The control and effect configurations are separate supported paths.
Their passes do not establish joint support with mixed execution.

The source clock uses an affine mapping with scale two.
The incomparable-order case distinguishes that mapping from identity.
The bridge also translates the portable action into `native:contain-host`, a test-only action label.
The destination test runtime records its actual action count.

The complete mixed probe catalog also exercises missing and reversed mappings, undeclared loss, and incomparable clock segments.
It tests refusal before and after a time grant. It tests a refused start, partial effects, lost delivery, and stale transfer.
Each negative case must produce its intended disposition.
An unexpected failure does not count as successful rejection.

## Evidence and comparison

The [retained test record](../../examples/mixed-control-demonstration/record.json)
contains two separately collected runs.
It keeps their source and host facts, stable measurements, operation IDs, stage digests, and full-bundle digests.
Each collected run had new IDs and full-bundle digests.
The stable comparison digest identifies the measured behavior for the pinned source and setup.

Each bundle contains the existing validated `conformance.Report` payloads.
The mixed report retains its unsupported combinations and therefore has `passed: false`.
The collector succeeded only when every result matched the fixed demonstration expectations.
It did not change that report's meaning.

The bundle also contains selected observations from the harness stores:

- Participant, episode, run, operation, and invocation identities
- Pinned bindings, time models, mappings, and final clock readback
- Complete retained stage reports and composition histories
- Control histories and operation outcomes
- Bridge starts, translated actions, component action counts, and role-call order.

For denied and invalid-order paths, the collector required zero starts and zero action calls.
It joined report evidence digests to the retained stage and control records.
Execution, delivery, observation, and ownership remain separate facts.
Unavailable delivery retains execution without inventing delivery or observation.

The comparison covered source and host facts, case coverage, config digests, results, and measured behavior.
Each bundle kept its own operation IDs and timestamps.
The comparison rejected reused runs and reported drift.

## Limits

This is bounded RAE test evidence.
The test providers are not operational backend implementations.
The results establish no native qualification, universal backend equivalence, physical timing, or simulation-to-operation transfer.
The second process makes a fresh run with the same test tools.
It does not prove that a second party ran the test.

The broader ASR-537 research protocol retains its own scope and lifecycle.
This test demonstration does not promote that requirement.
