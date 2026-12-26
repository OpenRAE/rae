# Concrete backends migration

## Before you start

Source: OpenRAE 7.0.0 with bundled reference/libvirt backends.
Target: the post-7.0.0 portable boundary, retained in OpenRAE 11.0.2.
The LilRAE 8.1.0 pairing below is historical; it does not establish support for OpenRAE 11.0.2.

Keep original archives and use the old deployment owner's cleanup procedure before upgrading.
Native stop and removal operations change infrastructure and require that owner's authority.
Do not run them as documentation checks.
For current fixture checking, use the [backend task guide](../public/backends.md).

Issue #967 removes the concrete backends from OpenRAE.
[ADR-115](../decisions/adrs/adr-115-concrete-backends-owned-outside-raes.md)
records the decision. It supersedes
[ADR-063](../decisions/adrs/adr-063-reference-emulation-backend.md).

OpenRAE keeps SDL, processing, the portable runtime and control contracts,
conformance, dry fixtures, and test doubles. A backend distribution owns
concrete realization, credentials, resource allocation, native lifecycle,
rollback, and teardown.

## Versions

| Item | Version |
| --- | --- |
| Last OpenRAE release that bundles the concrete backends | OpenRAE 7.0.0 |
| First OpenRAE release without the concrete backends | The release after OpenRAE 7.0.0 (a breaking change) |
| First independent backend release | LilRAE 8.1.0 (PyPI `lilrae`) |
| Tested pairing for LilRAE 8.1.0 | OpenRAE 6.0.1, which LilRAE 8.1.0 pins |

LilRAE ships its own OpenRAE backend. It does not use the removed OpenRAE packages at
runtime. Install and operate it with the
[LilRAE documentation](https://github.com/OpenRAE/lilrae). A LilRAE release that
supports the release after OpenRAE 7.0.0 is a LilRAE release decision.

The libvirt backend and its TechVault live gate have no successor in OpenRAE or in
LilRAE 8.1.0.

## Removed Python imports

| Removed import | Replacement |
| --- | --- |
| `raes_reference_backend` and all of its modules | LilRAE for local realization. `raes_backend_stubs` for test doubles. |
| `raes_backend_libvirt` and all of its modules | No replacement in OpenRAE. |
| `OpenRAE/runtime/implementations/go/runtime/control` | No replacement in OpenRAE. |
| `OpenRAE/runtime/implementations/go/runtime/control` | No replacement in OpenRAE. |
| `OpenRAE/runtime/implementations/go/runtime/control` | No replacement in OpenRAE. |
| `OpenRAE/runtime/implementations/go/runtime/control` | `OpenRAE/runtime/implementations/go/runtime/conformance` |
| `OpenRAE/runtime/implementations/go/runtime/control` | No public replacement. The synthetic fixtures are now test-only. |
| Private `raes_operations` evidence-run, TechVault cleanup, and corpus modules | No replacement in OpenRAE. |
| `OpenRAE/runtime/implementations/go/runtime/archive` helpers `portable_artifact_ref`, `run_artifact_path`, `serialize_run_artifact`, and `atomic_write_json_artifact` | No replacement in OpenRAE. |
| `OpenRAE/runtime/implementations/go/runtime/conformance` | Supply a backend-owned harness to the generic participant-opacity runner in `OpenRAE/runtime/implementations/go/runtime/conformance`. |

`OpenRAE/runtime/implementations/go/runtime/archive` and
`is_valid_run_id_label` stay. `RuntimeManager` and `RuntimeControlPlane` use
the archive for protected materialization records.

## Removed commands

| Removed command | Replacement |
| --- | --- |
| `raes libvirt techvault validate-live` | No replacement in OpenRAE. |
| `raes libvirt techvault guest-certify` | No replacement in OpenRAE. |
| `raes libvirt evidence validate` | No replacement in OpenRAE. |
| `raes corpus build` | No replacement in OpenRAE. |

The `nox -s integration_docker` session and the container integration CI lanes
are also removed. Their only subject was the removed reference backend.

## Conformance from an installed release

A backend runs conformance from an installed OpenRAE release. It does not need a
source checkout:

1. Install the OpenRAE release.
2. Run `raes conformance backend --profile <profile>` for fixture conformance.
3. Call `run_fixture_suite(profile=...)` from `implementations/go/conformance`
   to check the published fixtures for a backend profile.
4. Call `run_target_conformance(target)` with your own `RuntimeTarget` to
   check the runtime surface that your target declares.

Fixture conformance does not prove a live deployment. Keep live evidence in the
backend's own release gate.

## Existing native resources

OpenRAE no longer manages containers, libvirt domains and networks, guest images,
or TechVault state that the removed backends created. Installing or upgrading
OpenRAE never discovers, adopts, rolls back, or destroys these resources.

Before you upgrade past OpenRAE 7.0.0, do these steps:

1. Stop the runs that use the removed backends.
2. Remove their native resources with the OpenRAE 7.0.0 commands or with native
   tools (`docker`, `podman`, or `virsh`).
3. Keep the run archives and evidence that you need. OpenRAE does not delete them.

## Downstream code

Code that imports a removed module fails with the release after OpenRAE 7.0.0.
Replace the import before you upgrade. For example, the LilRAE test suite
imports `raes_reference_backend` in one test. LilRAE must replace that import
before it adopts the release after OpenRAE 7.0.0.

Use `raes_backend_stubs` or a small test-local double for test substrates. Do
not copy the removed backend into a test double.
