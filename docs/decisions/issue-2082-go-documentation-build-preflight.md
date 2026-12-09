# Go documentation build preflight

Issue #2082 stages a Python-free documentation build on `go-cutover`.
Issue #1803 owns the rewrite of user guides. Issue #1804 owns publication.
This review uses commit `377f9a5c3f21e6cf6d0145cdea5d68d82c3e51de`.

## Content and publication

Use one build entry point for local use, CI and both host adapters.
Keep the build and its native checks runnable without Python, uv or Nox.
Legacy Nox callers can delegate. Keep Python quickstart tests in the Python CI lane while those examples describe Python.
Keep the verified base revision for changed-prose checks. Keep external link checks in their dedicated lane.

Keep `docs/public/` as the curated site root and `https://openrae.github.io/rae/` as the Pages address.
Preserve the public Python site through #1804, including release rebuilds on `main`.
Pages publication stays in the `github-pages` deployment job.
A build on `go-cutover`, a pull request or a manual dispatch from that branch grants no publish access.
The workflow policy recognizes the exact `github.ref == 'refs/heads/main'` deploy job condition.

Check Read the Docs version triggers independently.
The host adapter calls the same build and writes to `$READTHEDOCS_OUTPUT/html`.

Compare a fresh build of the last published Python revision with the candidate.
Include `.html` paths, directory indexes, generated indexes and linked fragments.
A fresh Sphinx build at the reviewed commit produced 48 HTML routes, including twelve redirects.
The local `origin/main` snapshot lacks the newer HTTP and MCP pages. The branch build does not prove which routes are live.

Keep the string-to-string contract in `redirects.json`. The native and Python guards pin its twelve pairs.
Use stable paths where possible. If a route moves, validate its redirect and final target under the host's base path.
Keep one approved redirect source. Retain the host prefix as a build input.

## Go reference

Select implemented public packages and declarations from the [Go consumer API](issue-1825-public-go-api.md) and `implementations/architecture.json`.
Read comments and signatures as data with Go's documentation tools.
Never execute package initialization, examples, generators, commands or HTTP handlers to make the reference.
Use the declared Go build context for file selection. Keep the output order and symbol anchors stable.

Keep page routes independent of module paths. Select the module root, import path and symbols at the reference input.
This lets the runtime owner change the module source at #1804 without changing public routes or build logic.

Use the [repository ownership decision](issue-1891-runtime-repository-boundary.md) for runtime, HTTP and combined CLI references.
The Go package reference describes supported declarations. HTTP routes, CLI options and MCP tool parameters have their own owners.
Preserve those distinctions in navigation and links. Keep schema, default and error semantics with their existing owners.

Identify the source revision. Use the Release Please manifest for version metadata across modules.
Label unpublished builds as such.

## Checks and boundaries

- **Reads and syntax.** Reuse `governance.Check` with `public-docs` and `public-docs-reads`.
  The source scan, pre-open controls and trusted `Documentation` read records serve different checks.
  Use the contained path and bounded read patterns in `governance/repository.go`.
  Use `CheckDocumentationURL` before any directive URL handling that can open a file.
  Keep remote and executable includes disabled. Reject path escapes, unsafe links and non-regular inputs.
  The old exemption recognizes Python suffixes. Authorize only the selected Go source reads at the extraction boundary.
  Page content cannot grant a source exemption. A cached build must preserve any refusal.
- **Render and output.** Adapt the native check for the new renderer's actual HTML routes, search index, sitemap and assets.
  Its current checks assume Sphinx filenames and asset directories. Inspect the shipped formats and verify route completeness.
  Keep downloads and source images byte-identical to their approved inputs.
  Use escaped templates, safe Markdown rendering and a clean, contained output root.
  Fail on route collisions, missing targets and unexpected output. Stage only validated static files.
- **Style and tool admission.** Keep the [style guide](../explain/reference/documentation-style-guide.md), `.vale.ini`, RAES styles and pinned doc-tools and ste-cli.
  Preserve public style and changed-path checks, including protected records and exact filenames.
  The current Vale check needs Docutils for reStructuredText. Any native input conversion must retain prose coverage.
  Treat Go comments as authored prose and review their rendered meaning. Vale cannot verify technical meaning or full ASD-STE100 conformance.
  Reuse `devartifact`, the artifact lock, platform profiles and selector bindings for tool admission.
  Keep full action pins and the credential checks in `tools/tooling_artifact_policy_actions.py` and `governance/tooling_workflows.go`.
- **CI and diagnostics.** Reuse `docs/Makefile`, the Nox verification graph, `canonical-verification.yml`, and the #1799 parity fixtures.
  Keep read-only checkout, no persisted build credentials and Pages write and OIDC permissions in the deploy job.
  Pass validated paths and revisions as arguments. Keep tokens out of process arguments, logs and outputs.
  Keep rendering offline after tool setup. Bound external link checks and refuse credentials and private network targets on every hop.
  Use the repository's `Finding` and `Report` types and `base/fault` categories where applicable.
  Preserve failure exit status and report safe paths and rule IDs. Keep raw parser input, secret URLs and environment values out of errors.

Both positioning checkers read `conf.py`. Preserve the site identity check against the active configuration.
The publisher and Nox tests also assert details of the old build. Keep their coverage for the new entry point and the legacy branch where applicable.
Reuse the existing documentation regressions for a refused read on repeat builds and for excluded routes, search records and assets.

Check the native entry point in a clean environment with no Python. Keep full verification in CI.
Keep the existing public-boundary obligations and valid traceability when an enforcement file moves.
Ground Control treats #2082 as requirement-free. The Go tooling design follows ADR-124 before code changes.

Keep Python product code, normative specifications and contract schemas outside this change.
Avoid a second validation hierarchy, duplicate page and schema inventories, a new public service or a wider workflow migration.
Keep the release and runtime extraction out of this build change.
