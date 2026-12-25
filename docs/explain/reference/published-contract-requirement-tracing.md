# Published-contract requirement tracing

Every schema under `contracts/schemas/` is a normative published contract
(`ADR-009` §7). `implementations/tooling/go/governance/publication_catalog.go` proves the inventory and
`implementations/tooling/go/governance/schema_coverage.go` proves that something exercises each contract.
Neither names the requirement that governs a contract, so a schema could be
published with no owner. `experiment-authoring-input-v1` was linked to `EXP-736`
only after review (issue #675, PR #711).

`implementations/tooling/go/governance/contract_tracing.go` closes that gap. It runs as the
`policy / published contract requirement tracing` stage of the verification graph and
reads the whole published inventory on every run, not the changed-file set.

## The rule

A published contract is **traced** when at least one requirement record under
`docs/requirements/<UID>/requirement.md` whose status is `ACTIVE` or `DRAFT`
carries this link to the contract's exact schema path:

```markdown
- IMPLEMENTS → SPEC `contracts/schemas/<family>/<contract-id>.json` (<contract-id> published schema)
```

- **Only `IMPLEMENTS → SPEC` counts.** `CONSTRAINS`, `DOCUMENTS`, `TESTS`, and
  `VERIFIES` links record a relation other than ownership. An `IMPLEMENTS` link
  to a schema path typed as `CONFIG`, `SCHEMA`, or `DOCUMENTATION` does not
  count as ownership either. Retype it to `SPEC` only where it records that the
  requirement owns the contract. Some such links record a narrower relation,
  such as the vocabulary or temporal rules that one requirement adds to a shared
  SDL schema. Leave those as they are.
- **`CODE_FILE` links never count.** A module link cannot say which contract a
  requirement governs. `implementations/go/conformance/contract.go` registers every
  neutral published contract and several requirements link it as a `CODE_FILE`,
  so accepting module links would mark every contract traced.
- **The path must match exactly.** A link to a document beside the schema,
  such as the catalog `contracts/concept-authority/behavioral-relations-v1.json`,
  does not trace `contracts/schemas/concept-authority/behavioral-relations-v1.json`.
- **`DRAFT` owners qualify.** Requirement governance admits a `DRAFT`
  requirement for implementation work, and the owning requirements of several
  contract families, such as the time and participant-budget contracts, are
  still `DRAFT`. Requiring an `ACTIVE` owner would force a link to a less
  precise requirement.
- **`DEPRECATED` and `ARCHIVED` owners never count.** These are the statuses
  `implementations/tooling/go/governance/requirement_evaluation.go` rejects for implementation work. A
  contract whose only owner is retired is untraced until a live requirement
  owns it.
- **One live owner is enough.** A contract may have several.

The gate reads requirement records offline through
`implementations/tooling/go/governance/requirement_record.go`, the parser behind the repository requirement
source that `tools/policy/requirement_order.yaml` selects. It makes no Ground
Control request, so it runs on every CI policy run. The parser can reject a
record, such as a malformed traceability line, a symlinked record, or a
directory that is not a canonical requirement UID. Such a record fails closed as
`[contract-requirement-record-unreadable]` and owns nothing.

## The inventory

The denominator is every `contracts/schemas/**/*.json` file. The contracts lane
already fails when that tree disagrees with the generated bindings
(`contractgen -check`) or with the publication manifest
(`implementations/tooling/go/governance/publication_catalog.go`). So the gate reads the tree and does not
regenerate the bindings. `implementations/tooling/go/governance/contract_tracing_test.go` pins
the three inventories to one set. A removed schema leaves the tree, so its
tombstone needs no owner.

## Repairing a finding

`[contract-requirement-trace-missing]` names the schema path that has no live
owner. Add the `IMPLEMENTS → SPEC` line to the Traceability section of the
requirement that governs the contract, in the same pull request that publishes
a new schema. Choose the owner by evidence, strongest first:

1. A live requirement already records the exact schema path under another link
   or artifact type. Or it links the contract's own catalog or publication
   record.
2. The pull request or commit that published the schema, or its issue,
   declared the requirement.
3. The requirement's statement names the contract's subject. Prefer a
   requirement that also links the contract's defining module, tests, or
   governing ADR.

Requirement governance admits the evaluated requirement's exact canonical
record, `docs/requirements/<UID>/requirement.md`, alongside its phase's mapped
ownership roots. A contract owner can therefore add its traceability link in
the publishing change even when its phase, such as `runtime-core`, does not
list that record. Other requirement records and files still need the phase's
existing ownership permissions. Requirement status, prerequisite order, and
code/test traceability checks still apply.

When an issue-bound scope file assigns the edited record, bind it to its own
requirement UID. Each assigned owner is checked independently. The self-record
permission applies only to that owner's exact record; other assignments must
satisfy the phase's existing mapped ownership roots.

Do not link a requirement only to turn the gate green. Do not waive a finding
through `tools/policy/exceptions.yaml` because a repair is inconvenient. The
waiver mechanism exists for a finding that is factually wrong.

## Reporting

```console
$ go -C implementations/tooling/go run ./cmd/policycheck \
    -tool contract-requirement-tracing -repo-root "$PWD" -report
```

The report lists every published contract with its live owners, marks a
contract without one as `UNTRACED`, and never gates.
