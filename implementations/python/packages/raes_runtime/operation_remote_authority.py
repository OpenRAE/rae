"""Bounded authenticated worker client for the existing P2 state authority."""

from __future__ import annotations

import contextlib
import http.client
import json
import socket
import ssl
import threading
import time
from dataclasses import dataclass, field
from ipaddress import ip_address
from typing import TYPE_CHECKING, Protocol
from urllib.parse import quote, urlsplit
from uuid import uuid4

from pydantic import JsonValue, SecretStr
from raes_contracts.contracts import BackendOperationControlModel, BackendOperationRequestModel, OperationStatusModel
from raes_contracts.errors import AuthorizationError, InvalidInputError, OperationalError, RaesError
from raes_contracts.operational_logging import get_logger
from raes_contracts.timestamps import WallClock, utc_now

from .control_plane_operation_context import operation_actor_scope
from .control_plane_security import ControlPlaneIdentity, ControlPlaneRole, _require_principal_shape
from .operation_control_budget import ControlDeliveryGrant
from .operation_execution_adapter import LocalExecutionAdapter, require_budget_ms
from .operation_worker_authority import InvocationGrant

if TYPE_CHECKING:
    from raes_contracts.contracts import BackendOperationCapabilitiesModel, BackendOperationResponseModel

    from .operation_temporal import EngineOperationReference
    from .runtime_sequence_reference import RuntimeSequenceReference

_LOGGER = get_logger(__name__)
_REQUEST_DEADLINE = "worker authority request deadline exceeded"


@dataclass(frozen=True, kw_only=True)
class RemoteAuthorityConfiguration:
    base_url: str
    identity: ControlPlaneIdentity
    bearer_token: SecretStr = field(repr=False)
    rpc_budget_ms: int = 2000
    max_response_bytes: int = 1_000_000
    allow_insecure_loopback: bool = False

    def __post_init__(self) -> None:
        url = urlsplit(self.base_url)
        if url.username or url.password or url.query or url.fragment or not url.hostname:
            raise ValueError("worker authority URL is invalid")
        if type(self.allow_insecure_loopback) is not bool:
            raise ValueError("loopback option must be a bool")
        if url.scheme != "https":
            _require_insecure_loopback(url.scheme, url.hostname, self.allow_insecure_loopback)
        self._require_worker_credential()
        require_budget_ms(self.rpc_budget_ms)
        if type(self.max_response_bytes) is not int or not 1 <= self.max_response_bytes <= 1_000_000:
            raise ValueError("worker authority response bound is invalid")

    def _require_worker_credential(self) -> None:
        if not isinstance(self.bearer_token, SecretStr) or not self.bearer_token.get_secret_value():
            raise ValueError("worker authority requires a protected credential")
        _require_principal_shape(self.identity)
        if ControlPlaneRole.BACKEND not in self.identity.roles or self.identity.target_name is None:
            raise ValueError("worker authority requires a target-bound backend identity")


def _require_insecure_loopback(scheme: str, hostname: str, allowed: bool) -> None:
    try:
        loopback = ip_address(hostname).is_loopback
    except ValueError:
        loopback = False
    if scheme != "http" or not allowed or not loopback:
        raise ValueError("worker authority requires HTTPS")


class AuthorityTransport(Protocol):
    """One bounded request; implementations must release resources on failure."""

    def request(
        self, method: str, url: str, *, headers: dict[str, str], body: bytes, timeout: float, max_response_bytes: int
    ) -> tuple[int, bytes]: ...

    def close(self) -> None: ...


class HttpAuthorityTransport:
    """Verified TLS with two concurrent connections and a total request deadline."""

    def __init__(self, *, allow_insecure_loopback: bool = False) -> None:
        self._allow_insecure_loopback = allow_insecure_loopback
        self._slots = threading.BoundedSemaphore(2)
        self._lock = threading.Lock()
        self._connections: set[http.client.HTTPConnection] = set()
        self._closed = False
        self._context = ssl.create_default_context()

    def request(
        self, method: str, url: str, *, headers: dict[str, str], body: bytes, timeout: float, max_response_bytes: int
    ) -> tuple[int, bytes]:
        deadline = time.monotonic() + timeout
        if not self._slots.acquire(timeout=timeout):
            raise OperationalError("worker authority connection deadline exceeded")
        connection = None
        response = None
        active_socket = None

        def interrupt() -> None:
            self._interrupt(connection, active_socket)

        timer = threading.Timer(max(0, deadline - time.monotonic()), interrupt)
        timer.daemon = True
        timer.start()
        try:
            target = urlsplit(url)
            connection = self._connection(url, timeout)
            with self._lock:
                if self._closed:
                    raise OperationalError("worker authority transport is closed")
                self._connections.add(connection)
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise OperationalError("worker authority connection deadline exceeded")
            connection.timeout = remaining
            connection.connect()
            active_socket = connection.sock
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                connection.close()
                raise OperationalError(_REQUEST_DEADLINE)
            connection.timeout = remaining
            if active_socket is not None:
                active_socket.settimeout(remaining)
            # Never reconnect implicitly after the timer closes an expired socket.
            connection.auto_open = 0
            connection.request(
                method,
                target.path or "/",
                body,
                {**headers, **({"Content-Type": "application/json"} if body else {}), "Accept-Encoding": "identity"},
            )
            active_socket = connection.sock
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise OperationalError(_REQUEST_DEADLINE)
            if active_socket is not None:
                active_socket.settimeout(remaining)
            response = connection.getresponse()
            return response.status, self._read_response(connection, response, deadline, max_response_bytes)
        except OSError, http.client.HTTPException, ValueError:
            raise OperationalError("worker authority response could not be established") from None
        finally:
            timer.cancel()
            try:
                self._close_request(response, connection)
            finally:
                with self._lock:
                    self._connections.discard(connection)
                self._slots.release()

    @staticmethod
    def _close_request(
        response: http.client.HTTPResponse | None, connection: http.client.HTTPConnection | None
    ) -> None:
        if response is not None:
            response.close()
        if connection is not None:
            connection.close()

    @staticmethod
    def _interrupt(connection: http.client.HTTPConnection | None, active_socket: socket.socket | None) -> None:
        sock = active_socket or (connection.sock if connection is not None else None)
        if sock is not None:
            with contextlib.suppress(OSError):
                sock.shutdown(socket.SHUT_RDWR)
        if connection is not None:
            connection.close()

    @staticmethod
    def _read_response(
        connection: http.client.HTTPConnection,
        response: http.client.HTTPResponse,
        deadline: float,
        max_response_bytes: int,
    ) -> bytes:
        if response.status != 200:
            raise OperationalError("worker authority request was refused or unavailable")
        if response.getheader("content-encoding", "identity").lower() != "identity":
            raise InvalidInputError("worker authority content encoding is unsupported")
        content = bytearray()
        while True:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise OperationalError(_REQUEST_DEADLINE)
            if connection.sock is not None:
                connection.sock.settimeout(remaining)
            chunk = response.read1(min(65536, max_response_bytes + 1 - len(content)))
            if not chunk:
                break
            content.extend(chunk)
            if len(content) > max_response_bytes:
                raise InvalidInputError("worker authority response exceeds its bound")
        return bytes(content)

    def _connection(self, url: str, timeout: float) -> http.client.HTTPConnection:
        target = urlsplit(url)
        if target.scheme == "https":
            connection = http.client.HTTPSConnection(
                target.hostname, target.port, timeout=timeout, context=self._context
            )
        elif (
            target.scheme == "http"
            and self._allow_insecure_loopback
            and target.hostname
            and ip_address(target.hostname).is_loopback
        ):
            connection = http.client.HTTPConnection(target.hostname, target.port, timeout=timeout)
        else:
            raise InvalidInputError("worker authority requires HTTPS")
        return connection

    def close(self) -> None:
        with self._lock:
            self._closed = True
            for connection in self._connections:
                connection.close()


class RemoteOperationAuthority:
    """Instantiate separately for effect and control workers; no shared pool."""

    def __init__(
        self,
        configuration: RemoteAuthorityConfiguration,
        *,
        transport: AuthorityTransport | None = None,
        wall_clock: WallClock = utc_now,
    ) -> None:
        self.configuration = configuration
        self._wall_clock = wall_clock
        self._transport = (
            transport
            if transport is not None
            else HttpAuthorityTransport(allow_insecure_loopback=configuration.allow_insecure_loopback)
        )
        self._executor = LocalExecutionAdapter(control_capacity=2)

    def _rpc(self, method: str, path: str, payload: JsonValue = None) -> JsonValue:
        def invoke() -> JsonValue:
            status, content = self._transport.request(
                method,
                self.configuration.base_url.rstrip("/") + "/" + path,
                body=b"" if payload is None else json.dumps(payload, separators=(",", ":")).encode(),
                headers={"Authorization": "Bearer " + self.configuration.bearer_token.get_secret_value()},
                timeout=self.configuration.rpc_budget_ms / 1000,
                max_response_bytes=self.configuration.max_response_bytes,
            )
            if status != 200:
                raise OperationalError("worker authority request was refused or unavailable")
            if len(content) > self.configuration.max_response_bytes:
                raise InvalidInputError("worker authority response exceeds its bound")
            return json.loads(content)

        try:
            return self._executor.call("control", invoke, timeout_ms=self.configuration.rpc_budget_ms)
        except Exception as exc:
            # The transport detail can carry endpoint values; keep an unexpected cause in one value-free record.
            if not isinstance(exc, RaesError):
                _LOGGER.exception("worker authority request failed")
            raise OperationalError("worker authority response could not be established") from None

    def advance_runtime(self, reference: RuntimeSequenceReference) -> str:
        """Reconcile a durable state cut; no fresh attempt is implied by redelivery."""
        from .runtime_sequence_reference import RuntimeSequenceReference

        reference = RuntimeSequenceReference.model_validate(reference.model_dump(mode="json"))
        if reference.worker_id != self.configuration.identity.identity:
            raise AuthorizationError("runtime worker reference is forbidden")
        if self.configuration.rpc_budget_ms >= reference.activity_budget_ms:
            # The delivered reference does not give this worker enough budget for one bounded call.
            raise InvalidInputError("runtime activity budget must exceed its bounded authority call")
        return self._rpc("POST", "runtime/progress", reference.model_dump(mode="json"))

    def _path(self, reference: EngineOperationReference, suffix: str = "") -> str:
        if reference.worker_id != self.configuration.identity.identity:
            raise AuthorizationError("worker reference is forbidden")
        return f"operations/{quote(reference.operation_id, safe='')}/invocation{suffix}"

    def get_request(self, reference: EngineOperationReference) -> BackendOperationRequestModel:
        request = BackendOperationRequestModel.model_validate(self._rpc("GET", self._path(reference)))
        reference.require_request(request)
        return request

    def claim(
        self,
        reference: EngineOperationReference,
        capabilities: BackendOperationCapabilitiesModel,
        admission: BackendOperationResponseModel,
    ) -> InvocationGrant:
        request = self.get_request(reference)
        return InvocationGrant.model_validate(
            self._rpc(
                "POST",
                self._path(reference, "/grant"),
                {
                    "binding": request.binding.model_dump(mode="json"),
                    "capabilities": capabilities.model_dump(mode="json"),
                    "admission": admission.model_dump(mode="json"),
                },
            )
        )

    def observation(self, reference: EngineOperationReference) -> ControlDeliveryGrant:
        request = self.get_request(reference)
        actor, scopes = operation_actor_scope(self.configuration.identity)
        identifier = str(uuid4())
        budget = min(reference.control_budget_ms, self.configuration.rpc_budget_ms)
        control = BackendOperationControlModel(
            binding=request.binding,
            request_digest=reference.request_digest,
            control_id=identifier,
            actor_id=actor,
            authorization_scope=scopes,
            action="observe",
            budget={
                "origin_id": f"control:{identifier}",
                "started_at": self._wall_clock().isoformat(),
                "limit_ms": budget,
                "remaining_ms": budget,
            },
        )
        return ControlDeliveryGrant.model_validate(
            self._rpc("POST", self._path(reference, "/observations"), control.model_dump(mode="json"))
        )

    def get_control(self, reference: EngineOperationReference, control_id: str) -> ControlDeliveryGrant:
        return ControlDeliveryGrant.model_validate(
            self._rpc("POST", self._path(reference, "/controls/" + quote(control_id, safe="")))
        )

    def publish(self, reference: EngineOperationReference, response: BackendOperationResponseModel) -> str:
        return OperationStatusModel.model_validate(
            self._rpc("POST", self._path(reference, "/responses"), response.model_dump(mode="json"))
        ).state.value

    def indeterminate(self, reference: EngineOperationReference) -> str:
        request = self.get_request(reference)
        return OperationStatusModel.model_validate(
            self._rpc("POST", self._path(reference, "/indeterminate"), request.binding.model_dump(mode="json"))
        ).state.value

    def close(self, *, timeout_ms: int = 2000) -> bool:
        if not self._executor.drain(timeout_ms=timeout_ms):
            return False
        self._transport.close()
        return self._executor.close(timeout_ms=timeout_ms)
