"""Bounded JSON-RPC stdio transport and typed MCP tool registry."""

from __future__ import annotations

import asyncio
import contextlib
import inspect
import json
import sys
from collections.abc import Mapping
from dataclasses import dataclass
from typing import Any, Literal, get_type_hints

from pydantic import BaseModel, ConfigDict, ValidationError, create_model
from raes_contracts.errors import OperationalError
from raes_contracts.operational_logging import get_logger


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
    function: Any
    model: type[BaseModel]
    parameters: dict[str, Any]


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

    def __init__(self, *, name: str, instructions: str = "", max_message_bytes: int = 1_000_000):
        if type(max_message_bytes) is not int or max_message_bytes < 1:
            raise ValueError("invalid message bound")
        self.name = name
        self.instructions = instructions
        self.max_message_bytes = max_message_bytes
        self._tools: dict[str, RegisteredTool] = {}

    def tool(self, *, name: str | None = None, description: str | None = None):
        def register(function):
            self.add_tool(function, name=name, description=description)
            return function

        return register

    def add_tool(self, function, *, name=None, description=None):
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
        except Exception:
            _LOGGER.exception("MCP tool %s stopped after an unexpected error", tool.name)
            raise ToolError(_INTERNAL_TOOL_ERROR) from None
        structured = result if isinstance(result, dict) else None
        text = result if isinstance(result, str) else json.dumps(result, default=str)
        return [ContentBlock(text=text)], structured

    async def _dispatch(self, message, state):
        identifier = message.get("id") if isinstance(message, dict) else None

        def error(code, text):
            return {
                "jsonrpc": "2.0",
                "id": identifier if type(identifier) in (str, int) else None,
                "error": {"code": code, "message": text},
            }

        if (
            not isinstance(message, dict)
            or message.get("jsonrpc") != "2.0"
            or not isinstance(message.get("method"), str)
        ):
            return error(-32600, "Invalid Request")
        notification = "id" not in message
        if not notification and type(identifier) not in (str, int):
            return error(-32600, "Invalid Request")
        method = message["method"]
        params = message.get("params", {})
        if not isinstance(params, dict):
            return None if notification else error(-32602, "Invalid params")
        if notification:
            if method == "notifications/initialized" and state[0] == "initializing":
                state[0] = "ready"
            return None
        if method == "initialize":
            if (
                state[0] != "new"
                or not isinstance(params.get("protocolVersion"), str)
                or not isinstance(params.get("capabilities"), dict)
                or not isinstance(params.get("clientInfo"), dict)
            ):
                return error(-32602, "Invalid params")
            state[0] = "initializing"
            version = params["protocolVersion"]
            result = {
                "protocolVersion": version if version in self.VERSIONS else self.VERSIONS[-1],
                "capabilities": {"tools": {"listChanged": False}},
                "serverInfo": {"name": self.name, "version": "1"},
                "instructions": self.instructions,
            }
        elif method == "ping":
            result = {}
        elif method not in ("tools/list", "tools/call"):
            return error(-32601, "Method not found")
        elif state[0] != "ready":
            return error(-32002, "Server not initialized")
        elif method == "tools/list":
            result = {"tools": [tool.model_dump() for tool in await self.list_tools()]}
        else:
            if not isinstance(params.get("name"), str) or not isinstance(params.get("arguments", {}), dict):
                return error(-32602, "Invalid params")
            try:
                content, structured = await self.call_tool(params["name"], params.get("arguments", {}))
                result = {"content": [block.model_dump() for block in content], "isError": False}
                if structured is not None:
                    result["structuredContent"] = structured
            except ToolError as exc:
                result = {"content": [{"type": "text", "text": str(exc)}], "isError": True}
        return {"jsonrpc": "2.0", "id": identifier, "result": result}

    def run(self, *, stdin=None, stdout=None):
        source = stdin if stdin is not None else sys.stdin.buffer
        sink = stdout if stdout is not None else sys.stdout
        state = ["new"]
        while line := source.readline(self.max_message_bytes + 1):
            oversized = len(line) > self.max_message_bytes
            try:
                if oversized:
                    raise ValueError("frame exceeds bound")
                message = json.loads(line, parse_constant=lambda _: (_ for _ in ()).throw(ValueError()))
                response = asyncio.run(self._dispatch(message, state))
            except ValueError, UnicodeError, RecursionError:
                response = {"jsonrpc": "2.0", "id": None, "error": {"code": -32700, "message": "Parse error"}}
            if response is not None:
                sink.write(json.dumps(response, ensure_ascii=True) + "\n")
                sink.flush()
            if oversized:
                break
