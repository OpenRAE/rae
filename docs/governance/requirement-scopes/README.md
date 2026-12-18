# Issue-bound requirement scopes

An issue can change files that different requirements own. Such an issue can
record a reviewed delivery scope in
`docs/governance/requirement-scopes/<issue>.json`. This file is repository
workflow authority. It is not a public OpenRAE data contract. Requirement
statements and traceability stay in `docs/requirements/`. Phase prerequisites
and ownership stay in `tools/policy/requirement_order.yaml`.

The closed `requirement-scope/v1` object has five fields:

- `schema_version`: Exactly `requirement-scope/v1`.
- `issue_number`: The positive integer from the numeric prefix of the issue
  branch.
- `primary_requirement_uid`: The primary UID that the current workflow gates
  get.
- `requirement_uids`: A list of unique UIDs that is not empty. It has the
  primary UID and each assigned UID. Keep it the same as the Requirements
  section of the issue. Update that section through the issue-requirements
  operation of Ground Control.
- `bindings`: Exact file names, relative to the repository. Each maps to a
  list of unique scoped UIDs that is not empty. Globs, directory prefixes,
  default owners, and inferred assignments are not supported. Assign the
  manifest itself and each delivery file.

Each changed file must have an assignment. Each assigned owner must pass its
current checks for status, prerequisites, ownership, and traceability. It does
this on its own. Shared files must pass for **all** assigned owners.

A pass for a different UID cannot make up for a failure. The resolver checks each scoped
UID, even when an incremental staged diff has none of its files. Current
exceptions stay bound to their own UID. You cannot waive a missing assignment
or an invalid scope through a different requirement. This feature adds no
policy exceptions.

The resolver selects only the canonical file name of the issue from the
current branch. In detached CI, the canonical workflow gives the exact branch
through `RAES_REQUIREMENT_BRANCH`. If it does not, `GITHUB_HEAD_REF` gives the
context. If that is not set, the Git branch gives it.

You can give a primary UID through the current CLI or environment. If you do, it must agree with the
manifest. These tools use the same resolver: the canonical CI resolver, the
Make and Nox policy, the hooks, and the direct requirement checker. Scoped
branches cannot use `--skip-requirement`.

Some scope authorities fail closed. These are files that are not readable,
malformed, too large, or symbolic links, and files with duplicate keys. A
missing scope keeps the current workflow with one UID only in one case. The
canonical path must never have been in the Git index or in kept history. This
history includes the integration-base ref. Deleting, renaming, or committing
the removal of an established scope fails.

It fails before any skip for work
without a requirement. Failures when the resolver reads history also fail
closed. To retire a scope on purpose, make a reviewed change to this lifecycle
policy.

Do not delete its authority file. Scope data never gives executable
commands, credentials, remote URLs, or other authority paths. The configured
requirement source of the repository stays offline. If the authority is not
available, the resolver never falls back to a different source.

To add an owned file, make a reviewed, exact assignment. Also make the
traceability on that owner true. To add a UID, also add it to the Requirements
section of the issue and check its prerequisites. Published delivery manifests
can stay as history. Only the matching issue branch makes one active.
