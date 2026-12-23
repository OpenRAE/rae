To get started and run a scenario, see [LilRÆ](https://github.com/openrae/lilrae).

# Open Reproducible Agentic Environments

[![CI](https://github.com/OpenRAE/sdl/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/OpenRAE/sdl/actions/workflows/ci.yml)
[![Docs](https://github.com/OpenRAE/sdl/actions/workflows/docs.yml/badge.svg?branch=main)](https://openrae.github.io/sdl/)
[![OpenSSF Scorecard](https://api.securityscorecards.dev/projects/github.com/OpenRAE/sdl/badge)](https://securityscorecards.dev/viewer/?uri=github.com/OpenRAE/sdl)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](https://github.com/OpenRAE/sdl/blob/main/LICENSE)

OpenRAE, the Open Reproducible Agentic Environments, helps you describe an
agentic environment, check it before anything runs, and keep evidence about
what a run realized. OpenRAE SDL is its YAML language for authored scenarios.

An OpenRAE scenario records the nodes, links, participants, objectives, workflows,
variation, and evidence needs of an environment. OpenRAE checks the scenario
against published rules. A backend that supports the features it needs can
then run it. The backend's reports show what was realized and observed.

![OpenRAE validates an authored scenario and compiles a plan. An external backend, such as BigRAE, LilRAE, or your own backend, realizes and runs it. Simulator and gym adapters are unreleased. Reports and evidence describe the result.](https://openrae.github.io/sdl/_static/raes-ecosystem.svg)

How a scenario reaches a run:

1. Author a scenario in OpenRAE SDL. OpenRAE validates it and compiles a plan.
2. Choose an external backend that supports what the scenario needs. BigRAE
   and LilRAE (formerly APTL) are examples. You can also write your own
   backend. Simulator and gym adapters are unreleased.
3. The backend builds the environment, and participants act in it.
4. Reports and evidence describe what was realized and observed.

## Validate your first scenario

This branch prepares the Go implementation for the combined launch.
The published site continues to describe the supported Python release until issue #1804.

Complete the [quickstart](https://openrae.github.io/sdl/quickstart.html) first. You build the Go command and validate a
small SDL file. You need Go 1.27.5, Git, Bash, and a checkout.
The exercise creates no infrastructure.

To explore research questions, read the [research context](https://openrae.github.io/sdl/research.html). To
cite OpenRAE in your work, use the [citation guide](https://openrae.github.io/sdl/citation.html).

## Choose what you need

- **Tutorials (learn):** Complete the [quickstart](https://openrae.github.io/sdl/quickstart.html). Then
  [inspect and format a scenario](https://openrae.github.io/sdl/tutorials/first-scenario.html). Use the same
  checkout and exercise directory.
- **How-to guides (do a task):** Use the
  [Go guide](https://openrae.github.io/sdl/guides/go.html) or the
  [command-line guide](https://openrae.github.io/sdl/guides/cli.html). To write and check a larger scenario,
  [validate, compile, and inspect a scenario plan](https://openrae.github.io/sdl/sdl/validate-compile-plan.html).
- **Reference (look up facts):** Use the [API reference](https://openrae.github.io/sdl/api/), the
  [SDL specifications](https://github.com/OpenRAE/sdl/tree/main/specs/sdl), and
  the [published contracts](https://github.com/OpenRAE/sdl/tree/main/contracts).
- **Explanation (understand):** Read the [core concepts](https://openrae.github.io/sdl/concepts.html), the
  [research context](https://openrae.github.io/sdl/research.html), and the [current limits](https://openrae.github.io/sdl/limitations.html).

## Choose your route

- **Scenario authors:** Start with the [SDL guide](https://openrae.github.io/sdl/sdl/). Browse the
  [worked examples](https://github.com/OpenRAE/sdl/tree/main/examples/scenarios).
- **Pack authors:** Follow the env-packs
  [quickstart](https://github.com/OpenRAE/env-packs/blob/main/docs/public/quickstart.md).
- **Go and CLI users:** Use the [Go guide](https://openrae.github.io/sdl/guides/go.html), the
  [command-line guide](https://openrae.github.io/sdl/guides/cli.html), the
  [public Go SDL source](https://github.com/OpenRAE/sdl/tree/go-cutover/implementations/go/sdl).
  To serve the runtime over HTTP, read
  [serve the runtime control plane](https://openrae.github.io/sdl/guides/control-plane.html). Connect an approved client through the [MCP guide](https://openrae.github.io/sdl/guides/mcp.html).

- **Participant control:** Use the
  [participant-control guide](https://openrae.github.io/sdl/participant-control.html)
  to govern participant input and output.
- **Backend and adapter implementers:** Read the
  [backend and conformance guide](https://openrae.github.io/sdl/backends.html)
  and see [OpenRAE/adapters](https://github.com/OpenRAE/adapters).
  To admit tool calls inside a participant invocation, read
  [admit participant tool actions](https://openrae.github.io/sdl/guides/invocation-tool-actions.html).
- **BigRAE and LilRAE users:** Install and run each backend from its own
  documentation: [BigRAE](https://github.com/OpenRAE/bigrae) and
  [LilRAE](https://openrae.github.io/lilrae/).
- **Researchers:** Review the [research context](https://openrae.github.io/sdl/research.html),
  [current limits](https://openrae.github.io/sdl/limitations.html), and [citation guide](https://openrae.github.io/sdl/citation.html).
- **Contributors:** Read the
  [contribution guide](https://openrae.github.io/sdl/contributing.html), the
  [governance model](https://github.com/OpenRAE/sdl/blob/main/GOVERNANCE.md),
  and the
  [developer documentation index](https://github.com/OpenRAE/sdl/blob/main/docs/README.md).
- **Help:** See [get help](https://openrae.github.io/sdl/support.html) for issues and private security
  reports.

## What OpenRAE provides

OpenRAE owns the meaning of an authored scenario and the formats around it:

- the OpenRAE SDL language, its specifications, and published schemas;
- published contracts for the data that tools and backends exchange;
- validation and processing that check a scenario and compile plans;
- conformance tests that check whether a backend honors a stated boundary;
- reference tools: public Go libraries, the `raes` and `raes-mcp` commands, examples, and
  test doubles for backend authors; and
- evidence structures that record what was requested, realized, and observed.

These parts make scenario intent portable, checkable, and shareable. They also
tie that intent to evidence about what a backend realized.

Cyber, AI security, AI safety, testing, research, and evaluation are
non-exhaustive application areas. Additional domains can add their own
profiles, assets, examples, vocabularies, backends, and evidence rules.

## Run a scenario on a backend

This repository includes contracts, stubs, and conformance tests. It does not
include a concrete deployment backend or a managed environment service.

External backends realize scenarios outside this repository:
[BigRAE](https://github.com/OpenRAE/bigrae),
[LilRAE](https://github.com/OpenRAE/lilrae), or your own backend. To write a
backend, start with the [backend and conformance guide](https://openrae.github.io/sdl/backends.html).
[OpenRAE/adapters](https://github.com/OpenRAE/adapters) holds adapter projects
for simulators and cyber gyms. None is released. Each adapter's own conformance
reports and evidence records state what it can run.

BigRAE, LilRAE, and the adapters are separate projects with their own
documentation. This repository does not ship or certify them. A backend's own
reports and conformance evidence state what it supports.

## Package and share scenarios

[OpenRAE/env-packs](https://github.com/OpenRAE/env-packs) owns environment
pack structure, schemas, templates, and the tools to author, validate, and
release packs. A pack carries OpenRAE SDL scenarios and other reusable assets.
OpenRAE remains authoritative for the SDL, concept, and reusable-asset
trust-policy meanings a pack relies on. Catalogs make packs easier to find.
They do not add SDL semantics.

## Know the limits

An authored scenario records intent. A backend may realize only the parts it
supports. Reports and evidence show what was accepted, changed, observed, or
left unsupported.

OpenRAE can support a bounded reproduction attempt. It does not promise
deterministic runtime behavior, equal outcomes, exact replay, scientific
validity, or reproducibility. Read the [current limits](https://openrae.github.io/sdl/limitations.html) before
choosing OpenRAE for a study or integration.

## Cite OpenRAE

Use the [citation guide](https://openrae.github.io/sdl/citation.html). It gives the software citation. Also
record the release or commit, scenario, backend, and run evidence that you used.

OpenRAE is released under the
[MIT License](https://github.com/OpenRAE/sdl/blob/main/LICENSE). Third-party
notices are in
[THIRD_PARTY_NOTICES.md](https://github.com/OpenRAE/sdl/blob/main/THIRD_PARTY_NOTICES.md).

Consumer license terms and release evidence are in [Consumer licensing](https://openrae.github.io/sdl/licensing.html).
