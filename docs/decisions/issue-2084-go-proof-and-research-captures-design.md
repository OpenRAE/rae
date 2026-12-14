# Go proof tools and research captures

RAES checks authored environments and keeps evidence of what a run showed.
[#2084](https://github.com/OpenRAE/rae/issues/2084) brings proof replay, installation checks, and capture handling into the Go tooling layer.
The [acceptance proof](https://github.com/OpenRAE/rae/issues/2084#issuecomment-7569250520) requires live replay and a comparison with Python.
[ADR-106](adrs/adr-106-developer-package-and-artifact-management.md) governs tool admission.
[ADR-124](adrs/adr-124-go-architecture-model.md) governs the design check.

## Ownership and entry points

The commands below are private to the development tooling.
They add no product API or dependency on the runtime repository.

| Owner | Entry point and purpose |
| --- | --- |
| `tooling/go/cmd/prooftool` | `isabelle acquire`, `isabelle describe-tree`, `isabelle preflight`, `isabelle verify`, `mcrl2 acquire`, `mcrl2 check-installation`, `mcrl2 compare`, and `proof check` |
| `tooling/go/install` | Targeted Go test harnesses run the two qualification lanes with real installer processes and private fault injection. |
| `tooling/go/cmd/researchcapture` | `record FAMILY`, `verify FAMILY`, `replay FAMILY`, and `publish FAMILY` read the evidence index and act on its records. |

The proof command has only a `main` package surface.
The [research instrument integration](issue-1800-research-instruments-design.md) moves the capture owner into tooling `internal/researchcapture`.
The capture command delegates to its `Run` entry point. Governance reuses `Inspect` for the admitted release inventory.
Take the checkout root explicitly. Resolve source and evidence paths under that root.

Proof admission uses the Go `governance.Bind`, `acquire.File`, `archive.Describe`, and `install.Tree` and `RequireTree` from [#2080](issue-2080-development-artifact-admission-design.md).
The capture command uses `base/canonjson` for hashes and `base/ingress` for bounded JSON.
Use the shared `base/fault` categories for command refusals and operational failures.
Use the standard library for Git processes, rooted file access, and digests.

Keep the same artifact lock, profiles, and private cache identity.

The current tooling module pin predates the concept and profile packages.
Pin the product module to `v0.0.0-20261107025834-4554a4e2554b`, which provides both without extra module dependencies.
Use the normal module checksum checks. The rev9 taxonomy and theorem profile bytes at that revision match the checkout inputs.

[#1798](https://github.com/OpenRAE/rae/issues/1798) owns model exports, runtime mapping, the machine lane, and witness checks and retention.
It calls `mcrl2 compare` with two AUT files, a comparison mode, and an optional formula request.
The command reports `equivalent` and nullable `formula` fields on success. The formula field encodes candidate bytes as base64.

Admit the installed checker immediately before comparison so the caller cannot supply a tool tree.
Keep the verified tool path inside the process. The CLI keeps the runtime free of tooling imports.

[#1800](https://github.com/OpenRAE/rae/issues/1800) owns the formal and coverage instruments and their scientific checks.
The capture tools own the index, pins, and replay selection.
The instrument owns the execution and checks of each replay case.
The [repository split](issue-1891-runtime-repository-boundary.md) keeps the proof, capture authority, and shared tooling in `rae`.

## Proof checks and replay

Check the existing proof manifest as input. Preserve its shape, exact inventory, and verdicts.
Check its authorities, source paths, assumptions, claims, theorem inventory, session, toolchain, and prior replay statement.
Check the fixed rev9 taxonomy and theorem profile with `concept.Load` and `profile.Load`.
Compare the named checkout file bytes with the matching documents from those readers.
Use `CheckBehavioralClaim` with taxonomy revision `rev9` and the manifest’s exact profile revision.

Use a bounded, strict JSON reader. The manifest limit is 2 MiB.

Check the fixed `ROOT`, theory, `Main` import, and the forbidden proof features.
Pin the reviewed `ROOT` and theory bytes in the Go checker before replay.

Keep the positive, supporting, and negative theorem checks.
Before cutover, check the exact ordered Python source paths and readability in the candidate checkout for parity.
Treat the recorded Python replay command as data.

After cutover, check those legacy paths in the last approved pre-cutover revision.
#1804 must pin that revision in the Go release configuration.
Check the archived manifest against the live manifest bytes.
Use local Git objects from the approved `rae` checkout. Refuse missing history and require the Go source checks as well.
Only the release configuration can enable this mode.

Acquire accepts `--local-input` and Isabelle also accepts `--locator-ref`.
Preserve the exact preflight keys, prerequisite order, and missing capability status.
Isabelle verify emits the reference result fields and digest after a successful build.

Use the proof check for manifest validation before the hosted replay.
Use a separate output file for new proof provenance.

The Go run emits a new proof record beside the hosted result.
It names the unchanged proof manifest, `ROOT`, theory, and other bound inputs by repository, commit, path, and SHA-256.
Bind the binary hash and the actual Go inputs used to select, install, check, and run it.

Build from fixed, read-only inputs on the hosted lane.
Resolve the selected dependency list with the admitted Go toolchain and the same environment as the build.
Record the selected source, embed, and lock bytes.

Use repository, commit, and repository-relative path for the checkout and the pinned RAE product module.
Keep the product module's full Git revision with its pinned Go version.
Require that version in the verified module list before recording the Git identity.
Use module path, version, checksum, and module-relative path for third-party inputs.
The module checksum binds those paths to their locked carrier. It does not assert an upstream VCS identity.

The build job verifies the source closure, then binds the inventory and toolchain to the binary hash.
A changed, missing, or extra source in that closure fails the build record check.
The replay job validates the handoff record and its live proof inputs before it runs the exact binary.
The historical manifest has path bindings for its sources. The Go record adds byte bindings for the new run.

Use `prooftool proof inputs` to record the Go entry point and selected build inputs.
Check the executable's embedded build settings against the approved configuration.
Verify checkout inputs against the recorded Git tree.
Rebuild with the locked compiler and configuration and require the same binary digest.

Enumerate the `GoFiles`, `CgoFiles`, `CFiles`, `HFiles`, `SFiles`, `SysoFiles`, and `EmbedFiles` selected by `go list -deps -json`.
Include any other selected nonempty compiler input class, or refuse a class the inventory cannot represent.
Bind the admitted Go archive identity and Go version for standard library inputs.

Verify each other module with its locked checksum before hashing its selected files.
Include the tooling module lock files, the reviewed lock and profile inputs, and the proof bindings in the final evidence.
Pin the historical manifest's tool source paths, including the tooling schemas.
Use deterministic path order and reject duplicate source keys.

Pass the full verified revision, inventory digest, proof binary digest, and qualification binary digest as build job outputs.
Compare those values to the received revision and files in the proof job before use.
Pass the approved inventory digest to `proof check --build-record-sha256`.
The command refuses a missing or changed inventory before replay.
The proof job receives executables and the verified record. Source closure resolution stays on the build host.

Build a separate instrumented executable for hosted tool qualification.
Check that this executable cannot issue a build record for the admitted proof configuration.
Keep the admitted proof binary and its replay record for proof evidence.
Collect native Go counters from the instrumented tools and from the hosted capture and qualification tests.
Merge those counters with the full tooling test group and retain its statement inventory and 90 percent floor.

Isabelle uses `2025-2` and profile `proof-linux-x86_64`.
mCRL2 uses `202607.0` and profile `model-check-linux-x86_64`.
Acquire, require, and proof replay require Linux x86_64. Match the complete raw and installed tree identity.
Tree description and prerequisite reports preserve their reference host behavior.
Require a single archive and the expected executable path and mode.

mCRL2 requires the Debian tree and `usr/bin/ltscompare`.
Isabelle requires its tar tree and `Isabelle2025-2/bin/isabelle`.

Accept only an explicit local carrier or the selected lock locator during acquire.
A tree description checks the locked raw archive and admits its members before it computes the tree descriptor.
Require and proof replay reverify the installed tree offline.

Keep the Isabelle legacy cache as a raw carrier only, with the #2080 migration checks.

Run the proof only through fixed `/usr/bin/bwrap` after the platform, fonts, and locale checks pass.
Keep network, PID, IPC, and UTS isolation, a clear environment, and closed input.
Mount only the fixed host runtime paths and admit the tool and session read-only.

Stage only the checked `ROOT` and theory bytes in the private session directory.
Give the child private home, prover state, and temporary space.

Use the fixed host `/usr/bin/prlimit` to apply the limits before sandbox startup.
Disable core dumps. Limit CPU time to 600 seconds and file descriptors to 256.
Reap the process group on every exit.
Limit the build to two threads, a 300-second Isabelle timeout, and 600 seconds of host wall time.

Apply the address and heap limits per process or runtime as in the proof manifest.
Keep the 32 GiB address-space cap, 4 GiB file cap, 2 GiB Java and ML heaps, and 64 KiB output read bound.
Require successful exit and the completed `Participant_Opacity` session.
Refuse on a missing or failed sandbox, bad output, timeout, or unfinished session.

### Offline model comparison

The comparison command owns a small, read-only AUT validator for its native process boundary.
It consumes no graph or runtime types and never renders AUT.
Validate ASCII, exact header and edge grammar, declared edge count, initial state, and endpoints before tool lookup.
Limit each input to 65,536 bytes and 512 states. Reject duplicate edges by their numeric endpoint and label values.
Accept the fixed visible labels of `_participant_crossing_profile.py` and `internal` only.

Match Python's ASCII line boundaries: CR, LF, CRLF, VT, FF, FS, GS, and RS.
A final boundary ends the last line without adding an empty record.
Open each input once through a nonblocking descriptor without links.
Check regular-file mode and read at most 65,537 bytes. Stage only validated bytes under the fixed private input names.

Use the reference allowlist for host runtime mounts and run the fixed `ltscompare` command in Bubblewrap.
Keep input and tool mounts read-only and give the checker a private output directory.
Require network, PID, IPC, and UTS isolation and a cleared environment.

Limit wall time to 45 seconds, CPU time to 30 seconds, address space to 2 GiB, and output files to 1 MiB.
Disable core dumps, limit open files to 64, and reap the process group.
Close standard input. Set the fixed outer environment used by the bounded tool runner.
Capture stdout and stderr separately in private regular files. Refuse either file at the 1 MiB limit.

Permit `bisim`, `weak-bisim`, `branching-bisim`, or `dpbranching-bisim`. Only `bisim` and `branching-bisim` accept the formula request.
Fix `--tau=internal` and both input formats to `aut`.
Require the exact `true\n` or `false\n` output after a successful exit.

Only a false decision with a formula request permits `witness.mcf` as the sole output entry.
Require an ordinary file without links and at most 65,536 bytes. Return candidate bytes for the caller's separate witness checks.
Unexpected files, absent required output, refusal, and timeout return no decision.
The model-check lane compares Python and Go on a positive and a negative fixture.

## Capture and replay contract

The two families retain their existing index names, manifest rules, and storage paths.
Discover numbered manifests and sharded capture manifests from the family index.
Validate the fixed history pin, unique paths and revisions, capture locations, and one retention receipt per capture.

Check each receipt against the exact manifest bytes.
Check document, protocol, corpus, and artifact paths and hashes before using their contents.

Check baseline joins and bundle pins against the family instrument.

Keep the 2 MiB document and source limits, 512 KiB history limit, and 4 KiB receipt limit.
Keep the 10,000 source file and 128 MiB source limits.

Record takes an admitted template and optional `--snapshot` and `--analysis` as a pair.
Repeatable `--artifact ID=PATH` values apply to unique template artifact IDs and require the fresh pair.
A wrapper of old evidence retains its original source identity and exact document bytes.
Formal semantic validation captures require the corpus path and its digest.

For a Python-profile fresh pair, copy the snapshot bytes and replace the matching analysis path with `@snapshot`.
Go producers write `@snapshot` from the start. Preserve their exact snapshot and analysis bytes.

Require a run record from the approved producer for the fresh Go pair.
The producer measures the input and source pins at collection and binds the output hashes to that run.
Verify the record against the paired documents, artifact bytes, and source inventory.
Reproduce the results in CI before admitting the Go capture as current.

The recorder has no option to refresh a source digest.
Apply the run record requirement only to the Go profile.
Recording a Python-profile capture preserves the reference behavior and byte encoding.

Ordinary replay selects the latest recorded cases and reports their recorded and replay source.
Go publication requires a matching live digest and a passing source-bound replay.
A replay report with validation findings can be retained for diagnosis.
Require an empty findings list before writing a numbered Go publication receipt.
Require a passing validation result for each case, alongside its scientific verdict.

Read capture timestamps with the Python reference's ISO date and time forms and microsecond precision.
Require a UTC offset with a magnitude less than 24 hours and refuse future times.

### Commit and recovery rules

Hash the compact, sorted ASCII JSON of the manifest with only `revision`, `snapshot_path`, and `analysis_path` removed.
Use `capture-` plus that SHA-256 for the directory and retention ID.
Use the reference JSON encoding for manifests and receipts, including their final line feed.

Take a bounded native `flock` under the private checkout cache.
Use the installer’s staged directory and durable publication pattern.
Use rooted reads and writes. Stage in the ignored private checkout cache on the same filesystem as the family directory.
Refuse a cross-filesystem target before publication.
When a namespace directory is new, sync its parent after creation.

Write and sync the snapshot, analysis, manifest, and Go run record if present. Then sync the stage directory.
Check that the target identity is absent while holding the family lock.
Publish the complete directory in one rename and sync the source and destination parents.
An existing nonempty directory cannot be replaced by the rename.

Stage and sync the receipt in the same private cache. Link it to the final name exclusively and sync the parent.

Verify, replay, and publish fail on an incomplete capture directory or missing receipt.
After interruption, only `record` can finish a missing receipt for a complete target.
Derive its identity and expected bytes from the admitted template and supplied inputs.
Validate the rest of the index and match every file at that target to the expected bytes.

An empty sibling directory without a manifest or receipt does not block recording.
Refuse partial target directories, extra files, changed receipts, and any second target with missing retention.
Use reachable Git history to require previously committed capture receipts and their captures.

A crash before the rename can leave a private stage that the index does not select.
An identical retry after the rename finishes the receipt and returns the same path.

Use one lock file per family, opened without following links and checked for private ownership and regular-file mode.
Use a 30-second bounded lock wait with cancellation and release the lock on every exit path.
Derive output paths from the fixed family directory and recomputed identity.
Validate complete captures and locate incomplete directories while holding the same lock.

### Go observation record

Use a `go-reference-source/v1` source state for a new Go observation.
It retains the base commit, checkout state, and implementation digest.
Add `source_repository` and a `sources` list of project source identities.
Keep the existing closed shape for Python source states.
Normalize only the marked release version in `implementations/go/internal/base/release/release.go`.

The approved build step records the producer's actual source closure and research inputs before execution.
Use the proof lane's offline build and input checks for each producer.
Check the pins again after execution.
Include module files and locks, embedded data, and the fixed input set of the instrument.

Write a version 1 source inventory with `producer_sha256`, `source_state_sha256`, `project_files`, and `module_sources`.
The source state digest covers the canonical JSON of the complete snapshot source state.
Sort project files by path and record `path` and raw `sha256` for each.
Sort module files by `module`, `version`, `checksum`, and `path` and include `sha256` for each.

Hash canonical JSON of the two lists of tuples for the implementation digest.
Use repository, path, and normalized content digest for project tuples.
Use module, version, checksum, path, and content digest for module tuples.

The implementation digest omits project commits. The observation record binds the exact commits and source byte hashes separately.
Only the content digest for the marked version file uses normalized bytes.
Pass the inventory digest from the approved build step separately from the producer's observation.
Reject duplicate rows and require the approved project files to match all snapshot source rows.

Resolve source commits from supplied, read-only checkouts of approved repositories.
Read external files from the explicitly supplied offline module cache.
Check their byte pins and require the module checksums in an approved project `go.sum`.
Check each cached module against its full Go directory checksum before using its selected files.
Records cannot choose where to fetch sources.

For a modified checkout, keep the exact source bytes for replay and verify them against each row.
For a clean checkout, resolve each byte at its recorded repository and commit.
Use the source commit as the base of collection. Capture file commits may follow it.
Keep Python release normalization and source selection for the historical profiles.

The Go-only manifest field `observation_run` pins the SHA-256 of `observation-run.json` beside the manifest.
Supply the run record with `record --observation-run PATH`. The recorder copies its exact bytes to that fixed name.
The Go-only manifest field `source_inventory` pins `source-inventory.json` beside the manifest.
Supply the inventory with `--source-inventory PATH` and its approved digest with `--source-inventory-sha256 SHA`.

The run record gives a version, family, producer identity, collection time, and `source_inventory_sha256`.
It also pins the input bundle and exact snapshot, analysis, and produced artifact bytes.
The run record carries the findings and measured cases that replay must reproduce.

The recorder requires the Go analysis to use `@snapshot` for its snapshot reference.
The producer record, manifest, and replay pin the same unmodified documents.
Preserve the repository-relative paths of referenced artifacts and modified-source bytes.
Export those files with the capture and the source inventory.
Check their pins before recording, replay, and candidate export.
Keep older manifests on their existing closed field sets.

Only an approved CI entry point runs the producer and emits this file for current evidence.
Accept the trusted run through its CI revision and artifact identity when promoting it at cutover.
A record supplied only by the caller is insufficient for promotion.
During source-bound replay, run the approved family instrument again for the pinned case inputs.

The workflow binds one local executable to each family and checks its recorded hash before launch.
The capture record cannot select an executable or supply command arguments.
Stage only pinned evidence and source files in read-only roots.
Use pinned Git bytes for clean historical sources and retained raw bytes for modified sources.
Keep Git metadata and unrelated checkout files outside replay.

| Replay interface | Fields and behavior |
| --- | --- |
| Request | One JSON object on standard input. Fields are `version` (1), `family`, `mode` (`recorded` or `source-bound`), `bundle_root`, `manifest_path`, and `source_roots` (repository ID to approved local root). |
| Response | One JSON object on standard output. Fields are `version` (1), `findings` (ordered rule, path, and message records), and `cases` (records keyed by case ID with verdict, validation status, measures, and claim scope). |
| Failure | Refuse an unavailable instrument, a nonzero process exit, invalid or excess output, duplicate or missing case IDs, changed findings, or changed case results. |

Accept one strict JSON object in each direction and cap each at 2 MiB.
Use a fixed 600-second wall limit in the replay driver. Bound diagnostics to 64 KiB.
Limit CPU time, address space, process count, open files, and file size.
Keep the replay filesystem read-only, including the empty temporary directory.

Apply the instrument's tighter case limits and stop the process group on error or timeout.
Pass the family fixture responders through the same driver in tests.
Use the bounded response only after all checks pass.

For ordinary replay, use the admitted case selection rules and run the live family checks on those cases.
For historical Python captures, keep the old source rule and recorded command fields.
The Go instruments reproduce the recorded case intent through their own fixed entry points.

### Numbered publication

Publish revalidates the index, receipt pins, and the selected bundle.
Only an attached, clean `dev` checkout may publish.
Use the fixed host Git client and checkout root. Clear inherited Git checkout overrides.

Default publication to the existing `python-reference-source/v2` behavior until #1804.
Select the Go profile only with the explicit `--source-profile go-reference-source/v1` option.
The Python profile uses the existing live digest and verdict rules.
The Go profile also requires source inventory, observation lineage, and approved replay evidence.

Select the newest eligible observation by offset-aware time after matching its source profile and live digest.
Only a content-addressed capture can receive a new receipt.
Refuse future dates or ambiguous ties. Prefer an exact capture wrapper over an equivalent numbered record.

Under the family lock, recheck branch, cleanliness, and the chosen manifest pin before allocation.
Check existing receipt names and pins. Return a matching receipt if it exists.

Otherwise allocate one above the highest major number in numbered manifests and receipts.
Write the complete new receipt through the same exclusive link step.
Numbered publication writes only a receipt that pins the capture manifest. It performs no Git push.

## Trust boundaries

```mermaid
flowchart LR
    Lock[Reviewed lock and profiles] --> Admit[Go tool admission]
    Carrier[Local file or reviewed locator] --> Admit
    Admit --> Store[(Verified private tool tree)]
    Store --> Sandbox[Offline proof sandbox]
    Proof[Fixed theory and proof inputs] --> Sandbox
    Sandbox --> Result[Bounded proof result and source record]
    Candidate[Prepared observation and source inventory] --> Capture[Go capture verifier and recorder]
    Git[Checkout, index and retained history] --> Capture
    Capture --> Replay[Family instrument replay]
    Replay --> Capture
    Capture --> Receipt[(Capture and retention receipt)]
    Receipt --> Publish[Clean dev publication]
    Git --> Publish
    Publish --> Numbered[(Numbered receipt)]
```

| Risk | Control and proof |
| --- | --- |
| Tool or source substitution | Check the exact lock, tree, and source closure. Change each pin in a fixture and expect refusal. |
| Host access from the prover | Limit mounts, state, time, and output. Deny network access. Run hosted egress and sandbox refusal cases. |
| File escape, substitution, or partial write | Use root-scoped, bounded regular file reads and exclusive writes. Test path escapes, links, special files, and interrupted writes. |
| Reuse of a past claim with new source | Match bytes, provenance, baseline, and replay. Test a digest edit with unchanged observations and refuse it. |
| Loss or rewrite of history | Compare protected paths to the base and test duplicate revisions, changed receipt pins, and clean branch rules. |

A private build host and its reviewed OS tools are part of the trust base.
Captured proof or research results provide evidence for the recorded scope.
They do not grant trust to the host or cover a new scientific claim.

## Coexistence and verification

Add a Go workflow beside the existing Python workflows.
Use the reviewed hosted runners and existing CI artifact channel.
Use isolated temporary Git checkouts for writes.

Build the proof command and test binaries in the canonical Go proof build job on Ubuntu 24.04.
Install the admitted Go kit under `public-ubuntu-24.04-x86_64` with the existing bootstrap commands.
Use `GOTOOLCHAIN=local`, `GOFLAGS=-mod=readonly`, `GOWORK=off`, and `CGO_ENABLED=0` for the portable Linux amd64 binaries.
After module checksum verification, disable module network lookup for inventory and builds.

Carry the binaries and source record in one dedicated artifact for the same verified ref and workflow run.
Use the fixed Ubuntu 22.04 proof host to rehash those files, admit the local Isabelle archive, and replay offline.
Run the Go proof and qualification in a separate required job.
Read the Python qualification report from the same workflow run for comparison.
The proof job checks that both implementations report the same qualification cases and proof closure pins.

The Python index scans all capture directories. Its readers reject the Go source profile.
Keep Go candidates in the existing hosted CI artifact channel until #1804.
Use a candidate checkout with the production relative paths so replay and import preserve the pins.

The producer job calls `.github/actions/research-capture` in its isolated checkout.
Pass the verified revision, built Go capture tool, approved instrument and digest, and prepared observation paths.
The action calls `researchcapture candidate` to record and replay the exact new capture against the live sources.
Keep the capture files, retention receipt, and pinned family files at their repository-relative paths in the artifact.
Use a new private export directory and write its inventory after all files pass their pin checks.

Retain a candidate file inventory with each hosted artifact. It lists paths, lengths, and hashes.
Prepare and replay the capture in private staging before exporting it.
Publish the export directory atomically. Use `record` when retaining a capture in the checkout.

Record its workflow run, source revision, artifact identity, and inventory digest in the cutover evidence.
Use only the reviewed RAE workflow run on the cutover candidate ref approved for rehearsal.
Run collection and promotion in the same rehearsal while the artifact is available.
If the artifact expires, collect and replay a new observation.

At cutover, fetch that exact artifact through the established CI channel.
Check its inventory, replay it again in the Go candidate checkout, and admit the files through the same capture namespace.

Keep the existing `dev` receipt rule even when the candidate was built on `go-cutover`.

Use both qualification harnesses as the reference for case IDs, limits, pass order, and failures.
Cover cold and warm runs, crash checkpoints, lock exclusion, time limits, hostile lock files, storage failures, and retry.
Inject a partial write and storage error after opening a private staged file.
Check that the failed write leaves no stage or installed target and that retry installs the pinned bytes.

The proof-input lane also checks archive corruption, hostile archive entries, missing prerequisites, and egress denial.
Use the built proof command for real preflight and the hosted proof replay.
Preserve the real closure digest and ordered prerequisite fields.
Run the missing-prerequisite case with only the proof binary and policy inputs visible in a new root.
Leave the sandbox, font and locale tools, and proof installation absent from that root.

Keep the local-installation host matrix on Linux amd64, Linux arm64, and macOS arm64.
Keep the proof-input and prover acceptance lane on Linux x86_64.

The harness takes that binary from the workflow build, outside the capture inputs.
Preserve the explicit not-run reason when an optional capability is absent.

Hosted acceptance must exercise egress denial and a real pinned Isabelle build.

Compare machine-readable findings, verdicts, selections, and stable case fields on the same fixtures.

Keep rule IDs, paths, safe messages, and finding order.
Use the existing findings fields `rule_id`, `path`, and `message` for JSON reports.
Capture success prints the repository path; a refusal exits 1 and a usage error exits 2.
Unexpected defects use the tooling failure path rather than emitting a policy finding.
Record Go versions and timings as observations. They can differ from the Python run.

Map every scoped Python limit, security check, and defect fixture to an explicit Go case.
Start from `test_issue_963_participant_opacity_proof.py`, `test_issue_973_mcrl2_tool.py`, `test_issue_1219_verified_tool_installation.py`, `test_issue_1220_isabelle_acquisition.py`, and `test_research_capture.py`.

Also use the scoped cases in `test_issue_989_versioned_evidence.py`, `test_formal_semantic_validation.py`, and the two qualification harnesses.
Compare the candidate tree with its base for protected proof, model, Python, gate, and evidence bytes.
Use targeted local checks. Run full tests, mutation tests, and fuzz tests in CI.

### Test entry points

Each command follows the repository command shape `run(context.Context, []string, io.Writer, io.Writer) int`.
Use its normal CLI arguments with fixture checkout roots to test admission, record, verification, replay, and publication.
Both commands accept the existing `--repo-root` option before the command family or action.

| Owner | Private test surface |
| --- | --- |
| `cmd/prooftool` | `validateAUT([]byte) error` checks the fixed input format. `parseDecision([]byte) (bool, error)` checks the native protocol. `mcrl2Sandbox(tool, inputs, output, mode string, formula bool) ([]string, error)` builds the fixed command. `readComparison(stdout []byte, output string, formula bool) (comparison, error)` admits result bytes. |
| `internal/researchcapture` | `captureIdentity(map[string]any) (string, error)` binds the manifest fields. `normalizeAnalysis([]byte, string) ([]byte, error)` rewrites only the matching snapshot reference. Use CLI operations and inspect exact files for inventory, replay, and publication tests. |
| `tooling/go/install` | `TestLocalInstallationQualification` and `TestProofInputQualification` drive the same installer entry points as callers. Add narrowly scoped private fault injection for crash and storage cases if existing seams are insufficient. |

Use failing tests for the synchronous CLI verdict, unsafe proof output, invalid AUT, and missing capture pins before implementing the commands.
Exercise the normal filesystem, Git ref, and native process boundaries in qualification and replay tests.

### Reference cases and Go checks

The Go checks below cover the boundaries that this port owns.
The retained Python lanes continue to run the incumbent checks.
The Go comparison jobs exercise the same Python entry points with shared fixtures.

| Python reference boundary | Go check |
| --- | --- |
| Proof JSON byte limit, UTF-8, closed shape, duplicate members, and unsafe paths | `TestProofCheckRejectsUnsafeManifestInput` and `TestProofManifestRejectsDrift`. |
| Proof claim, profile, taxonomy, semantic source, dependency, assumption, and theorem joins | `TestProofManifestMatchesReference`, `TestProofManifestRejectsDrift`, and `TestTheoremInventoryRejectsUnfinishedProofsAndMissingDeclarations`. The drift cases cover retired source digests and a missing dependency at a safe path. |
| Prover version, archive locator, archive identity, source order, commands, limits, and historical replay fields | `TestProofManifestRejectsDrift`, the installed closure report comparison, and the locked build replay. |
| Required font directories, native font listing, empty, blank or failed output, and locale aliases and limits | `TestFontconfigRequiresEveryDirectoryAndAnExecutableListing`, `TestFontconfigRequiresASuccessfulNonemptyListing`, and `TestLocaleUsesABoundedFixedProbe`. |
| Limited mounts, offline execution, per-process address-space limit, kernel rejection, timeout, and incomplete session | `TestIsabelleSandboxMountsOnlyReadInputsAndPrivateState`, `TestIsabelleSandboxAppliesAddressSpaceLimit`, `TestIsabelleRejectsNonExecutableSandboxBeforeInstallation`, `TestIsabelleOutputVerdict`, and the live proof and egress cases. |
| Exact proof replay result, source identity, and changed or omitted source inputs | `TestIsabelleReplayResultIdentity`, `TestProofBuildSourceIdentities`, `TestProofMaterialIncludesBoundToolSources`, `TestProofHandoffRejectsAShortenedSourceList`, and the source-bound replay of the locked build. |
| Model comparison modes, ASCII AUT grammar, byte and state limits, edge counts and endpoints, labels, and duplicates | `TestAUTAdmission`, `TestMcrl2SandboxBoundary`, and the two live comparison controls. |
| Native Boolean decisions, failed checks, unrequested outputs, witness length, and unsafe witness reads | `TestMcrl2DecisionProtocol`, `TestMcrl2ComparisonOutputAdmission`, and the bound native process tests in `archive`. |
| Reviewed locator and tool selection, identity, missing local carrier, transfer timeout, cancellation, and invalid bytes | `governance.TestToolingPolicyCases`, `governance.TestToolingPolicyLiveParity`, and the transfer tests in `acquire`. |
| Archive shape, links, duplicate paths, special members, decompression bounds, trailer, and native Debian decoder | `archive.TestTreeRefusals`, `archive.TestTreeLimitsAndTrailer`, and `archive.TestDebianTreeUsesTheMaintainedDecoder`. |
| Installation raw mismatch, unreviewed tree, warm tampering, stale stage, legacy migration, retention, and APFS sealing | The existing admission and installation tests in `install/tree_test.go` and `install/install_test.go`. |
| Lock exclusion, cold convergence, warm reads, crash recovery, unsafe locks, and quota failures | `TestLocalInstallationQualification` and `TestProofInputQualification` drive the real installer in separate processes. |
| Capture identity, snapshots, analyses, protocol, corpus, artifact pins, and independent retention | `TestCaptureIdentityMatchesReference`, `TestRecordPreservesHistoryAndRecoversMissingReceipt`, `TestRecordRetriesWithAnEmptySiblingDirectory`, `TestNormalizeAnalysisChangesOnlyExactSnapshotReference`, and `TestCaptureRejectsAlteredInventory`. |
| Capture document, history, receipt, source file count, and aggregate source size limits | `TestCaptureDocumentByteLimit`, `TestCaptureInventoryByteLimits`, `TestCapturePythonSourceLimits`, and `TestCaptureGoSourceLimits` check inputs at and above each limit. |
| Fresh observation requirements, replacement artifacts, immutable publication, timestamp validation, and source version normalization | `TestCaptureRejectsUnboundPreparedInput`, `TestCapturePinsReplacementArtifact`, `TestCaptureRejectsInvalidReplacementArtifacts`, `TestCapturePublicationRequiresCleanDevAndUsesLiveSource`, `TestCapturePublicationRefusesEqualDatesWithDifferentPins`, `TestCaptureDate`, `TestReleaseSourceDigestRetainsTheVersionDeclaration`, and `TestCaptureLiveReferenceParity`. |
| Unexpected capture errors | `TestCaptureDoesNotReportOutputFailuresAsRefusals`. |
| Changed reports, ordered findings, source-bound replay, and candidate artifact inventory | `TestGoCaptureRecordAndReplay` records, replays, and exports both families with a live fixture instrument in Bubblewrap. `TestCaptureLiveReferenceParity` compares record and publication behavior with the locked Python tools. |

## Cutover dependency

The #1800 instruments must supply fresh formal and specification observations and their live replay entry points.
A fixture can prove capture and replay mechanics before then.
Only real Go observations qualify as cutover evidence.

#2084 owns the hosted record and replay lane and tests it with both families in temporary Git checkouts.
Hosted CI runs the action's candidate script on a modified fixture checkout.
It uploads the export with the pinned artifact action and checks its receipt.

#1800 supplies the producers and invokes that lane on real observations as soon as the Go instruments are available.
Their scientific validation, including family-specific baseline and protocol checks, also belongs to #1800.
#1804 chooses and replays the resulting records before it makes them current.
The exact #1800 executable paths and the #1804 archive revision remain to be set in those issues.

<!-- go-api implementations/tooling/go/cmd/prooftool dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->

<!-- go-api implementations/tooling/go/cmd/researchcapture dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->
