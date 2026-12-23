# Serve the runtime control plane

Serve an authenticated administration interface for an existing runtime owner.

## Before you start

Use the Go `runtime/httpapi` adapter from the prepared checkout.
Construct one durable P1 core with your installed target, private store, and evidence owners.
Obtain service credentials through the deployment's approved secret channel.
You need authority to configure the host, service network, TLS proxy, and store permissions.

Creating the app does not provision those components.
Mutation routes permit authorized callers to change runtime state and invoke backend effects.
Use an isolated target with a verified native cleanup procedure.

The optional P2 HTTP adapter serves one durable P1 control-plane core. It is an
administration and service interface for a trusted host application. It is not
a participant API.

[API-404](https://github.com/OpenRAE/sdl/blob/main/docs/requirements/API-404/requirement.md)
owns the guarantees. The
[trust-boundary decision](https://github.com/OpenRAE/sdl/blob/main/docs/decisions/issue-1356-control-plane-participant-access-preflight.md)
owns the route and release rules. Follow them if this guide seems to differ.

## Keep participants behind your host

Participant clients call your application, not OpenRAE. Your host authenticates
its own caller. It selects the run, participant, exact episode, audience, and
operation that caller may use. It calls OpenRAE with a private service identity.
It releases only an authorized, governed result.

Never give a browser, participant agent, plugin, or mobile client a P2 token or
proxy identity. Never give one the `control.ControlPlane` object or its store.
Possession of any of these is administrative access.

OpenRAE does not authenticate your end users. An organizational host keeps its
users, groups, tenants, sessions, and policy. A local host applies its own
caller boundary. A P2 identity is not an SDL participant, controller, or role.

## Know what each route admits

Every served route declares exactly one transport authority. The adapter
refuses to start if a route declares none or more than one. Each authority also
serves only its own HTTP methods: `public-probe` and `administrative-read` serve
only `GET`, and the other two serve only `POST`, `PUT`, `PATCH`, or `DELETE`.

| Authority | Admitted roles | Routes |
| --- | --- | --- |
| `public-probe` | none | `GET /health/live`, `GET /health/ready` |
| `administrative-read` | backend, operator, auditor | `GET /snapshot`, `/apparatus/operational-summary`, `/operations/{operation_id}`, `/participant-executions/{execution_scope_ref}`, and participant `status`, `history`, and `context` views |
| `administrative-mutation` | backend, operator | Operation submission, workflow cancellation and timeouts, participant episode lifecycle, control occurrences, and participant execution control |
| `operator-resolution` | operator | `POST /operations/{operation_id}/resolution` |

Every authenticated route also requires an identity bound to this exact
target. `GET /openapi.json` describes the API and carries no runtime state.
The Go handler supplies no interactive API documentation server.

The core applies further checks after admission:

- Operation readback requires the original actor and authorization scope.
  Another actor gets the same `404` as an unknown operation.
- A control occurrence requires a matching participant/controller binding.
- With a crossing-policy resolver, a participant view requires exactly one
  matching participant/audience binding. OpenRAE commits the API-423 crossing
  before it writes the view.

A read role admits the full snapshot, even when the identity also carries an
audience binding. An identity with bindings but no role is refused on every
route. There is no participant-limited P2 credential.

The handler keeps its route inventory private and fixed.
Use the OpenAPI methods and paths to build your host's proxy allowlist.
The handler and core retain their own authority checks.

## Configure service identities

This Go function requires a host-owned durable P1 control plane and an approved service token.
It constructs an HTTP handler, not a standalone server.
Obtain the token through your deployment's secret channel before calling it.

<!-- example-skip: Requires a host-owned durable control plane and service credential. -->
<!-- example-skip: Requires a host-owned runtime, approved credentials, and authenticated principals. -->
```go
package example

import (
    "github.com/OpenRAE/rae/implementations/go/runtime/control"
    "github.com/OpenRAE/rae/implementations/go/runtime/httpapi"
    "github.com/OpenRAE/rae/implementations/go/runtime/profile"
)

func hostHandler(plane control.ControlPlane, token string) (*httpapi.Handler, error) {
    owner, err := control.OwnerInfo(plane)
    if err != nil {
        return nil, err
    }
    security := httpapi.DefaultSecurity()
    security.BearerTokens = map[string]httpapi.Principal{
        token: {
            Identity: "host-service",
            Roles: []httpapi.Role{httpapi.Backend},
            TargetName: owner.TargetName,
            AudienceSubjects: []httpapi.SubjectBinding{
                {ParticipantAddress: "participant.alice", SubjectRef: "audience:alice-console"},
            },
        },
    }
    return httpapi.New(plane, httpapi.Options{Security: &security, Profile: profile.P2})
}
```

The constructor validates and copies credentials, roles, subject bindings, and limits.
It requires an exact target identity and rejects malformed or oversized identity fields.
The limits remain 256 characters per name or scope entry and 64 scope entries.
A participant address in a binding cannot contain `:`.
Leading or trailing whitespace in a token or identity is refused.
Remove a secret file's trailing newline through its authorized reader before construction.

An unknown bearer token fails with `401`.
It never falls back to proxy headers.
`httpapi.DefaultSecurity()` admits no credential until the host supplies one.
Enable `TrustProxyIdentityHeaders` only behind a proxy that strips caller-supplied identity headers and sets verified ones.

Every transport-admission refusal returns the same body for its status: `401`
is always `unauthorized`, and `403` is always `forbidden`. The specific reason
goes only to the audit log. A malformed request body gets `422` only after the
caller is admitted.

Enable `TrustProxyIdentityHeaders` only behind a proxy that strips
client-supplied identity headers and sets verified ones.
`httpapi.DefaultSecurity()` trusts no token or header.

## Release participant views safely

- Configure a crossing-policy resolver before any participant-facing use.
  Without one, `status`, `history`, and `context` return legacy administrative
  projections. Do not release them to a participant.
- Check the returned participant, episode, and source state cut against your
  selection before release.
- Reauthorize every release, including cached, retried, and replayed results.
  A same-key replay returns the retained view to its original actor only.
- Never turn a snapshot, operation record, history, receipt, or error into a
  participant view by filtering it.

## Bound request bodies

The adapter checks the size of every HTTP request before it routes,
authenticates, or parses it. The check covers every method and path: the
public probes, the API description routes, and paths that match no route.
`Security.MaxRequestBytes` sets the limit. The default is
1,000,000 bytes.

- **Declared length.** A request gets `400` with `invalid content-length` when
  it has more than one `Content-Length` header or a value that is not plain
  digits. A declared length above the limit gets `413` before the adapter reads
  any of the body.
- **Counted bytes.** The adapter counts the body bytes that the Go HTTP server
  delivers, whatever the header says. When a chunk would take the total past
  the limit, the adapter returns `413` with `request too large`. It does not
  keep that chunk or read the rest of the body.
- **Buffering.** The adapter holds an accepted body in memory, up to the limit.
  Then it passes the whole body to the route as one message. A route never sees
  part of a body. The adapter does not stream a body to a route.
- **Disconnects.** If the server reports a disconnect before the adapter has
  read the last chunk of the body, the adapter drops what it has read. No route
  runs, and no response is sent. This can happen even after the client has sent
  the whole body. Once the adapter has read the last chunk, the route runs even
  if the client then leaves. Send each mutation with an `Idempotency-Key`
  header, and reuse it when you retry.
- **Rejections.** Every `400` or `413` from this check has the same body for its
  status and carries `Cache-Control: no-store`. No route runs. The adapter
  audits the rejection as an `anonymous` `http-request-rejected` event. When
  that audit write fails or its queue is full, the response stays the same. The
  log gets a fixed message with no error details.

Your Go HTTP server and proxy own the rest of this boundary:

- Set a proxy body limit no larger than `MaxRequestBytes`.
- Limit header size, request time, idle time, and open connections. The adapter
  sets no time limit on a slow body, and each open request can buffer up to
  `MaxRequestBytes`.
- The server parses HTTP framing, such as chunked bodies and requests that send
  both `Content-Length` and `Transfer-Encoding`. The adapter sees only the
  body bytes that the server passes on.
- After a rejection, the adapter stops reading the body. The server decides
  whether to read and discard the rest or to close the connection.

## Deploy the adapter

- Serve P2 on an administration or service network. Participants must not
  reach its socket.
- End TLS at your proxy. Authenticate service callers there as well.
- Run one owning process. If `WEB_CONCURRENCY` or `UVICORN_WORKERS` is set, its value must be one.
- Keep tokens out of URLs, process arguments, environment dumps, logs, crash
  reports, fixtures, backups, and SDL.
- Every response carries `Cache-Control: no-store`. Do not configure proxy
  caching for this API.
- Scope any host cache by caller or session, run, participant, episode,
  audience, policy, and source revision. Invalidate it when any of them changes.
- Return your own participant-safe errors. Do not forward OpenRAE errors, and do
  not let `403` or `404` reveal whether another participant exists.
- Keep the store directory private. Treat store backups as privileged.

The adapter is one process that owns one store. It provides no high
availability and no operation by several owners or workers. OpenRAE does not
guarantee that a backend effect happens exactly once, and it never replays one.
After a crash, an operation whose effect cannot be established becomes
`INDETERMINATE` and keeps that state.

To resolve it, an operator calls
`POST /operations/{operation_id}/resolution`. That call records a separate,
linked operation and leaves the original unchanged. TLS and proxy correctness
belong to your deployment.

## Add a route to the adapter

For stop, cancellation, independently authorized worker grants and optional
Temporal/PostgreSQL delivery, see [supervised execution](supervised-execution.md).
For authored world effects, explicit OCI configuration and occurrence readback,
see [external inject execution](external-injects.md).

Maintainers add routes to the private inventory before handler construction.
The constructor checks that inventory against the OpenAPI description.
Consumers do not mutate a returned handler or register routes on it.
Keep each route's method, authority, target binding, and domain policy together.
A public probe returns no runtime value.
A stream, callback, or export must authorize every item it releases.

For complete run history and measured result counts, see [experiment records](experiment-records.md).

## Verify and stop the service

Check `/health/live` and `/health/ready` through the approved service path.
Then verify that an unknown token receives `401` and an unauthorized role receives `403`.
Use disposable credentials for refusal checks. Keep their values out of recorded commands and logs.
A successful health probe does not prove participant authorization or native backend readiness.

If startup refuses worker count or invalid configuration, correct the host configuration before retrying.
Do not remove authority checks or bypass the constructor.
Stop admission and drain through the existing runtime owner before shutting down the server.
Closing the service does not destroy native resources.
Reconcile uncertain operations before native cleanup or resource reuse.

Deployment remains unverified without its proxy, identity, network, store, and native-effect evidence.
Read the [Go HTTP API reference](../api/http.md) for the public constructor and transport contracts.
and [participant boundary explanation](../participant-control-explanation.md#keep-four-planes-separate).

## Compose the Go handler

The published Python release remains active until the combined cutover.
The checkout contains the Go adapter in `implementations/go/runtime/httpapi`.
It takes an existing runtime owner and starts no listener.

Use `httpapi.DefaultSecurity()` to obtain settings with no built-in credentials.
Add your approved service credentials and target-bound principals.
Pass those settings and an explicitly selected P1 owner to `httpapi.New`:

Use the complete [`httpapi.New` composition above](#configure-service-identities).


Pass `handler` to your host's existing Go HTTP server.
The host retains listener, TLS, credential, and provider ownership.
Each response uses `Cache-Control: no-store`.
The handler supplies the same OpenAPI description at `/openapi.json`.

After the server stops accepting requests, call `handler.Close()` and check its error.
It drains admitted calls and then closes the supplied runtime.
If draining fails, the runtime remains open so shutdown can be retried.
