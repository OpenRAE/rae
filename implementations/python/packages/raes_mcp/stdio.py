"""Bounded JSON-RPC stdio transport and typed MCP tool registry."""

from __future__ import annotations

import asyncio
import contextlib
import inspect
import json
import sys
from collections.abc import Callable, Mapping
from dataclasses import dataclass
from typing import Any, BinaryIO, Literal, TextIO, get_type_hints

from pydantic import BaseModel, ConfigDict, ValidationError, create_model
from raes_contracts.errors import InvalidInputError, OperationalError
from raes_contracts.operational_logging import get_logger
from raes_contracts.project_resources import ProjectResourceUnavailableError


class ToolError(OperationalError):
    """A safe tool failure suitable for the client."""


class ContentBlock(BaseModel):
    type: Literal["text"] = "text"
    text: str


type ToolResult = tuple[list[ContentBlock], dict[str, Any] | None]


class ToolDescription(BaseModel):
    name: str
    description: str
    inputSchema: dict[str, Any]


@dataclass
class RegisteredTool:
    name: str
    description: str
    function: Callable[..., object]
    model: type[BaseModel]
    parameters: dict[str, Any]


_INVALID_PARAMS = "Invalid params"
_UNTYPED_EXPECTATION = "a value matching the tool input schema"
_UNMATCHED_ARGUMENTS = "arguments do not match the tool input schema"
_LOGGER = get_logger(__name__)
_INTERNAL_TOOL_ERROR = "the tool failed with an internal error; the server log records the failure"


def _expected_type(schema: Mapping[str, Any]) -> str:
    """Render the expected type of one argument from the tool's static input schema."""
    members = schema.get("anyOf") or schema.get("oneOf") or ()
    declared = schema.get("type") or [_expected_type(member) for member in members]
    names = [declared] if isinstance(declared, str) else list(dict.fromkeys(map(str, declared)))
    return " or ".join(names) or _UNTYPED_EXPECTATION


def _argument_error_message(tool: RegisteredTool, error: ValidationError) -> str:
    """Name each rejected argument and its expected type, never its value.

    Only the top-level location (a declared parameter name or alias) and the
    pydantic error code are used; pydantic messages and nested locations can
    carry client-supplied text, so they are dropped.
    """
    properties = tool.parameters.get("properties", {})
    kinds: dict[str, dict[str, None]] = {}
    for detail in error.errors(include_url=False, include_context=False, include_input=False):
        kinds.setdefault(str(next(iter(detail["loc"]), "")), {})[detail["type"]] = None
    lines = [
        f"{field}: expected {_expected_type(schema)} ({', '.join(kinds[field])})"
        for field, schema in properties.items()
        if field in kinds
    ]
    return f"Invalid arguments for tool {tool.name}: " + ("; ".join(lines) or _UNMATCHED_ARGUMENTS)


class StdioServer:
    """Serve the MCP tools capability over one UTF-8 JSON object per line."""

    VERSIONS = ("2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25")

    def __init__(self, *, name: str, instructions: str = "", max_message_bytes: int = 1_000_000) -> None:
        if type(max_message_bytes) is not int or max_message_bytes < 1:
            raise ValueError("invalid message bound")
        self.name = name
        self.instructions = instructions
        self.max_message_bytes = max_message_bytes
        self._tools: dict[str, RegisteredTool] = {}

    def tool(
        self, *, name: str | None = None, description: str | None = None
    ) -> Callable[[Callable[..., object]], Callable[..., object]]:
        def register(function: Callable[..., object]) -> Callable[..., object]:
            self.add_tool(function, name=name, description=description)
            return function

        return register

    def add_tool(
        self, function: Callable[..., object], *, name: str | None = None, description: str | None = None
    ) -> None:
        name = name or function.__name__
        hints = get_type_hints(function)
        fields = {
            key: (hints.get(key, Any), ... if parameter.default is inspect.Parameter.empty else parameter.default)
            for key, parameter in inspect.signature(function).parameters.items()
        }
        model = create_model(name + "Arguments", __config__=ConfigDict(extra="forbid"), **fields)
        self._tools[name] = RegisteredTool(
            name, description or inspect.getdoc(function) or "", function, model, model.model_json_schema()
        )

    async def list_tools(self) -> list[ToolDescription]:
        await asyncio.sleep(0)
        return [
            ToolDescription(name=t.name, description=t.description, inputSchema=t.parameters)
            for t in self._tools.values()
        ]

    async def call_tool(self, name: str, arguments: dict[str, Any]) -> ToolResult:
        tool = self._tools.get(name)
        if tool is None:
            raise ToolError("Unknown tool: " + name)
        try:
            validated = tool.model.model_validate(arguments)
        except ValidationError as error:
            raise ToolError(_argument_error_message(tool, error)) from None
        try:
            with contextlib.redirect_stdout(sys.stderr):
                result = tool.function(**{key: getattr(validated, key) for key in tool.model.model_fields})
                if inspect.isawaitable(result):
                    result = await result
        except ToolError:
            raise
        except ProjectResourceUnavailableError as error:
            raise ToolError(str(error)) from None
        except Exception:
            _LOGGER.exception("MCP tool %s stopped after an unexpected error", tool.name)
            raise ToolError(_INTERNAL_TOOL_ERROR) from None
        structured = result if isinstance(result, dict) else None
        text = result if isinstance(result, str) else json.dumps(result, default=str)
        return [ContentBlock(text=text)], structured

    async def _dispatch(self, message: object, state: list[str]) -> dict[str, Any] | None:
        identifier = message.get("id") if isinstance(message, dict) else None
        try:
            self._validate_message(message, identifier)
            notification = "id" not in message
            params = message.get("params", {})
            if not isinstance(params, dict):
                if notification:
                    return None
                raise _RpcError(-32602, _INVALID_PARAMS)
            if notification:
                if message["method"] == "notifications/initialized" and state[0] == "initializing":
                    state[0] = "ready"
                return None
            result = await self._request_result(message["method"], params, state)
            response = {"jsonrpc": "2.0", "id": identifier, "result": result}
        except _RpcError as exc:
            response = {
                "jsonrpc": "2.0",
                "id": identifier if type(identifier) in (str, int) else None,
                "error": {"code": exc.code, "message": str(exc)},
            }
        return response

    @staticmethod
    def _validate_message(message: object, identifier: object) -> None:
        if (
            not isinstance(message, dict)
            or message.get("jsonrpc") != "2.0"
            or not isinstance(message.get("method"), str)
        ):
            raise _RpcError(-32600, "Invalid Request")
        if "id" in message and type(identifier) not in (str, int):
            raise _RpcError(-32600, "Invalid Request")

    def _initialize(self, params: dict[str, Any], state: list[str]) -> dict[str, Any]:
        if (
            state[0] != "new"
            or not isinstance(params.get("protocolVersion"), str)
            or not isinstance(params.get("capabilities"), dict)
            or not isinstance(params.get("clientInfo"), dict)
        ):
            raise _RpcError(-32602, _INVALID_PARAMS)
        state[0] = "initializing"
        version = params["protocolVersion"]
        return {
            "protocolVersion": version if version in self.VERSIONS else self.VERSIONS[-1],
            "capabilities": {"tools": {"listChanged": False}},
            "serverInfo": {"name": self.name, "version": "1"},
            "instructions": self.instructions,
        }

    async def _request_result(self, method: str, params: dict[str, Any], state: list[str]) -> dict[str, Any]:
        if method == "initialize":
            result = self._initialize(params, state)
        elif method == "ping":
            result = {}
        else:
            if method not in ("tools/list", "tools/call"):
                raise _RpcError(-32601, "Method not found")
            if state[0] != "ready":
                raise _RpcError(-32002, "Server not initialized")
            if method == "tools/list":
                result = {"tools": [tool.model_dump() for tool in await self.list_tools()]}
            else:
                result = await self._call_result(params)
        return result

    async def _call_result(self, params: dict[str, Any]) -> dict[str, Any]:
        if not isinstance(params.get("name"), str) or not isinstance(params.get("arguments", {}), dict):
            raise _RpcError(-32602, _INVALID_PARAMS)
        try:
            content, structured = await self.call_tool(params["name"], params.get("arguments", {}))
            result = {"content": [block.model_dump() for block in content], "isError": False}
            if structured is not None:
                result["structuredContent"] = structured
        except ToolError as exc:
            result = {"content": [{"type": "text", "text": str(exc)}], "isError": True}
        return result

    def run(self, *, stdin: BinaryIO | None = None, stdout: TextIO | None = None) -> None:
        source = stdin if stdin is not None else sys.stdin.buffer
        sink = stdout if stdout is not None else sys.stdout
        state = ["new"]
        while line := source.readline(self.max_message_bytes + 1):
            oversized = len(line) > self.max_message_bytes
            try:
                if oversized:
                    raise ValueError("frame exceeds bound")
                message = json.loads(line, parse_constant=_reject_constant)
                response = asyncio.run(self._dispatch(message, state))
            except ValueError, RecursionError:
                response = {"jsonrpc": "2.0", "id": None, "error": {"code": -32700, "message": "Parse error"}}
            if response is not None:
                sink.write(json.dumps(response, ensure_ascii=True) + "\n")
                sink.flush()
            if oversized:
                break


def _reject_constant(value: str) -> None:
    raise ValueError("non-finite JSON number")


class _RpcError(InvalidInputError):
    def __init__(self, code: int, message: str) -> None:
        super().__init__(message)
        self.code = code
