# Go documentation migration preflight

Issue [#1803](https://github.com/OpenRAE/rae/issues/1803) prepares usage and contributor documentation for the combined Go launch.
It does not publish that documentation.
The user later approved the missing assigned-trial behavior in this issue.
The [implementation design](issue-1803-go-documentation-design.md) records that added scope.

This review uses source revision `8cf8d43153d163931df00c6cc78ef3fa139d678c`.
The issue has no requirement UID. Do not invent one.

## Repository owners

Reuse the [documentation build design](issue-2082-go-documentation-build-design.md) and the [runtime ownership decision](issue-1891-runtime-repository-boundary.md).
No new ADR, product package, schema, or documentation framework is needed.
The existing architecture model remains authoritative. The assigned-trial repair adds only the dependencies declared in its design.

| Surface | Canonical owner and boundary |
| --- | --- |
| SDL, contracts, processing and authoring APIs | `OpenRAE/rae`; public imports come from `implementations/architecture.json`, `consumer_api`, and the consumer fixture in `implementations/go/testdata/consumer`. |
| `raes-mcp` | `OpenRAE/rae`; `implementations/go/cmd/raes-mcp` serves authoring tools over standard input and output. It imports no runtime. |
| Combined `raes`, HTTP, stores and workers | `OpenRAE/runtime`; the staged source remains in this checkout until #1804. `command/authoring.Commands()` supplies the retained authoring commands. |
| Public Go reference and site build | #2082 already supplies `docs/Makefile`, `docs/site/build.sh`, `reference.sh`, Hugo layouts and native guards. #1803 changes usage guidance. |
| Publication and paired release qualification | #1897 records the exact rehearsal and pair. #1804 activates the combined launch and documentation. |

Describe library import paths separately from executable installation origins.
Do not install a second `raes` from the SDL repository or rename either binary.
Retain command names, flags, exit statuses, HTTP contracts, and MCP tools.
Do not copy the command registry, OpenAPI document, or MCP input schemas into a second maintained authority.

The install guidance needs explicit SDL and runtime versions, artifact origins, and source revisions.
Those versions are independent; equal version numbers do not establish compatibility.
Use the qualified pair from the release rehearsal, with its module and contract bundle identities.
Until that pair exists, label checkout instructions as preparation and identify the unresolved release inputs.
Do not invent download names, runtime module paths, release tags, or successful installation evidence.
Do not use a floating `latest`, sibling checkout, or committed local `replace` as release evidence.

## Content, addresses and publication

Use the issue's path scope rather than its historical page count.
Keep the generated API pages under their #2082 owner; link usage guidance to them.
Keep source comments and generated signatures together. Do not hand-maintain their generated output.

Remove the Python API instructions while preserving `guides/python.html`.
Use `docs/public/guides/python.md` as a short migration landing page with links to the supported Go, CLI, HTTP and MCP routes.
Both `tools/check_public_docs.py` and native `governance/docs_sources.go` require that filename.
This retains the address without changing either guard or the exact twelve-pair redirect contract.
Do not leave Python installation or import examples on the landing page.
Keep useful heading anchors or account for their incoming links.

`docs/public/redirects.json` is the maintained redirect map.
Its exact pairs are also checked by both implementations; a new redirect needs agreement across these existing checks and the renderer.
Keep `api/index.html`, section indexes, search, `genindex.html`, `py-modindex.html`, and approved asset/download addresses.
The output inventory derives ordinary pages from current sources. It alone cannot detect a deleted historical route.
Compare the candidate with the published route inventory recorded by #2082, including fragments and host prefixes.

Keep `docs/public/` as the curated root and the existing GitHub Pages and Read the Docs hosts.
`.github/workflows/docs.yml` currently builds without a Pages upload or deployment job.
`.readthedocs.yaml` cancels branch and preview builds with exit code 183.
Preserve both controls. Do not enable publication or update the live Python site in this issue.
Root documentation on `go-cutover` must distinguish the prepared Go usage from the supported Python release.

The #1777 record already points to `docs/migration/go-cutover.md`.
Add new usage links there when needed. Preserve the normative record under `specs/` and its notice window.
The Python import API has no Python replacement.

Preserve the decisions that Go does not read Python stores and Python runs do not continue in Go.
The [Temporal design](issue-1793-temporal-execution-design.md) assumes no in-flight Python histories at cutover.
Do not turn compatible wire fields into a claim of workflow-history or store migration support.

## Cross-cutting admission and operational boundaries

Examples pass through the same boundaries as production callers.
Check each applicable layer, including constructors outside the page's main feature.

| Layer | Canonical incumbent and required treatment |
| --- | --- |
| Source reads and rendering | `governance/docs_sources.go`, `docs_reads.go`, `docs_markup.go`, and `docs/site/build.sh` enforce curated, bounded, regular-file reads. Keep includes contained, remote/executable content disabled, escaped templates, and fresh checked output. Link repository-only material by an approved absolute URL. |
| SDL parsing and meaning | Public `sdl` APIs, `base/ingress`, `contract/validation`, and `contract/admission` own parsing, shape checks and semantics. Reuse `contracts/schemas/sdl/sdl-authoring-input-v1.json` and approved example bytes. A JSON unmarshal alone does not establish semantic admission. Parsing, compilation, planning, execution and evidence remain distinct. |
| Module trust and provenance | `sdl/module` owns registry resolution, lock records, bounded bundle admission and trust policy. Keep digest, signer and source checks in that owner. Do not equate an available import with a trusted import or weaken policy to make an example pass. |
| Environment and secret shapes | The SDL schema and `contract/admission/sdl_environment.go` own runtime environment records. They are not an arbitrary environment map. `value_from` requires `generated_artifact` and `output`; semantic admission checks the referenced output and rejects `producer_private` consumption. It cannot accompany a nonempty value or `operator_secret` classification. Redacted/operator-secret values omit raw material. Keep authored fixture values distinct from operator credentials. `internal/base/secretref` validates logical identifiers; it does not resolve secrets. |
| HTTP configuration and authorization | `runtime/httpapi.New`, `DefaultSecurity`, `freezeSecurity`, and `copyPrincipal` validate and freeze configuration. Defaults contain no credentials. Keep valid distinct header names, positive limits, closed roles, exact target identity, and distinct control/audience subject bindings. Proxy identity requires explicit trust and a protected proxy path. Core subject and operation policy remains necessary after transport authentication. |
| HTTP bodies and DTOs | `httpapi/body.go`, route admission, `contract/binding` and portable validation own strict decoding, bounded ingress and route-specific shapes. `binding.Field` distinguishes absent, null and supplied values without inserting defaults. `runtime/httpapi/openapi.json` owns the HTTP description. Native owner records are not automatically HTTP DTOs; preserve `wireResponse` projections. Reuse required idempotency and revision conditions from each route. |
| HTTP host and lifecycle | The handler starts no listener. The host owns TLS, listener isolation, header/body/time/connection limits and credential acquisition. P2 requires an eligible P1 owner. `WEB_CONCURRENCY` and `UVICORN_WORKERS`, when set, must be one. Keep participants off the administration socket. Stop admission before draining; `Handler.Close()` closes the supplied runtime only after a successful drain. |
| Process and credential exposure | Keep bearer tokens, passwords and other operator material out of URLs, shell history, process arguments, SDL, logs and captured outputs. Shell expansion into a curl header still exposes the value in argv. Use the host's approved credential path; do not invent a secret flag, environment loader, or credential service. Treat any credential file and retained output as private. |
| Errors, logs and audit | ADR-116, `base/fault`, `internal/base/logrecord`, and transport boundaries already own classified, value-free operational failures. Keep fixed HTTP error envelopes, `Cache-Control: no-store`, bounded rejection audit and participant-safe projections. MCP stdout carries protocol only; logs go to stderr. Do not print wrapped causes, payloads, tokens or stacks. Log escaping is not automatic secret removal. |
| Persistence | `runtime/store` owns durable records, target/run scope, leases, integrity and maintenance. Reuse its maintenance commands and ownership rules. Keep backups private and do not imply shared SQLite owners or safe automatic replay of uncertain effects. Resolution records do not rewrite the original operation. |
| PostgreSQL and Temporal | `PostgreSQLConfig` validation uses bounded identifiers/timeouts and verified TLS by default; `PGSERVICE` is refused. Passwords are separate host inputs. Temporal `Configuration.Validate` requires bounded names and distinct queues. `Dial` requires verified TLS outside its loopback fixture exception. Do not publish a remote plaintext example or claim host configuration alone grants worker authority. |
| Tool admission and workflow | ADR-106, `implementations/tooling/artifacts.lock.json`, host profiles, `devartifact`, and existing bootstrap helpers own exact tools and installation. Keep `GOENV=off`, `GOWORK=off`, and `GOTOOLCHAIN=local` for native checks. Do not replace locks or install an unverified tool to make a documented command work. |

## Verification ownership and extension seams

Use the [style guide](../explain/reference/documentation-style-guide.md), pinned doc-tools skill, `.vale.ini`, RAES styles, and shared STE checks.
Review technical meaning and rendered accessibility separately from checker success.
Retain protected evidence, accepted ADR text, quotations, notices and pinned identities.
Record page purpose, source revision, commands, observed output and limits in delivery evidence.

Reuse `make -C docs docs-local`, native `public-docs` output/link checks and changed-path `docs-prose`.
Keep external link checks in their existing bounded network lane, including private-address and redirect refusal.
Do not create another link crawler, prose selector, schema validator, error hierarchy, or documentation deployment workflow.

The active Python verification graph and hook stay active until #1804; Go commands are prepared candidates.
Contributor guidance must state both facts without instructing premature hook replacement.
Keep the framing and bounded-reproduction claims checked by `tools/check_project_positioning.py` and its native counterpart.
The Go rewrite changes implementation instructions, not scenario meaning or evidence guarantees.

Documentation execution checks are a material migration dependency:

- `tools/nox_support/config.py::PUBLIC_DOCS_EXAMPLE_TESTS` and `_run_docs` still execute the Python guide and quickstart tests.
- `test_public_guide_examples.py` requires five Python blocks and the existing CLI section split.
- `test_issue_938_landing_page.py` executes the current Python quickstart output.
- `internal/parity/public_guide_test.go::TestPublicGuideGoCheckoutCommands` requires the exact Go checkout heading and build command.

Transfer current usage assertions to the existing native test owners when changing these examples.
Preserve negative cases and output/exit assertions. Do not disable checks or replace them with text-only absence checks.

Keep historical Python behavior and frozen parity evidence intact.
Changing Python test inputs can invalidate corpus source identity; reconcile the test-lane transition explicitly before delivery.
Run only selected local cases. Full, integration, fuzz, mutation and completion suites belong in CI.

The next version pair must not require another documentation framework or duplicated operations guide.
Keep the version pair, artifact origins and source identities together in migration/install guidance; link other pages to that guidance.
Stable reference topic routes and owner-relative symbol anchors already decouple addresses from module paths.
If extraction requires another source root, use a checked local module root and pinned identity at the existing reference input boundary.
Do not accept arbitrary page-supplied paths or fetch an unpinned sibling repository during rendering.
The host base URL belongs in the existing site configuration, not hardcoded into every page.

## Non-goals and remaining evidence

This issue does not change Python implementation, normative specs, schemas, API behavior, persistence, authentication, or backend capabilities.
It does not add a Go server command, wrapper service, Python compatibility layer, store converter, or Temporal migration.
It does not qualify a live deployment, publish artifacts, edit another repository, or execute the cutover/rollback runbook.
Release pair qualification and actual artifact installation remain #1897/#1804 evidence requirements.

At preflight, file-local policy passed through the existing Python tooling environment.
Native policy could not start: the shell provides Go 1.27.4, while both Go modules require 1.27.5.
Use the admitted toolchain before claiming native checks or example execution pass.
The Nox prose wrapper could not acquire its uv cache lock in this sandbox.
The same pinned Vale and STE tools can check this note directly through the existing admission helpers.
No product or workflow implementation changed during this preflight.
