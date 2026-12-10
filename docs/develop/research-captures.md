# Research captures on concurrent branches

Feature branches record research evidence under unique, content-addressed paths.
They do not allocate a global release number or edit a central list of revisions.
The formal and specification loaders discover `captures/*/manifest.json` next to
the existing `bundles` directory. Each capture binds its snapshot, analysis, protocol, corpus, and artifact pins.
Paths remain relative to the repository.
The bounded document and replay checks still apply.

The existing numbered manifests remain unchanged. `published-history.json`
freezes their admitted inventory and digests, so discovery cannot silently drop
history. Each new capture also has an independent `capture-records` manifest pin, so
removing a capture directory is detected. Adding a capture never edits the
published-history inventory. It also never edits either
family's narrative `index.md`; describe the new work in its issue or PR instead.

Use the [frozen contributor setup](../../CONTRIBUTING.md#set-up-the-repository) before these commands.
Run them from the repository root.

## Recording a branch capture

First execute the relevant evidence collection and analysis against the branch's
source. Prepare a complete snapshot and its matching analysis with honest scope,
provenance, digest pins and baseline joins. An old observation cannot become
current by changing its source digest. Production and participant observations
retain their recorded limits; CI performs the full independent replay.

Use an admitted manifest as the protocol, corpus and artifact template. Supply
both freshly prepared documents together:

```sh
uv run --project implementations/python --frozen python -m tools.research_capture record formal-semantic-validation \
  --template docs/research/formal-semantic-validation/bundles/retest-v76.json \
  --snapshot docs/research/prepared-formal-snapshot.json \
  --analysis docs/research/prepared-formal-analysis.json

uv run --project implementations/python --frozen python -m tools.research_capture record specification-coverage \
  --template docs/research/specification-coverage/bundles/raes-standardized-specification-coverage-issue-1366-sync-v75.json \
  --snapshot docs/research/prepared-specification-snapshot.json \
  --analysis docs/research/prepared-specification-analysis.json
```

The command prints a new manifest path. It copies the snapshot without a change
to its observations. It derives the directory name from the document pins.
If the analysis refers to the prepared snapshot path, the recorder changes only
that reference to `@snapshot`.

Formal validation reads this token as the snapshot
that the manifest pins. Thus the directory name, which is a hash, does not refer
to itself. Other evidence references stay the same, and you must commit their files.
Keep the new capture directory and its `capture-records` receipt. You do not
need to commit the prepared input copies.

A fresh observation can produce new evidence files. To pin a new file in place
of a template artifact, add `--artifact ARTIFACT_ID=PATH` for each artifact.
The recorder keeps the artifact kind and pins the SHA-256 of the new file.
This option requires `--snapshot` and `--analysis`.

For an unchanged historical capture, omit `--snapshot` and `--analysis` to wrap
its existing exact bytes. Repeating the same capture is idempotent. A different capture creates another directory.
Thus parallel branches do not overwrite each other's evidence files.

## Routine verification

A new source edit does not require a new research capture.
Routine CI replays the latest recorded formal and specification cases against current code.
Changed outcomes, invalid artifacts, and broken joins still fail.
The recorded package digests describe the source used for the saved observation.
They are not a prerequisite for replay and do not establish current coverage.
Capture dates select the recorded cases; future and ambiguous dates are rejected.

The finite model job runs the current graphs and fixed negative controls.
It requires the expected positive baseline decision.
It does not republish or independently reproduce a historical capture.
The explicit publication and reproduction commands remain available for a deliberate research claim.
Historical inventories, document pins, and capture retention records remain intact.

Record fresh research when a specific claim needs a new observation.
Do not update an old observation's source digest to describe new code.
Source-bound publication still requires the selected capture to match the live implementation.

## Numbered publication during integration

After integration and validation, use a clean checkout of `dev`:

```sh
uv run --project implementations/python --frozen python -m tools.research_capture publish formal-semantic-validation
```

The command selects the current content-addressed capture and writes a small
`publications/vN.json` receipt. `N` follows the existing numbered history and
previous publication receipts. The receipt pins the capture manifest's path and
SHA-256; the capture identity, observation bytes and baseline links stay unchanged.
Commit that receipt through the integration workflow before publishing the other
family. Repeating publication of a committed receipt returns the existing path.

The command refuses feature branches, detached checkouts, `main`, and dirty
integration checkouts. It does not merge a PR or change any branch itself.

Existing open PRs still using global version filenames must adopt captures when
they next synchronize. This change prevents new capture-allocation collisions;
it does not resolve unrelated feature-code conflicts or historical collisions
already present on other branches.

## Go capture preparation

Use the Python commands above for the active research index until #1804.
Build the Go capture tool from the checkout root:

```sh
mkdir -p .cache
capture_tool="$PWD/.cache/researchcapture"
go -C implementations/tooling/go build -o "$capture_tool" ./cmd/researchcapture
```

Use an isolated candidate checkout for new Go captures.
Keep the complete source inventory and its SHA-256 from the approved build step.
Use `go mod verify` in that step before recording source inputs.
Run the approved Go research instrument to collect a snapshot and its analysis.
Keep the run record with their hashes, input pins, and source inventory digest.

Run the tool from your candidate checkout.
Keep `capture_tool` set to the absolute path of the binary.
Replace the example paths with your prepared files:

```sh
"$capture_tool" record formal-semantic-validation \
  --template docs/research/formal-semantic-validation/bundles/retest-v76.json \
  --snapshot docs/research/prepared-snapshot.json \
  --analysis docs/research/prepared-analysis.json \
  --observation-run docs/research/prepared-run.json \
  --source-inventory docs/research/prepared-source-inventory.json \
  --source-inventory-sha256 "$source_inventory_sha256" \
  --module-cache "$module_cache"
"$capture_tool" verify formal-semantic-validation
"$capture_tool" replay formal-semantic-validation \
  --source-profile go-reference-source/v1 \
  --source-inventory-sha256 "$source_inventory_sha256" \
  --module-cache "$module_cache" \
  --instrument /absolute/path/to/approved-instrument \
  --instrument-sha256 "$instrument_sha256"
```

Set `instrument_sha256` to the approved SHA-256 of the executable.
Set `source_inventory_sha256` to the approved build step's inventory digest.
Set `module_cache` to the absolute path to the verified offline Go module cache.
Keep the capture directory, its retention receipt, and all referenced files.
The existing hosted lane tests recording and replay with fixtures from both families.
It also runs the candidate script and retains an artifact from a modified fixture checkout.

For a prepared Go observation in CI, call the
[research capture action](../../.github/actions/research-capture/action.yml)
from the producer job in its isolated candidate checkout.
Pass the verified Git revision, the Go capture binary built from that revision, and its SHA-256 digest.
Pass the observation paths, source inventory and its digest, and offline module cache.
Pass the approved instrument and its SHA-256 digest.
Supply replacement artifact pins in `ARTIFACT_ID=PATH` form when the observation uses fresh artifacts.

The action records and replays the exact capture and uploads it with an inventory of paths, sizes, and hashes.
For a modified checkout, the artifact includes the exact project source files from the approved inventory.
The action leaves the research index in the producer checkout unchanged.

#1800 supplies the Go research instruments for fresh scientific observations.
Replay the new observations in hosted CI before #1804 makes them current.
Go publication uses the same instrument options and requires a clean `dev` checkout.
The source-bound replay must report no validation findings.
See the [Go capture design](../decisions/issue-2084-go-proof-and-research-captures-design.md)
for the run record and replay interface.
