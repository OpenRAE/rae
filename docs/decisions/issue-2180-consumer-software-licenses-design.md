# Consumer software licenses and release evidence

This design supports [issue #2180](https://github.com/OpenRAE/rae/issues/2180) and [ADR-124](adrs/adr-124-consumer-software-licenses.md).
The source reference is `ae34911ea4a721076e3d40dae5df0dcf3fade7a8`.
The design defines acceptance conditions for future releases.

## Consumer boundary

The policy covers repository software and all software supplied to consumers or necessary for use.
It includes installation requirements, optional paths, generated code, copied files, vendored sources and linked libraries.
The two Python 3.14 configurations are base and distributed.
Distributed adds pg8000 and temporalio.

Each supported platform and ABI has a separate resolution.
Evidence covers only the recorded bytes and resolutions.
A later resolution needs a new check.

The Python project declares MIT in `project.license` for repository software.
The Hatch configuration and `hatch_build.py` build hook include LICENSE and THIRD_PARTY_NOTICES.md in both distributions.
The source archive contains both files for offline builds.
Wheel metadata identifies both files under the distribution license directory.
The checker compares their contents with the reviewed originals in both wheels and the source archive.

The consumer reference maps each configuration to components, selected grants, terms, notices and release evidence.
It identifies excluded tools and the evidence for their separation.
The notices preserve copyright lines, license texts, required acknowledgments and modification statements.
Original MIT, Apache-2.0, CC0-1.0 and other listed grants remain intact.

## Data flow and trust boundaries

```text
External suppliers --> B1 --> [Inventory] <-- reviewed inputs -- (Policy store)
           packages, source, build records | component graph
                                           v
Reviewed Git revision --> [Isolated build] --> (Archives and wheelhouse)
                                  |                    |
                          build inventory        exact bytes
                                  v                    v
                            (Evidence) <-- results -- [Offline consumer]
                                |                       |
                                | index and records     | installed graph
                                v                       v
(Policy store) --> rules --> B2 [Trusted admission] <-- B2 -- (Archives)
                                      | approved names and digests
                                      v
                                  B3 [Publisher] --> (Release) --> Consumer
                                                    files and evidence

MCP client --> B4 --> [stdio server] --> validated call --> [Tool registry]
           <-- JSON result or safe error <------------------------+
Worker --> [Remote authority client] --> B5 --> Authority service
       <-- validated response        <-- TLS response ---------+
```

B1 separates external bytes from reviewed inputs.
B2 separates untrusted build results from the trusted verifier.
B3 protects publication credentials and release assets.
B4 separates client input from local tool execution.
B5 protects worker credentials and operation data across the network.

The publisher reads the admitted files and evidence by digest.
Only isolated jobs execute builds and consumer probes.
Admission reads candidate data without importing or executing candidate code.

## Policy and inventory contracts

The repository stores two versioned JSON documents under `implementations/tooling/`.
They are internal policy inputs.
The trusted verifier uses reviewed rules independent of candidate assertions.

| Document | Required fields |
| --- | --- |
| `license-policy.json` | Schema version, list version 16, source URI, snapshot SHA-256, exact listed identifiers, reviewed SPDX mappings, prohibited families, pinned authorized exceptions |
| `license-inventory.json` | Schema version, policy digest, target profiles, roots, components, dependency edges, file ownership, evidence references |
| Component | Stable ID, name, version or revision, origin, SHA-256, kind, scope, paths, original expression, selected grant, rationale, obligations, notice digests |
| Edge | Parent ID, child ID, relationship, marker, extra, profile, evidence digest |
| Evidence reference | Source location, relative member path, SHA-256, evidence type |
| Release license report | Schema version, Git SHA, tag, role, artifact SHA-256, profile, policy digest, inventory digest, decisions, notice checks, installation result, verdict |

Typed readers reject duplicate keys, unexpected fields, invalid types, unsupported versions, duplicate identities and dangling references.
The exact snapshot digest protects the list against silent changes.
The checker compares the normalized set with the pinned snapshot.
A change to the list requires review.
A license label alone cannot establish a grant.

The inventory associates each file with its origin and applicable license text.
It reconciles source headers, distribution metadata, license files, upstream notices and build records.
Conflicts require resolution against authoritative terms.
The checker walks all reachable edges per target with a visited set.
Consumer reachability takes precedence over tool classification.
The observed and reviewed sets of files, components and active edges must match in both directions.

The release report binds generated output hashes separately to avoid self-reference.

A repository-only SPDX expression parser preserves grouping and operator precedence.
Each OR records an explicit choice of one supported branch.
Each AND requires every branch and the union of their obligations.
A WITH expression requires approval of the exact combination under the pinned list.
The evaluator rejects missing, unknown, ambiguous or unlisted effective grants.
It rejects LGPL, GPL, AGPL, MPL and other copyleft requirements on any consumer path, subject only to the pinned software exception below.

No exception flag bypasses these checks.
An unresolved input blocks acceptance until evidence resolves it or a compliant replacement passes.

### Authorized option-ext exception

The user authorized `native:temporalio:option-ext`, named `option-ext`, version `0.2.0`, under MPL-2.0 inside `temporalio==1.38.0`.
The authorization reference is `issue-2180-user-authorized-mpl-2.0-option-ext`.
The closed `authorized_exceptions` array accepts only the two exact contracts described here.
It permits only `distributed`; reaching this component from `base` always fails.
No general waiver can authorize other components or grants.

The inventory records the upstream crate SHA-256, `unmodified: true`, source URL and notice evidence digest.
The expected SHA-256 is `04744f49eae99ab78e0d5c0b603ab218f515ea8cfe5a456d7629ad883a3b6e7d`.
The evaluator compares that digest with `pkg:cargo/option-ext@0.2.0` in the preserved supplier SBOM and its native build record.
The parent identity, version and native input relationship must also match.
Missing or changed digests produce `license-exception-drift`; absent or false modification evidence produces `license-exception-modified`.

The digest check verifies recorded supplier evidence; it does not independently reconstruct the compiled source.
The original blocked supplier review remains unchanged as captured evidence.
Only this explicit authorization resolves its option-ext finding.

The notice snapshot contains Simon Ochsenreither's copyright, the full MPL-2.0 text and source availability information.

The snapshot uses the unchanged license text from the host's `/usr/share/common-licenses/MPL-2.0`.
The source locations are [the upstream repository](https://github.com/soc/option-ext) and [the exact crate release](https://crates.io/crates/option-ext/0.2.0).
The evaluator pins the notice snapshot digest and requires its complete bytes in `THIRD_PARTY_NOTICES.md`.
Both the wheel and source distribution retain this file through the existing packaging contract.
Missing notice text or source links produces `license-exception-notice`.

### Authorized certificate-data exception

The user also authorized `native:temporalio:webpki-root-certs`, named `webpki-root-certs`, version `1.0.12`, under `CDLA-Permissive-2.0`.
Authorization: `issue-2180-user-authorized-cdla-permissive-2.0-webpki-root-certs`.
This entry permits only unmodified, non-code certificate data inside `temporalio==1.38.0` in `distributed`.
Its presence in `base` fails acceptance.
It does not add CDLA-Permissive-2.0 to the general software license list.

The policy pins SHA-256 `293198dcebfb821155b5092ab94b5a82ff180eddd7241df3bd6e66a4ffd1a585`.
The evaluator compares this value, version and license with the supplier SBOM and native build records for each target.
It requires `unmodified: true` and rejects code paths or native inputs in this data entry.
These checks bind recorded supplier evidence; they do not independently hash upstream archives or reproduce supplier builds.

The [notice snapshot](../../implementations/tooling/licenses/notices/webpki-root-certs/NOTICE) retains the source URLs, attribution and full [CDLA-Permissive-2.0 text](https://cdla.dev/permissive-2-0/).
The evaluator pins its digest and requires its complete bytes in the shipped `THIRD_PARTY_NOTICES.md`.
Missing notices or changes to the identity, digest, license or unmodified status stop acceptance.

### Native and copied material

Each binary digest links to the build manifest, embedded sources, static libraries, dynamic requirements and their notices.
Archive inspection and binary dependency records supplement supplier evidence.
Missing provenance for static content blocks acceptance.

The inventory includes z3-solver, cryptography, blake3, pydantic-core, rpds-py, temporalio, PyYAML and protobuf.
The governed MIT solver pin remains `z3-solver==4.16.0.0`.
Build records populate `native_inputs` from the actual graph.
An empty placeholder fails reconciliation when native components exist.

### Tools and data

The Python project moves dev and docs to PEP 735 dependency groups.
`.readthedocs.yaml`, CI and `development-profiles.json` select repository groups for those environments.
The closure generator separates group roots from published extras.
Tool inventory includes both groups, build backends, test tools, `implementations/tooling/python`, release-please and every artifact lock entry.
Each tool record identifies its grant, execution environment, output paths and possible contributions to shipped files.
Generated templates, linked code and copied resources enter consumer review.

The LGPL-3.0-only sonar-scanner-cli runs separately in CI.
Its reports stay outside the build inputs, archives and installed environments.

File comparisons and build provenance support the finding that no LGPL obligations reach consumers.

Each non-code record identifies the exact bytes, source, terms, attribution, distribution status and permitted use.
This covers contracts, ATT&CK, ATLAS, NIST, W3C, SVG files and documentation assets.
Executable content remains subject to software checks.
The artifact lock assigns `restricted` to the upstream FIPA PDF.
The PDF stays outside both distributions.
`contracts/concept-authority/fipa-communicative-acts-source-v1.json` retains the 22 identifiers as separately attributed interoperability data.

The MIT software grant excludes these names.
The packaged file and notices preserve the FIPA copyright notice verbatim.
A changed identifier set or attribution requires renewed review.

## Module interfaces

These interfaces define dependency direction under ADR-117.
Repository tools depend on shared helpers.
Runtime packages have no dependency on repository tools.

| Owner | Public interface and responsibility |
| --- | --- |
| `tools.license_inventory` | `read_inventory` validates records. `inspect_artifacts` maps bounded archive contents and provenance to typed components. |
| `tools.license_runtime` | `reviewed_runtime_closure` resolves reviewed consumer graphs. `bind_runtime_roots` retains direct edges. `runtime_graph_failures` compares exact versions and edges. |
| `tools.consumer_verification` | `run_consumer_probes` checks installed commands and resources offline. `passing_result` records successful probes. `validate_result` checks subject, configuration and installation identities. |
| `tools.license_policy` | `evaluate_licenses` accepts the policy, graph and observed files. It returns decisions and structured failures. |
| `tools.check_tooling_artifact_policy` | The existing command reports policy failures and exits unsuccessfully on any failure. |
| `tools.tooling_artifact_policy_python_profiles` | `profile_semantic_failures` and `closure_projection_failures` check group membership and projection drift. |
| `tools.generate_python_closures` | The existing command generates target projections through the shared Python closure helpers. |
| `tools.release_evidence_sbom` | `wheel_metadata`, `observed_installation` and `reconcile_runtime_closure` compare requirements, locks and installed packages. |
| `tools.release_evidence_documents` | `render_runtime_sbom`, `render_build_inventory` and `render_license_report` serialize records by subject and configuration. |
| `tools.release_evidence` | `release_identity` and `generate` bind records to the resolved release. |
| `tools.release_evidence_admission` | `build_evidence_index`, `read_evidence_index` and `verify_admission` bind files and repeat policy evaluation. |
| `tools.release_evidence_publication` | `admitted_publication_subjects` and `render_publication_outputs` expose only two names and two SHA-256 values. |
| `raes_mcp.server` | `main` keeps the raes-mcp command. `create_server` registers the existing tools. |
| `raes_mcp.stdio` | `StdioServer.tool` registers callables. `run` owns framing, dispatch and response encoding. |
| `raes_runtime.operation_remote_authority` | `RemoteOperationAuthority` preserves operation methods and close behavior. Its transport accepts a request and returns status and bounded bytes. |

The structural checks cover public imports and package layers.
The runtime graph helper reuses the existing internal closure walkers.
The consumer probe helper uses the shared admission digest function.

Dependency checks reject mcp, httpx and certifi in either consumer graph.
They also reject published dev or docs extras.
Each of the seven tool modules retains its public `register` function.
The server passes the same registry to each function.

The standard library transport uses `http.client` and `ssl.create_default_context()`.
It retains the existing endpoint restrictions, explicit loopback exception, timeouts and two-connection limit.
It verifies host names with system trust roots.
It rejects redirects and closes connections on failure.
It preserves the authority request format and existing failure mapping.

### MCP sequence

```text
Client              StdioServer                  Registered tool
  | initialize          |                               |
  |<-- version, capabilities, server identity            |
  | notifications/initialized -->                       |
  | tools/list -------->|                               |
  |<-- names, descriptions and schemas                  |
  | tools/call -------->|-- validated arguments ------->|
  |<-- matching ID and result or safe error ------------|
```

The server negotiates a supported MCP revision and advertises only implemented capabilities.
It supports ping and the tools interface.
Each UTF-8 line carries one JSON-RPC 2.0 message.
Notifications receive no reply.
The server rejects premature calls, malformed frames, invalid parameters and unknown methods with standard protocol errors.
Pydantic derives schemas and validates arguments against the registered signatures.

Tool failures return safe tool results with `isError`.
The server preserves text and structured results.
Only protocol messages use stdout.
Shared ADR-116 errors and `raes_contracts.operational_logging.get_logger` keep supplied values and exception text out of diagnostics.

## Release sequence and verification

CI and release admission apply the same policy.
Manual and automatic releases use the resolved tag commit as the expected source SHA.
The checkout, producer attestations, index and reports must match that SHA.
The dispatch ref cannot substitute for it.

The isolated builder produces one wheel, one source distribution and one test wheel from that source distribution.
Each wheel has separate clean installations for `extras=()` and `extras=("distributed",)`.
Offline builds and installs use only verified local inputs with network access disabled.
Consumer probes run outside the checkout.

They check imports, CLI startup, MCP calls, packaged contracts and distributed driver availability.
The checker compares observed installations with active metadata edges and the reviewed lock.
It also compares source metadata and payloads with the derived wheel.

The source distribution remains the subject of its runtime inventory.
The derived wheel supplies its metadata and installation evidence.
Every record uses the same role, filename, size, digest and source relationship as the index.
Only `test_subjects` contains the derived wheel identity in the index.
Admission checks its parent against the source filename and digest.

The verifier checks all four results.
A pass flag alone has no authority.
The build inventory has two published subjects and one test subject.
The verifier compares each set with its own index entries.
A test digest cannot authorize a published file.

The release retains the full inventory, notices, policy snapshot, decisions, results, index and attestations as digest-bound evidence.
JSON evidence includes the notice text and its digest.
Readback confirms the retained bytes.
A conflicting asset stops publication without replacement.

## Protection and verification

| Boundary and threat | Control | Verification |
| --- | --- | --- |
| B1 hidden copyleft | Recursive grant and native review | Direct, transitive and nested native LGPL cases fail. Unknown grants fail. |
| B1 invalid choice | Explicit branches and complete obligations | A valid OR passes. An AND with a prohibited leaf fails. |
| B1 incomplete graph | Exact profile and file comparison | Graph properties cover cycles, reordered edges and a missing distributed dependency. |
| B1 tool leakage or lost attribution | Provenance and notice comparison | A copied scanner file, missing notice, changed FIPA text or packaged PDF fails. |
| B2 resource exhaustion or path escape | Shared bounded reads, `TreeLimits`, `tree_path` and aggregate expansion limits | Oversize indexes, deep JSON, links, duplicate paths and traversal fail. |
| B2 forged evidence | Trusted policy replay and producer checks | A forged pass, substituted SHA, missing native input or changed derived digest fails. |
| B3 artifact substitution | Exact subject set and digest readback | Extra outputs, changed bytes and attempts to publish the test wheel fail. |
| B4 protocol drift or disclosure | Bounded frames, typed dispatch and safe errors | Protocol transcripts compare all schemas and results. Secret markers stay absent from errors and logs. |
| B5 credential loss or stalled requests | Verified TLS, response limits and deadlines | Invalid certificates, redirects, excess bytes and timeouts fail without credential disclosure. |

The shared index reader replaces unrestricted parsing in `_load_index`.
It applies byte, depth and item limits before admission consumes fields.
The tools reuse `tooling_artifact_policy_common`, `verified_tree_archive`, `bounded_tool_process` and shared digest and JSON helpers.
Failures identify the rule, subject and component through safe identifiers.
Missing evidence stops admission.

Supplier records can omit embedded code.
Independent source comparisons reduce this risk.
Unexplained differences block release.
System trust roots and future dependency resolutions can differ across hosts.
The evidence identifies the tested environment and cannot certify later installations.

## Resolved Release association

The signing job retains standard build provenance and adds a resolved release association attestation.
The association binds the resolved tag SHA, producer workflow revision, run, attempt, repository, and tag.
The certificate identifies the signing workflow context; it can differ from the resolved tag revision during manual dispatch.
Admission requests the association predicate type from the maintained verifier and checks every identity field against trusted workflow inputs.
The existing pinned attestation action supports custom predicates.
See [its input contract](https://github.com/actions/attest-build-provenance/blob/4d101475d8b20a2381f78447822ac1eab6504dd8/action.yml).
