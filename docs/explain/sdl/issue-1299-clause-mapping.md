# Issue 1299 clause mapping: partial listener descriptions

## Decision

`runtime.service_listeners` is a descriptive inventory surface. It does not
admit endpoints in all cases. Only `service_listener_id` is always required.
Supplied facts keep their bounds, closed-object shape, and reference integrity.

The checks for known contradictions also stay. Omitted facts stay omitted.
Some backend operations need a usable endpoint. Some assessments of a complete
report also need one. Each of these owns its own completeness precondition.

The current `tcp` model default stays for compatibility. If the author did not
write it, source-preserving rendering omits it. Instantiated explicitness
provenance stops this default from becoming an exact claim of the author.
`unknown` and `other` defer the protocol agreement check. A private concrete
vocabulary value stays an exact value, and the check compares it.

## Alternatives considered

- Require an address or interface and a port on each network listener:
  Rejected. Inventory collectors and authored constraints can know only part
  of an endpoint.
- Treat each protocol other than `unix` as a network endpoint: Rejected.
  `unknown`, `other`, variables, and private vocabulary values do not prove an
  address family.
- Make wildcard addresses, ports, interfaces, publications, or service
  bindings: Rejected. This would change missing knowledge into a false claim
  about deployment or observation.
- Remove the legacy `tcp` default: Rejected. This would break compatibility of
  the source and of the instantiated contract for no good reason.

## External-practice check

Host and remote inventory sources show different parts of the listener state:

- Linux `/proc/net/tcp` shows the local address and port in a table on the host.
- osquery/Fleet gives the address, port, protocol, family, and process owner in
  separate columns.
- Nmap reports if a port is reachable from the position of the scanner.

These sources support a model that keeps each known field on its own. They do
not support a model that requires one complete endpoint tuple.

- Linux kernel `proc_net_tcp` documentation:
  <https://docs.kernel.org/networking/proc_net_tcp.html>
- Fleet `listening_ports` table:
  <https://fleetdm.com/tables/listening_ports>
- Nmap port-scanning states:
  <https://nmap.org/book/man-port-scanning-basics.html>

## Acceptance-clause mapping

| Issue clause | Implementation and verification |
| --- | --- |
| Partial TCP, Unix, unknown, private, and explicit-empty descriptions parse and round-trip | `RuntimeServiceListener.validate_listener_shape`; `test_partial_listener_knowledge_parses_and_round_trips_without_invented_facts` |
| Bounds and supplied Unix/network, family, and scope contradictions remain enforced | `RuntimeServiceListener.validate_listener_shape` plus provenance-aware TCP-default checks in `SemanticValidator`; existing listener validation tests plus `test_partial_unix_listener_permits_missing_path_but_rejects_network_fields` and `test_listener_rejects_mixed_supplied_unix_and_network_shapes` |
| Optional service, process, publication, and relationship refs remain semantic refs | Existing service-listener semantic/reference tests; publication resolution remains unconditional for concrete reference tuples |
| Legacy TCP default survives without becoming authored knowledge | `test_omitted_legacy_tcp_default_is_source_absent_and_instantiated_default`; semantic comparisons consult source presence or instantiated explicitness |
| Open parents delegate omitted bind detail while retaining exact children | `test_open_listener_scope_delegates_bind_but_preserves_exact_port` |
| Missing/open protocol defers agreement; private concrete protocol binds | `test_missing_or_unknown_listener_protocol_defers_service_protocol_agreement` and `test_concrete_private_listener_protocol_remains_binding` |
| Partiality grants no access, publication, observation, retention, or export | `test_partial_listener_does_not_create_access_publication_or_capture_demand`; no policy, capture, lifecycle, or export surface is changed |
| Complete endpoint admission remains closed where selected | Backend preparation/installed validation or a coverage-aware complete-report assessment must require the fields its operation consumes; descriptive parsing does not satisfy that precondition |
| SSH disposition is explicit | `RuntimeSshServer.service` remains required; `test_ssh_daemon_policy_keeps_its_explicit_service_binding` prevents accidental loosening |
| Published schemas remain synchronized | Five generated contract schemas and their publication-ledger hashes are updated and schema-validated |

## Known limitation

OpenRAE does not yet define one transport-neutral operation that uses each
`runtime.service_listeners` entry as a complete endpoint. Thus completeness is
deliberately local. A selected backend operation owns it, or a report that
claims complete endpoint coverage owns it. If you add such an operation, it
needs an explicit precondition. It also needs negative tests for missing
fields. It must not move that requirement back into the descriptive model.
