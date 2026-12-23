package authoring

// The reference texts are prose and examples served unchanged.

// overviewText is the language overview.
const overviewText = `# OpenRAE Scenario Description Language (SDL) Overview

## What is the SDL?

Open Reproducible Agentic Environments (OpenRAE) supports agentic environments across non-exhaustive application areas. OpenRAE SDL is the **YAML-based, backend-agnostic authored scenario language** within that system. It defines what authored scenarios mean — not how to deploy them. Backend implementations produce realized environments through runtime contracts.

Its topology and exercise-narrative core descends from the Open Cyber Range
(OCR) SDL. OpenRAE adds composition, participant, evidence, objective, workflow,
and runtime-inventory semantics; the exact live surface is governed by the
normative section catalog rather than a historical count.

## Authoring Sections

A scenario is a YAML document with a required ` + "`" + `name` + "`" + `, optional metadata and
composition fields, and optional authoring sections organized by concern.

### Topology and Software
| Section | Purpose |
|---------|---------|
| ` + "`" + `nodes` + "`" + ` | Compute nodes and network switches — the compute/network topology |
| ` + "`" + `infrastructure` + "`" + ` | Deployment: counts, links, dependencies, IPs, CIDRs, ACLs |
| ` + "`" + `features` + "`" + ` | Software (Service/Configuration/Artifact) deployed to compute nodes |
| ` + "`" + `conditions` + "`" + ` | Health checks (command+interval or library source) |

Per ADR-073 the OCR scoring pipeline (` + "`" + `metrics` + "`" + ` / ` + "`" + `evaluations` + "`" + ` / ` + "`" + `tlos` + "`" + ` / ` + "`" + `goals` + "`" + `) and ` + "`" + `agents.reward_calculator` + "`" + ` were removed from the SDL. Objective success references observable state (` + "`" + `conditions` + "`" + `); graded scoring, reward, and evaluation outputs live in the experiment/evaluator plane (ADR-055/064/069).

### Exercise Orchestration
| Section | Purpose |
|---------|---------|
| ` + "`" + `entities` + "`" + ` | Teams, organizations, people (recursive hierarchy) |
| ` + "`" + `injects` + "`" + ` | Actions between entities |
| ` + "`" + `events` + "`" + ` | Triggered actions combining conditions + injects |
| ` + "`" + `scripts` + "`" + ` | Timed event sequences with human-readable durations |
| ` + "`" + `stories` + "`" + ` | Top-level orchestration grouping scripts |

### Extended Scenario and Experiment Semantics
| Section | Purpose |
|---------|---------|
| ` + "`" + `content` + "`" + ` | Data placed into systems (files, datasets, emails) |
| ` + "`" + `accounts` + "`" + ` | User accounts on nodes |
| ` + "`" + `relationships` + "`" + ` | Typed directed edges (auth, trust, federation, etc.) |
| ` + "`" + `forwarding_agents` + "`" + ` | Scenario-level logical forwarding and shipping agents |
| ` + "`" + `agents` + "`" + ` | Autonomous participants with actions/knowledge/scope |
| ` + "`" + `action_contracts` + "`" + ` | Participant action applicability, effects, failures, and interactions |
| ` + "`" + `observation_boundaries` + "`" + ` | Participant information projections and visibility changes |
| ` + "`" + `outcome_interpretation_rules` + "`" + ` | Interpretation of action observations and local outcomes |
| ` + "`" + `behavior_specifications` + "`" + ` | Versioned bindings across participant behavior surfaces |
| ` + "`" + `evidence_requirements` + "`" + ` | Authored capture obligations, distinct from captured evidence |
| ` + "`" + `objectives` + "`" + ` | Declarative tasks: actor + targets + success + window |
| ` + "`" + `workflows` + "`" + ` | Branching/parallel control graphs over objectives |
| ` + "`" + `variables` + "`" + ` | Parameterization via ` + "`" + `${var_name}` + "`" + ` syntax |

### Top-level Composition Fields
- ` + "`" + `name` + "`" + ` (required), ` + "`" + `version` + "`" + `, ` + "`" + `description` + "`" + `
- ` + "`" + `module` + "`" + ` — publishable module descriptor
- ` + "`" + `imports` + "`" + ` — module imports (` + "`" + `local:` + "`" + `, ` + "`" + `oci:` + "`" + `, ` + "`" + `locked:` + "`" + `)

## Key Concepts

### Variables
- ` + "`" + `${var_name}` + "`" + ` placeholders in field values (NOT in mapping keys)
- Preserved as literal strings during parsing; resolved at instantiation
- Types: string, integer, boolean, number
- Can have defaults, allowed_values, required flag

### Shorthand Expansion
The parser auto-expands common patterns:
- ` + "`" + `source: "pkg"` + "`" + ` → ` + "`" + `{name: "pkg", version: "*"}` + "`" + `
- ` + "`" + `infrastructure: {node: 3}` + "`" + ` → ` + "`" + `{node: {count: 3}}` + "`" + `
- ` + "`" + `roles: {admin: "user"}` + "`" + ` → ` + "`" + `{admin: {username: "user"}}` + "`" + `
- ` + "`" + `features: [nginx, php]` + "`" + ` → ` + "`" + `{nginx: "", php: ""}` + "`" + `

### Key Normalization
- Recognized legacy field spellings are migrated to canonical lowercase
  ` + "`" + `snake_case` + "`" + ` with source diagnostics; canonical authoring uses those names
- User-defined names (node names, feature names, etc.) are preserved as-is

### Cross-Reference System
- Named elements can be referenced by bare name when unambiguous: ` + "`" + `webapp` + "`" + `
- Qualified refs when disambiguation needed: ` + "`" + `nodes.webapp` + "`" + `, ` + "`" + `features.nginx` + "`" + `
- Nested entities use dot-notation: ` + "`" + `blue-team.alice` + "`" + `
- Named services: ` + "`" + `nodes.<node>.services.<service_name>` + "`" + `
- Named ACLs: ` + "`" + `infrastructure.<infra>.acls.<acl_name>` + "`" + `

### Validation Pipeline
1. Bounded YAML parsing with duplicate-key checks
2. Explicit migration to canonical field spelling
3. Shorthand expansion
4. Pydantic structural validation
5. Aggregated semantic validation (cross-references, cycles, IP/CIDR, etc.)
All errors collected before reporting — authors see every issue at once.

### Duration Grammar
Script/event times accept: ` + "`" + `1h 30min` + "`" + `, ` + "`" + `2 days` + "`" + `, ` + "`" + `1m+30` + "`" + `, ` + "`" + `500ms` + "`" + `
Units: y, mon, w, d, h, m/min, s/sec, ms, us, ns

## Quick Example

` + "`" + `` + "`" + `` + "`" + `yaml
name: simple-lab
description: Basic web app scenario

nodes:
  net: {type: Switch}
  web: {type: compute, os: linux, resources: {ram: 2 GiB, cpu: 1}, features: [app]}
  db:  {type: compute, os: linux, resources: {ram: 1 GiB, cpu: 1}, features: [postgres]}

infrastructure:
  net: {count: 1, properties: {cidr: 10.0.0.0/24}}
  web: {count: 1, links: [net]}
  db:  {count: 1, links: [net]}

features:
  app:      {type: Service, source: flask-app}
  postgres: {type: Service, source: postgresql-16}

relationships:
  app-to-db: {type: connects_to, source: app, target: postgres}
` + "`" + `` + "`" + `` + "`" + `

## Python API

` + "`" + `` + "`" + `` + "`" + `python
from raes import parse_sdl, parse_sdl_file, instantiate_scenario

# Parse from string or file
scenario = parse_sdl(yaml_string)
scenario = parse_sdl_file(Path("scenario.yaml"))

# Structural only (skip cross-reference checks)
scenario = parse_sdl(yaml_string, skip_semantic_validation=True)

# Instantiate with concrete variable values
concrete = instantiate_scenario(scenario, parameters={"domain": "corp.local"})

# Check non-fatal advisories
for advisory in scenario.advisories:
    print(advisory)
` + "`" + `` + "`" + `` + "`" + `

## Error Types
- ` + "`" + `SDLParseError` + "`" + ` — YAML syntax or structural issues
- ` + "`" + `SDLValidationError` + "`" + ` — semantic issues (has ` + "`" + `.errors` + "`" + ` list with ALL issues)
- ` + "`" + `SDLInstantiationError` + "`" + ` — variable binding failures

All three derive from ` + "`" + `InvalidInputError` + "`" + ` and the root ` + "`" + `RaesError` + "`" + ` (` + "`" + `raes_contracts.errors` + "`" + `).

Use ` + "`" + `sdl_section_reference` + "`" + ` for details, ` + "`" + `sdl_get_example` + "`" + ` for scenarios, and
` + "`" + `sdl_validate` + "`" + ` to validate SDL YAML.
`

// minimalExample is the small annotated example.
const minimalExample = `# Minimal SDL Example: Pentest Lab
# This demonstrates the core SDL structure with a small, self-contained scenario.

name: simple-pentest-lab
description: Web app with SQL injection targeting a database

# --- Topology: nodes define compute resources and network switches ---
nodes:
  lab-net:
    type: Switch                         # pure connectivity, no OS/resources
    description: Lab network

  webapp:
    type: compute
    os: linux
    resources: {ram: 2 GiB, cpu: 1}      # human-readable RAM
    features: [flask-app]                 # list shorthand for feature bindings
    services:
      - {port: 8080, name: http}          # exposed network service

  database:
    type: compute
    os: linux
    resources: {ram: 1 GiB, cpu: 1}
    features: [postgres]
    services:
      - {port: 5432, name: postgresql}
    asset_value:
      confidentiality: high               # CIA triad classification

# --- Deployment: how many of each, which networks, IPs ---
infrastructure:
  lab-net:
    count: 1
    properties: {cidr: 10.0.0.0/24, gateway: 10.0.0.1}
  webapp:
    count: 1
    links: [lab-net]                       # connected to lab-net switch
  database:
    count: 1
    links: [lab-net]

# --- Software deployed onto compute nodes ---
features:
  flask-app: {type: Service, source: vulnerable-flask-app}
  postgres: {type: Service, source: postgresql-16}

# External weakness assertions use standalone concept bindings.

# --- Typed edges between elements ---
relationships:
  app-to-db:
    type: connects_to                      # authenticates_with, trusts, federates_with,
    source: flask-app                      #   connects_to, depends_on, manages, replicates_to
    target: postgres
    properties: {protocol: tcp, port: "5432"}

# --- User accounts ---
accounts:
  db-admin:
    username: admin
    node: database                         # must reference a compute node
    password_strength: weak                # weak, medium, strong, none

# --- Health checks ---
conditions:
  web-alive:
    proposition: web-available
    command: "curl -sf http://localhost:8080/ || exit 1"
    interval: 15

propositions:
  web-available:
    description: The web service reports its availability as healthy.
    subjects: [nodes.web.services.http]
    basis: declared_state
    predicate:
      kind: presence
      property: service
      semantic_ref: urn:raes:declared-property:service
      operator: exists

assertions:
  web-alive:
    proposition: web-available
    role: postcondition

# --- Teams / people ---
entities:
  blue-team:
    name: Blue Team
    role: Blue                             # Blue, Red, White, Green
  red-team:
    name: Red Team
    role: Red

# Objective success references assertions over typed propositions per ADR-079.
# Graded scoring/reward lives in the experiment/evaluator plane, not the SDL.
objectives:
  keep-web-alive:
    description: Keep the web application available
    owner: blue-team
    success:
      assertions: [web-alive]

# --- Parameterization (${var} syntax, resolved at instantiation, not parse time) ---
variables:
  lab_cidr:
    type: string
    default: "10.0.0.0/24"
    description: Lab network CIDR block
`
