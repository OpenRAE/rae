# Related-work comparison

The frozen comparison shows no overall winner. Each system is strong in a
different area:

- OpenRAE has the best result for expressive breadth in the stratum of
  scenario authoring.
- VSDL and CRACK have stronger evidence for formal analysis.
- OCR SDL has stronger evidence that its authoring is mature in deployment.
- CybORG has stronger evidence for participant models that run.
- CACAO and Cyber FOM have stronger standards governance in their scopes.

This result is a research snapshot that you can reproduce. It is not a
marketing rank. It keeps breadth apart from quality, maturity of the
implementation, standardization, and community governance. It also keeps the
OpenRAE features that are partial, missing, outside the SDL, or deliberately
excluded.

## Reproduction bundle

The comparison has three files. Each file has its own revisions:

- [`protocol-v1.json`](../../research/related-work-comparison/protocol-v1.json)
    records the plan before the work. The plan has the corpus, the scope strata,
  and twelve axes. It also has the rubrics, the authoring tasks, the negative
  cases, the source rules, and the analysis rules.
- [`extraction-snapshot-2026-07-13.json`](../../research/related-work-comparison/extraction-snapshot-2026-07-13.json)
    freezes the identity of each source. It records each cell of system and
  axis. It records each walkthrough of system and case. Each record has exact
  locators in the primary source.
- [`analysis-v1.json`](../../research/related-work-comparison/analysis-v1.json)
    records the Pareto frontiers for each scope. It also records the weight
  profiles that were declared first, the rank reversals, and the bounded
  public claims.

Each system stays a separate observation. Cyber DEM is not merged with Cyber
FOM. CRACK is not merged with VSDL. Systems with different purposes stay in
different scope strata. A value of `out of scope` is not a zero.

## Evidence matrix and findings

A tool makes the block below from the frozen files.
`tools/check_related_work_comparison.py` checks it. Each ordinal level follows
the rubric of its axis. A level is not an interval measure. You cannot add the
levels to get one quality score for all uses.

<!-- related-work-comparison:start -->
Frozen snapshot: `snapshot-2026-07-13` under protocol `protocol-v1`.
Scores are axis-specific ordinal evidence levels: 0 absent, 1 limited, 2 substantial, 3 strong.
`oos` means the axis is outside the system's declared scope and is never treated as zero.

| Axis | OpenRAE | OCR SDL | CybORG | CACAO 2.0 | Cyber DEM | Cyber FOM | CRACK | VSDL |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Expressive breadth | 3 | 2 | 2 | 1 | 2 | 2 | 2 | 2 |
| Semantic precision | 3 | 1 | 2 | 3 | 3 | 3 | 3 | 3 |
| Formal analyzability | 1 | 0 | 1 | 1 | 1 | 2 | 3 | 3 |
| Concrete-syntax soundness | 3 | 2 | 2 | 3 | 2 | 3 | 2 | 2 |
| Composition and versioning | 3 | 1 | 2 | 3 | 2 | 3 | 2 | 3 |
| Experiment design | 2 | 1 | 3 | oos | oos | oos | 0 | 0 |
| Participant modeling | 2 | 1 | 3 | oos | oos | oos | 1 | 1 |
| Provenance and evidence | 3 | 1 | 1 | 3 | 1 | 1 | 0 | 0 |
| Interoperability | 2 | 1 | 2 | 3 | 3 | 3 | 0 | 0 |
| Usability | 1 | 2 | 2 | 2 | 1 | 1 | 1 | 1 |
| Implementation maturity | 1 | 2 | 3 | 3 | 2 | 3 | 1 | 1 |
| Governance and community | 1 | 1 | 2 | 3 | 3 | 3 | 0 | 0 |

### Evidence-bounded findings

- **No Overall Winner.** Evidence status: `partial`. No overall winner is supported: the four declared scope strata are analyzed separately, and the scenario-authoring first-ranked system changes across the four declared weight profiles.
- **Scope Qualified Breadth.** Evidence status: `partial`. Within the four-system scenario-authoring stratum and this frozen rubric, OpenRAE is the sole expressive-breadth leader at level 3. This is the broadest combined surface observed in this corpus; `highest quality` is not supported, and standardization or maturity do not follow from breadth.
- **Maturity Governance.** Evidence status: `partial`. OpenRAE records level 1 for governance and community. CACAO 2.0 records level 3 and Cyber FOM records level 3 on that axis. OpenRAE records level 1 for implementation maturity. CybORG records level 3 and OCR SDL records level 2 on that axis. These are axis-specific evidence comparisons, not cross-scope overall rankings or adoption claims.
- **Sensitivity.** Evidence status: `partial`. Across the declared scenario-authoring profiles, breadth and composition ranks OpenRAE first, formal rigor ranks VSDL first, and maturity and governance ranks OCR SDL first. This observed reversal prohibits a weight-independent winner claim.

### Sensitivity of scenario-authoring rankings

| Weight profile | First-ranked system | Recorded totals |
| --- | --- | --- |
| `equal-evidence` | OpenRAE | OpenRAE=25, VSDL=16, CRACK=15, OCR SDL=15 |
| `breadth-and-composition` | OpenRAE | OpenRAE=42, OCR SDL=21, VSDL=21, CRACK=18 |
| `formal-rigor` | VSDL | VSDL=39, CRACK=37, OpenRAE=32, OCR SDL=12 |
| `maturity-and-governance` | OCR SDL | OCR SDL=26, OpenRAE=22, CRACK=10, VSDL=10 |

### OpenRAE delivery limits retained in the matrix

- **Formal analyzability (1).** Full solver-backed whole-scenario verification remains outside the current implementation.
- **Experiment design (2).** Controlled allocation and factor/study concerns live in experiment contracts, and several delivery rows remain external or incomplete.
- **Participant modeling (2).** Participant budgets, reference trajectories, hidden benchmark assets, and verifier/adjudication remain missing or partial.
- **Interoperability (2).** Published profiles exist, but independent multi-vendor conformance and substitution evidence remains limited.
- **Usability (1).** No independent author population, completion-time, effort, or error study is frozen in this corpus.
- **Implementation maturity (1).** The delivery assessment retains partial, missing, external-contract, and deliberately-excluded concerns; formal prose is not counted as shipped behavior.
- **Governance and community (1).** Governance is explicit but project-led; standardization and independent adoption are not claimed.

Cell rationales, exact source locators, task walkthroughs, and source digests are in the
[frozen extraction snapshot](../../research/related-work-comparison/extraction-snapshot-2026-07-13.json).
<!-- related-work-comparison:end -->

## Interpretation boundaries

The matrix is only one view of the extraction snapshot. A level of `3` means
strong evidence for the rubric of that axis. It does not mean that the system
is better overall.

`Usability` stays at `2` or less. This corpus has
documentation and walkthroughs of the source. It does not have an independent
study of authors. Such a study would disclose the population and measure the
effort, completion, and errors.

The sensitivity table deliberately shows reversals:

- A weight on formal rigor puts VSDL first.
- A weight on maturity and governance puts OCR SDL first.
- A weight on breadth and composition puts OpenRAE first.

The protocol does not let you select a weight after you see these results.

The source walkthroughs do not run code from third parties. Normal
verification is offline. It checks these items:

- The archived metadata and digests.
- The evidence references.
- The rectangular coverage.
- The analysis, which it calculates again.
- The block on this page that the tool made.

## Reproduce the checks

From the repository root:

```bash
implementations/python/.venv/bin/python tools/check_related_work_comparison.py
implementations/python/.venv/bin/python -m pytest \
  implementations/python/tests/test_related_work_comparison.py
```

The research [index](../../research/related-work-comparison/index.md) describes
the extraction workflow. The [search log](../../research/related-work-comparison/search-log.md)
records the frozen set of sources and the decisions about how to get them.

## Related material

- [Design Precedents](precedents.md) maps each OpenRAE concept to its lineage.
- [Lineage and Prior Work](lineage.md) gives the map of sources as a story.
- [Scientific Scenario Completeness](scientific-scenario-completeness.md)
  keeps the intended-use profiles apart from the current delivery status.
- [Documentation Style Guide](../reference/documentation-style-guide.md)
  gives the rules for accuracy, citations, and current state that this page
  uses.
