# Development tooling inputs

The [native verification reference](../../docs/develop/native-verification.md)
describes the prepared graph, commit hook, and local commands.
The active Python graph remains enforced until #1804.

## Authority and ownership

This directory holds internal development input identity. It does not hold
portable SDL contracts. [MAINTAINERS.md](../../MAINTAINERS.md) identifies the
one accountable maintainer. Historical Tooling/Security/Release labels describe
responsibilities. They do not describe independent reviewers or a mandatory
deputy.

- `artifacts.lock.json` owns tool and bootstrap versions, raw hashes and sizes,
  and installed identities. `tools/tool_versions.py` and literal selector
  bindings are checked projections. They are not alternate authorities.
- Project and tooling `pyproject.toml`/`uv.lock` pairs own Python resolution.
  The tooling `build` group owns the backend. Generated constraints and
  project-target smoke manifests are checked projections.
- Native workflows and Dependabot configuration own their settings. Focused
  checks cover action pins, reusable input contracts, publishing permissions
  and PR credential boundaries. These checks do not use a second workflow
  model.
- `admission-policy.json` keeps reviewed identity rules and denied digests.
  It does not introduce a status or revocation service.

Acquisition selectors validate the bounded, duplicate-free documents that own
them. They also validate their selected dependencies. They do not run the
complete repository evaluator. The explicit check remains:

```shell
RAES_REQUIREMENT_UID=GOV-913 implementations/python/.venv/bin/python tools/check_tooling_artifact_policy.py
```

The Go port (#2080) gives the same check and selection modes. It does not have
the Python-closure rules. The Python gate keeps those rules until #1804. The Go
check is:

```shell
go -C implementations/tooling/go run ./cmd/policycheck --tool tooling-artifact-policy --repo-root "$PWD"
```

The `devartifact` command runs the acquisition, installation and bootstrap
operations with the reference arguments. Examples are
`devartifact bootstrap generic-tools` and `devartifact tool vale`.

After an ordinary change, no inventory-site counts or global qualification
hashes need renewal. Maintained curl, uv, Docker/Podman and signed native
package sources own acquisition. A custom HTTP stack is not permitted. Live
checksum discovery is not permitted. Errors are bounded. Errors must not echo
candidate URLs or credentials.

## Connected setup and Python environments

Follow [CONTRIBUTING.md](../../CONTRIBUTING.md). Sync the separate project and
tooling environments from their frozen locks. Basic tooling does not require
the TLS certificate-generation fixture dependency. Run real acquisition tests
with the optional group:

```shell
uv run --project implementations/tooling/python --frozen --no-default-groups --group acquisition-tests python -m pytest implementations/python/tests/test_issue_1217_bootstrap_profiles.py -m integration -k real_curl
```

Regenerate build constraints and project smoke projections after reviewed lock
changes:

```shell
uv run --project implementations/tooling/python --frozen --no-default-groups python tools/generate_python_closures.py
uv run --project implementations/tooling/python --frozen --no-default-groups python tools/generate_python_closures.py --check
```

Installed wheel/sdist smokes keep exact candidate bytes and hash-pinned
dependencies outside the checkout. A verified local smoke wheelhouse is a test
input. It is not support for complete disconnected development.
Enterprise/offline package contexts are retired. Redundant tool-wheelhouse
manifests are also retired.

Project smoke targets remain Linux x86_64, Linux arm64 and macOS arm64 CPython
3.14. Separating the TLS fixture does not restore Intel Mac support. The
patched runtime dependency/binary-closure limitation of #1268 still needs a
tested resolution. No vulnerable pins or new platform claims are introduced.
Frozen resolution does not imply bit-reproducible native builds.

## Hosts, containers and private installations

Host profiles list bootstrap payloads and native capability prerequisites.
Inspect them with `python -m tools.bootstrap_profile setup-plan <host-profile>`
or `inspect-profile <host-profile>`. Setup-plan reports prerequisites. It does
not run privileged package commands.

Install native prerequisites through
trusted signed sources. Generic transfers require curl 8.4.0 or newer. You can
carry the proof archive from a suitable acquisition host to its isolated Ubuntu
22.04 proof host.

The optional [development container](../../docs/explain/development-container.md)
uses a digest-pinned base, signed ordinary Ubuntu repositories and a non-root
account. Dockerfile/devcontainer configuration owns native setup, not a full
parallel policy model. Relevant changes/manual runs qualify the components.
Ordinary unrelated application edits do not regenerate/restore offline kits.

Private tool/proof caches retain the following:

- no-follow ownership checks
- bounded extraction
- complete identity checks
- locks
- atomic publication
- crash recovery

Shared immutable seed import and filesystem-type allowlists are removed. Actual
filesystem operation failures remain terminal. Full proof-tree hashing stays.
The cache owner can modify read-only files. Thus a marker or metadata shortcut
cannot establish content integrity. The proof sandbox is unchanged.

The release container lane directly pulls the locked digest. It checks the
daemon's platform/content identity. Unique concurrent-run names and teardown
remain. Mirror/pre-seeded distribution and mandatory OCI export/import do not
remain.

The connected AWS smokes preserve verified VM/bootstrap bytes and SSH
identity. They do not stage a complete Python wheelhouse. They do not require
native snapshots.

The mCRL2 model checker uses the same verified-tree installer with an admitted
Debian carrier. Its `model-check-ubuntu-26.04-x86_64` host profile declares the
native decoder, limiter, runtime libraries and Bubblewrap prerequisites.
Acquisition is explicit. Comparison verifies the whole installed tree.
Comparison runs with fixed arguments in an offline sandbox. See the
[crossing corpus instructions](../formal/participant_crossing/README.md).

## Release evidence and current scope

Standard SBOM/provenance, producer identity, exact release SHA and tested
output hashes remain. Build inputs read the native release/reusable workflows.
Issue #1227 owns ordinary same-byte publication recovery. Issue #684 owns real
publication acceptance. None of the following is introduced:

- a distribution service
- an independent-copy backup
- a deputy
- service-load
- a retention/GC service
- a blanket release gate

See the [current design scope](../../docs/decisions/package-artifacts/README.md).
