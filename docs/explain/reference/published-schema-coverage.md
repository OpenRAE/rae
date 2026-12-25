# Published-schema coverage

Every schema under `contracts/schemas/` is a normative published contract
(`ADR-009` §7). `implementations/tooling/go/governance/publication_catalog.go` checks the
*inventory*:

- The manifest and the tree agree.
- Each entry has its stability class and its canonical content hash.
- A stable schema changes only as `ADR-061` permits.
- A removed schema leaves a tombstone.

It does not ask whether the repository ever uses the contract.
`implementations/tooling/go/governance/schema_coverage.go` asks that question for each schema
path in the inventory. It runs as the `schema-coverage` check of the policy lane.
It reads the full tree each time and not only the changed files. A deletion can
remove coverage, and the list of changed paths does not include deletions.

## The rule

A published schema is **covered** when one or more of these conditions is true:

1. **Corpus coverage.** One or more files in the repository route to that schema
   path through `implementations/tooling/go/governance/json_routes.go`. The contracts lane
   validates the same files, so this evidence is executable. These items are not
   coverage: an empty `valid/` directory, a family with only `invalid/` cases and
   an empty directory.

2. **Formal coverage.** The schema path is a `delivered_artifacts` entry of a
   subsystem in `specs/formal/assurance-fulfillment.yaml`. It is usually the
   `typed_ir_or_contract_coverage` of that subsystem. A `waived_artifacts` entry
   never counts, because a waiver records an open obligation.

3. **Declared alternate coverage.** The publication record of the contract has a
   valid `coverage` association. It names the evidence that uses the contract
   when neither of the other routes reaches it.

**A formal model is never necessary.** Condition 2 is one of three. The gate does
not read a formal-method (FM) level and does not decide whether one applies. That
decision belongs to `specs/formal/assurance-policy.yaml` and
`assurance-fulfillment.yaml`. `implementations/tooling/go/governance/assurance_policy.go`
checks them. A structural contract can pass on condition 1 only.

The check reads all draft and stable entries through
`implementations/tooling/go/governance/publication_catalog.go`. It excludes the
`removed_schemas` tombstones. It uses the current schema each time, so a changed
contract must meet the rule again.

## Routing completeness

Condition 1 depends on the router. A document can name a published contract while
no route reaches it. The contract then seems covered, and the document can become
wrong without a failure. For this reason, each tree with such documents is a row
in `versionedJSONRoutes`. The rows include the profile trees,
`contracts/provenance/`, `contracts/realization-envelopes/` and
`contracts/concept-authority/history/`. A `migration/` corpus routes in the same
way as a `valid/` corpus.

`TestEveryContractDocumentIsRoutedOrFrozen` checks the full tree. Thus you cannot
add a new corpus tree without a route.

A pull request controls these trees, so the check accepts only regular files. It
never follows a tracked symlink. A link could point to a file on the runner and
put its content into the diagnostics. The same limit applies to declared evidence.

There is one type of exception, and it is not a waiver. Some documents record a
dated fact in the shape that their contract had at that time.
`tools/policy/historical_identity_records.json` lists them, and
`implementations/tooling/go/governance/identity_manifest.go` pins their content hash.

A check
against a later revision would need an edit that the pin does not permit. The
router excludes these documents, but the contract still needs coverage. For
example, `contracts/provenance/sdl-lineage-ledger-v1.json` is excluded.
`sdl-lineage-ledger-v2.json` supplies the coverage of that contract.

## Repairing a reported gap

`[schema-coverage-missing]` names the schema path without evidence. Use the first
of these repairs that applies:

1. **Route a document that exists.** Perhaps a real document of the contract is
   in the tree without validation. Add its tree to `versionedJSONRoutes` in
   `implementations/tooling/go/governance/json_routes.go`. The contracts lane then validates
   the document, and coverage follows. This is one row in a table. Do not add a
   branch for one contract to the coverage gate.
2. **Add a real example document.** Most families keep their examples in
   `contracts/fixtures/<family>/<contract-id>/{valid,invalid}/*.json`. A positive
   case must agree with the published schema and its Go validator. One of the two
   must refuse a negative case. The schema refuses a wrong shape, and the
   validator refuses a wrong meaning. A negative case that nothing refuses is not
   evidence.
3. **Declare the alternate evidence.** If the contract has no document of its
   own, record the association on the publication record.

Do not create placeholder documents to make the gate pass. Do not use
`tools/policy/exceptions.yaml` because a repair is difficult. A waiver is only for
a finding that is false.

## The `coverage` association

`implementations/tooling/go/governance/publication_catalog.go` does not check unknown keys on a
publication record. `implementations/tooling/go/governance/schema_coverage.go` owns this shape.
In `contracts/schema-publication/entries/<contract-id>.json`:

```json
"coverage": {
  "rationale": "Why no conventional corpus route reaches this contract.",
  "sources": [
    {
      "kind": "embedded",
      "path": "contracts/schemas/experiment-core/experiment-run-v1.json",
      "pointer": "/x-raes-invariants/0",
      "schema_pointer": "#/$defs/RaesSemanticInvariantEntryModel",
      "supports": "The behavior and validation phase this source carries."
    }
  ]
}
```

These rules apply:

- The keys are fixed at both levels. `rationale` has 20 to 500 characters. Each
  `supports` has 10 to 200. It names the behavior and the validation phase, and
  not only the contract id.
- `sources` has one to eight different paths. One schema can name many sources,
  and many schemas can name one source.
- Each path must pass the path and regular-file checks before a read. A symlink,
  a path outside the repository and an irregular file are refused. Each read has
  a size limit.
- `kind: "fixture"` is a `.json` file under `contracts/`. Its `schema_version`
  must name this contract as `name-v1` or `name/v1`. **The gate then validates
  the file against the published schema.** An invalid corpus case is refused. A
  file that only contains a payload of the contract is refused too.
- `kind: "embedded"` names a node in another file with an RFC 6901 `pointer`. Use
  it when the contract is a part of another artifact. An optional
  `schema_pointer` of the form `#/$defs/<Name>` selects the definition for the
  node. The gate finds it in the `$defs` of the published schema and validates
  the node. Contracts can share one file at different nodes, and one contract can
  name many nodes.
- A contract id in a list of strings is a mention and not a payload.

The gate computes both kinds on each run. It never trusts the claim. There is no
kind for "a test that uses this contract". A file that contains only the name
would pass such a check, so the gate could never show that the claim is false.

The gate shows that each source agrees with the published schema. It does not show
that the source covers the full meaning. The `rationale`, the `supports` text and
the review of the change carry that decision.

An association with any failure gives `[schema-coverage-declaration-invalid]` and
no coverage. One good source does not save an old or repeated one. The two rule
ids are different, so you can tell a wrong association from a missing one.

## Reporting

```console
$ go -C implementations/tooling/go run ./cmd/policycheck \
    -tool schema-coverage -repo-root "$PWD" -report
```

The report groups the contracts by the condition that covers them. It never
blocks. It shows which contracts depend on a declaration and not on corpus
evidence.
