# Finite owner-qualified IFC

Issue #1370 implements [ADR-114](../../decisions/adrs/adr-114-ifc-profile-variability-and-publication.md).
It does this through the inert publication
`participant-owner-flow-policy-v1@rev1`. Its RFC 8785 digest is
`sha256:0a7872665ca0cf435bddcd0d6a39b89d20a8f5f6a5e8ca8abdf1d4f77da774df`.

The file is next to the historical security profile in
`contracts/profiles/participant-boundary-flow-policy/`. Both use the current
loader and the packaged corpus. The loader has limits and rejects duplicates.
If the revision or digest does not match, the loader never uses a different
profile.

## Published meaning

| Owner | Confidentiality clause | Permitted reader references | Integrity replacement |
| --- | --- | --- | --- |
| `owner:a` | `confidentiality:owner-a` | `reader:alice`, `reader:bob` | `integrity:owner-a:untrusted` → `integrity:owner-a:endorsed` |
| `owner:b` | `confidentiality:owner-b` | `reader:bob`, `reader:carol` | `integrity:owner-b:untrusted` → `integrity:owner-b:endorsed` |

These fixed semantic references are not owner parameters. They are not
authenticated usernames. Trusted resolution of sources, principals, sinks, and
grants binds deployment identities in the published relation. Names, roles,
credentials, token prefixes, and provider responses do not give this trust.

More owners, clauses, or reader relations need a different governed
publication and its consumers. If you edit this file, its digest check fails.
The bytes, digest, and meanings of the original security profile do not
change. There is no new SDL syntax. There is no executable policy language.

Labels keep separate confidentiality and integrity sets. The current SEM-233
derivation makes the union of the obligations, provenance, and influences of
all possible inputs. The two confidentiality clauses together permit Bob. They
do not permit the union of the audiences.

A deployment can limit the current
audience to Bob for both clauses. Then A and B can still be released
separately. Opaque inputs, control inputs, memory, and handoff keep both
clauses. The unknown tokens stay unresolved. They are never spare owners, known
untrusted input, or bottom.

Declassification removes only the named confidentiality clause. Endorsement
replaces the untrusted token of one owner with the endorsed token of that
owner. It changes nothing else. This is the explicit carrier mapping that
discharges the unresolved integrity obligation of that owner. The other owners
stay.

Sinks that need trusted integrity accept endorsed markers. An observation
policy can explicitly accept known untrusted markers. No operation or
observation removes writer provenance. No operation or observation changes the
other coordinate. New result identities and immutable lineage stay mandatory.

The current release-authority coordinate is necessary. Trusted
`ParticipantFlowObligationAuthorityCoordinate` entries must also authorize
**each** discharged owner and clause. They must also authorize the digest of
the complete release record. This binds these items:

- The kind.
- The source and result identities and labels.
- The profile, the policy, and the cut.
- The authority.
- The sink, destination, and audience.
- The evidence.

A grant for A never releases B. You cannot use a grant again at a different
source, result, cut, profile, or destination.

`ParticipantOwnerFlowSinkResolution` finds each reader principal in the exact
sink audience on its own. It also finds the integrity posture of the sink.
Empty, unknown, or missing bindings fail closed. Each reader must satisfy each
clause that remains. The validator calculates both coordinates again.

Then it joins them with the current gates for crossing, action admission, capability,
and history head. A relation graph collection can have at most 256 records
before traversal. Crossing carriers keep the current revision identity, the
digest identity, or both. This includes runtime subjects that have only a
digest. No identity can be missing.

## API-424 admission

The new profile needs provider/v2. It also needs both IFC fact obligations that
the profile owns: `ifc-owner-a` and `ifc-owner-b`. Their current v2 obligation
carries resolved, installed `admitted_support` snapshots. Each applicable
instance needs its exact promise. The current carriers and trusted resolutions
of API-424 stay for these items: complete apparatus, total coverage, proven
inapplicability, and closure of required dependencies.

The closed fact domain `owner-ifc/rev1` is for v2 only. It names the exact
profile and the SEM-233 relation that owns it. It also names the effective
label, the sink decision, and the disposition. The trusted context checks these
items against the actual relation and the exact crossing.

Legacy and teaching facts cannot discharge owner obligations. A supported sink denial stays a
denial. Facts that are unresolved, unsupported, or stale are not successful
required inputs. A provider cannot certify its own disposition. Legacy
provider/v1 rejects the new profile and the fact domain.

These items stay separate: API-407 declarations, the installed implementation
and configuration, the actual coverage, constraint compatibility, and evidence.
Generic modular-control support and profile membership do not certify a
realization. The current trusted support resolver of the operator must set the
coverage and constraints. This applies to sources, control flow, memory, sinks,
and release. If evidence is missing, the affected backend calls and disclosure
do not occur.

Snapshots keep promises that are above the minimum of the author. An assessment at a new cut must keep the declaration, the installation, and the strength. It must also keep the meanings of constraints and limits, and all promised evidence. The assessment does not infer an order of opaque
constraints. If promises are lost, the composition becomes weakened.

The affected required call is then blocked, even when CA-04 still accepts the
original floor. A changed interpretation needs a new explicit admission. The
downgrade authority never waives the clause of a different owner. Historical v2
obligations omit empty snapshots. This keeps their original selection digests.

The SEM-233 final-sink adapter, when explicitly selected, also uses the new
profile. It uses the same flow validators. Its trusted resolver still owns the
admitted deployment coverage and the current capability gates. Neither path
selects scenario code. A valid release relation does not prove an external
release effect. The dispatch of v2 executable effects is still not supported.

## Evidence and limits

The three `test_issue_1370_ifc_*` modules test these items with real loaders:

- Consumers of context and admission.
- Joins, scoped grants, and sink resolution.
- Rejection of unknown tokens.
- Immutable publication and historical digests.
- Admitted promises.

Live runtime tests show these results. Selective sharing calls the backend one
time. Rejected sharing, missing grants, untrusted integrity, and lost promises
cause zero prohibited calls. The current SEM-233 tests keep the evidence for
memory, handoff, and the final gate.

Synthetic resolvers and instrumented
backends show the behavior of a reference consumer. They do not show production
instrumentation or universal noninterference. They do not show resistance to
deliberate subversion or control of covert channels. All nonclaims of the
profile stay.

The primary references are Cornell's [DLM](https://www.cs.cornell.edu/jif/doc/jif-3.3.0/dlm.html)
and [selective downgrading](https://www.cs.cornell.edu/jif/doc/jif-3.3.0/language.html),
and the cited [Fides](https://arxiv.org/html/2505.23643v2) and
[CaMeL](https://arxiv.org/html/2503.18813v2) papers. They inform the separate
coordinates, the scoped authority, and the limits of instrumentation and threat
models. This finite OpenRAE profile does not implement the complete
principal-relative DLM of Jif. It does not get the guarantees of those systems.
