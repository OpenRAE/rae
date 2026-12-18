---
name: OpenRAE Asset Inventory
about: Capture participant-discoverable asset evidence and map it to OpenRAE.
title: "[INVENTORY] <scenario>: <asset>"
labels: enhancement
assignees: ""
---

# OpenRAE asset inventory issue template

A downstream backend repository can need an issue form to make an inventory of
realized scenario assets. The form follows the OpenRAE method. Copy this file,
or the body below, into the `.github/ISSUE_TEMPLATE/` tree of that
repository.

## Methodology authority

The OpenRAE method for the inventory of assets that participants can find is
the authority:

- Methodology:
  `docs/raes/inventory/asset-inventory-methodology.md`
- Assurance report:
  `docs/raes/inventory/methodology-assurance-report.md`
- Agent workflow:
  `.codex-skills/raes-asset-inventory-capture/SKILL.md` and
  `.claude/skills/raes-asset-inventory-capture/SKILL.md`

## Target

- Scenario:
- Asset id:
- Asset kind: image / running container / VM / host / composed service / other
- Backend/runtime:
- Expected source class: custom-build / upstream-image / runtime-composed
- Allowed discovery vantages:
- Destructive reset allowed: yes / no

## Scope

Capture each fact that a participant or an agent in the range could find in
the realized range. Do not filter by relevance, intent, current backend
support, or elegance. Docker or backend evidence from the host can support
provenance. But it does not make the boundary of what participants can find
smaller.

Secrets of the operator, and secrets outside the scenario, are outside the
inventory boundary. Exclude them, or record a first-class entry in
`capture-limits.txt`. Scenario-target secrets are capture facts when a
participant or agent in the range could find them.

## Required bundle

The asset bundle should include:

- `README.md` with scope, target identity, commands, and limits.
- `capture-evidence.sh` or equivalent committed capture commands.
- `mapping-ledger.yaml`.
- `evidence/captured-at-utc.txt`.
- `evidence/capture-limits.txt`.
- `evidence/evidence-sha256sums.txt`.
- Raw evidence for these facts: discovery vantage, runtime state, provenance,
  packages and SBOM, vulnerabilities, filesystem, relationships, and trust
  surface.

For Docker/Compose/container-image captures, start from:

- `.codex-skills/raes-asset-inventory-capture/scripts/capture-container-evidence-template.sh`
- `.codex-skills/raes-asset-inventory-capture/scripts/normalize-syft-cyclonedx.jq`

## Capture checklist

- [ ] Defined all discovery vantages in the range.
- [ ] Captured the facts that participants can find. These are the network,
      service, process, package, filesystem, credential, trust, relationship,
      data, and configuration facts.
- [ ] Captured the source provenance and the immutable image and artifact
      identifiers. Also captured the runtime configuration and the versions of
      the scanners and tools.
- [ ] Captured the required Trivy CycloneDX SBOM and Trivy vulnerability JSON.
      If not possible, recorded a first-class limit with a ledger reference.
- [ ] Tried Syft, osquery, and filesystem-manifest capture where they apply.
      If not possible, recorded first-class limits with ledger references.
- [ ] Made each normalization that changes evidence deterministic. Committed it
      as a script or jq.
- [ ] Made `evidence-sha256sums.txt` after the evidence capture.

## Mapping and gap triage

For each captured fact, record one mapping disposition in
`mapping-ledger.yaml`:

- `encoded`
- `encoded_with_caveat`
- `blocked_by_raes_gap`
- `blocked_by_aptl_gap`
- `needs_gap_triage`, only while triage is in progress

Before completion:

- [ ] No `needs_gap_triage` mapping remains.
- [ ] Each evidence file has a reference from a fact, a provenance entry, a
      correspondence check, or a capture-limit fact.
- [ ] Each `blocked_by_raes_gap` row links an OpenRAE issue.
- [ ] Each `blocked_by_aptl_gap` row links a downstream backend issue.
- [ ] The correspondence checks tell how later encoding work will compare
      OpenRAE surfaces with new realized evidence.

## Validation

Run the downstream ledger validator before you close the issue:

```shell
aptl raes-inventory schema
aptl raes-inventory validate <asset-dir>
aptl raes-inventory gaps <asset-dir>
```

Also run the usual test and documentation checks of the backend repository.
Run them for each changed code file, doc, template, or committed evidence
file.

## Completion claim

This issue is complete only when each fact in scope that participants can
find has one of these states:

- Captured.
- Mapped to OpenRAE.
- Blocked by a linked OpenRAE or downstream issue with an explicit limit.

These items are proof inputs only: evidence bundles, scanner output,
screenshots, summaries, and backend support limits. They do not replace the
OpenRAE specification or explicit gap records.
