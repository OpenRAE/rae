# Development tooling inputs

The [native verification reference](../../docs/develop/native-verification.md)
describes the prepared graph, commit hook, and local commands.
The active Python graph remains enforced until #1804.

## Authority and ownership

This directory holds the identity of internal development inputs. It does not
hold portable SDL contracts. [MAINTAINERS.md](../../MAINTAINERS.md) names the one
accountable maintainer. The old Tooling, Security and Release labels describe
duties. They do not name separate reviewers or a required deputy.

- `artifacts.lock.json` owns the tool and bootstrap versions, the raw hashes and
  sizes, and the installed identities. `tools/tool_versions.py` and the literal
  selector bindings are checked copies. They are not other authorities.
- Each `pyproject.toml` and `uv.lock` pair owns its Python resolution, for the
  project and for the tooling. The tooling `build` group owns the build backend.
  The generated constraints and the project smoke manifests are checked copies.
- The native workflows and the Dependabot settings own their own settings.
  Focused checks cover action pins, reusable input contracts, publish
  permissions and PR credential limits. There is no second workflow model.
- `admission-policy.json` keeps the reviewed identity rules and the denied
  digests. It does not add a status or revocation service.

Each acquisition selector checks the bounded documents that it owns, with no
duplicates, and the dependencies that it selects. It does not run the full
repository check. You can still run that check:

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

An ordinary change does not need new site counts or new global qualification
hashes. Maintained curl, uv, Docker or Podman, and signed native package sources
own acquisition. A custom HTTP stack or a live checksum search is not allowed.
Errors are short. They must not show candidate URLs or credentials.

## Connected setup and Python environments

Follow [CONTRIBUTING.md](../../CONTRIBUTING.md). Sync the project environment
and the tooling environment from their frozen locks. Basic tooling does not
need the dependency that makes TLS test certificates. To run the real
acquisition tests, add the optional group:

```shell
uv run --project implementations/tooling/python --frozen --no-default-groups --group acquisition-tests python -m pytest implementations/python/tests/test_issue_1217_bootstrap_profiles.py -m integration -k real_curl
```

After a reviewed lock change, make the build constraints and the project smoke
copies again:

```shell
uv run --project implementations/tooling/python --frozen --no-default-groups python tools/generate_python_closures.py
uv run --project implementations/tooling/python --frozen --no-default-groups python tools/generate_python_closures.py --check
```

The installed wheel and sdist smokes keep the exact candidate bytes. They keep
hash-pinned dependencies outside the checkout. A verified local smoke wheelhouse
is a test input. It does not support full development without a network. The
enterprise and offline package contexts are retired, and so are the extra
tool-wheelhouse manifests.

The project smoke targets stay CPython 3.14 on Linux x86_64, Linux arm64 and
macOS arm64. The separate TLS fixture does not bring back Intel Mac support.
That support still needs a tested fix for the #1268 limit on the patched runtime
dependency and its binary closure. This change adds no vulnerable pins and no
new platform claims. A frozen resolution does not mean that native builds are
the same bit for bit.

## Hosts, containers and private installations

Host profiles list the bootstrap payloads and the native capabilities that a
host needs. To see them, run
`python -m tools.bootstrap_profile setup-plan <host-profile>` or
`inspect-profile <host-profile>`. The setup plan reports what a host needs. It
does not run package commands as a privileged user.

Install native prerequisites from trusted, signed sources. Generic transfers
need curl 8.4.0 or newer. You can carry the proof archive from a suitable acquisition host to
its isolated Ubuntu 22.04 proof host.

The optional [development container](../../docs/explain/development-container.md)
uses a base pinned by digest, signed standard Ubuntu repositories and an account
that is not root. The Dockerfile and the devcontainer settings own native setup.
They are not a full second policy model. Each pull request into `dev` qualifies
the components, unless it changes only release bookkeeping. A manual run also
qualifies them. Ordinary application edits do not make or restore offline kits.

The private tool and proof caches keep their safety checks. These are owner
checks that do not follow links, bounded extraction, full identity checks, locks,
atomic publication and crash recovery.

The shared import of fixed seeds is gone, and so are the allowed lists of
filesystem types. A real filesystem failure still stops the run. The full hash of the proof tree stays, because the cache
owner can change read-only files. A marker or a metadata shortcut cannot prove
that the content is intact. The proof sandbox does not change.

The release container lane pulls the locked digest directly. It checks the
platform and content identity that the daemon reports. Each concurrent run still
gets a unique name and a teardown. A mirror, a pre-seeded copy and a required
OCI export and import are gone. The connected AWS smokes keep the verified VM
and bootstrap bytes and the SSH identity. They do not stage a full Python
wheelhouse or need native snapshots.

The mCRL2 model checker uses the same verified-tree installer, with an admitted
Debian carrier. Its `model-check-ubuntu-26.04-x86_64` host profile lists the
native decoder, the limiter, the runtime libraries and Bubblewrap as
prerequisites. You must start the acquisition yourself.

The comparison checks the whole installed tree. It runs with fixed arguments in an offline sandbox.
See the [crossing corpus instructions](../formal/participant_crossing/README.md).

## Release evidence and current scope

The standard SBOM and provenance stay. So do the producer identity, the exact
release SHA and the hashes of the tested output. Build inputs read the native
release and reusable workflows.

#1227 owns the recovery of an ordinary publication with the same bytes. #684
owns the acceptance of a real publication. This design adds no distribution service, independent backup copy, deputy,
load service, retention or cleanup service, or release gate that blocks all
work. See the [current design scope](../../docs/decisions/package-artifacts/README.md).
