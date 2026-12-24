#!/usr/bin/env python3
"""Record the released MCP session responses for bounded protocol inputs."""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
import io
import json
import sys
from pathlib import Path
from typing import Any

from raes_mcp.server import create_server

ROOT = Path(__file__).resolve().parents[1]

TARGET = ROOT / "implementations/go/internal/adapter/mcp/testdata/session.json"
READY = {"jsonrpc": "2.0", "method": "notifications/initialized"}
PING = {"jsonrpc": "2.0", "id": 4, "method": "ping"}
SDL = "name: a"
TOOLS_CALL = "tools/call"
TOOLS_LIST = "tools/list"


def start(version: str = "2025-06-18") -> dict[str, Any]:
    params = {"protocolVersion": version, "capabilities": {}, "clientInfo": {"name": "test", "version": "0"}}
    return {"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": params}


def request(method: str, **params: object) -> dict[str, Any]:
    return {"jsonrpc": "2.0", "id": 3, "method": method, "params": params}


def call(name: str, arguments: object) -> dict[str, Any]:
    return request(TOOLS_CALL, name=name, arguments=arguments)


def _number(text: str) -> str:
    return '{"jsonrpc":"2.0","id":3,"method":"ping","params":{"a":' + text + "}}"


def cases() -> dict[str, list[object]]:
    ready: list[object] = [start(), READY]
    middle = {
        "bad-json": "{bad",
        "blank-line": "",
        "non-finite-number": '{"jsonrpc":"2.0","id":3,"method":"ping","params":{"a":NaN}}',
        "integer-at-limit": _number("9" * 4300),
        "integer-over-limit": _number("9" * 4301),
        "negative-integer-over-limit": _number("[-" + "9" * 4301 + "]"),
        "long-fraction": _number("1." + "9" * 4301),
        "long-exponent-number": _number("9" * 4301 + "e-4300"),
        "long-digit-string": _number('"\\"' + "9" * 4301 + '"'),
        "duplicate-long-integer": _number("9" * 4301 + ',"a":1'),
        "duplicate-member": '{"jsonrpc":"2.0","id":3,"id":5,"method":"ping"}',
        "array": [],
        "missing-version": {"id": 3, "method": "ping"},
        "response": {"jsonrpc": "2.0", "id": 3, "result": {}},
        "id-null": {**PING, "id": None},
        "id-float": {**PING, "id": 1.5},
        "id-boolean": {**PING, "id": True},
        "id-string": {**PING, "id": "a"},
        "null-params": {**PING, "id": 3, "params": None},
        "list-params": {**PING, "id": 3, "method": TOOLS_CALL, "params": []},
        "unknown-notification": {"jsonrpc": "2.0", "method": "unknown"},
        "duplicate-initialize": {**start(), "id": 3},
        "unknown-method": request("unknown"),
        "resource-list": request("resources/list"),
        "call-without-name": request(TOOLS_CALL, arguments={}),
        "call-list-arguments": call("sdl_format", []),
        "call-null-arguments": call("sdl_format", None),
        "call-unknown-tool": call("unknown", {}),
        "call-extra-argument": call("sdl_format", {"sdl_content": SDL, "extra": 1}),
        "call-missing-argument": call("sdl_format", {"extra": 1}),
        "call": call("sdl_format", {"sdl_content": SDL}),
        "tool-list": request(TOOLS_LIST),
    }
    result: dict[str, list[object]] = {name: [*ready, message, PING] for name, message in middle.items()}
    for version in ("2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25", "1999-01-01"):
        result["version-" + version] = [start(version)]
    result.update(
        {
            "ping-before-initialize": [PING],
            "list-before-initialize": [request(TOOLS_LIST)],
            "unknown-before-initialize": [request("unknown")],
            "list-before-ready": [start(), request(TOOLS_LIST)],
            "initialize-without-params": [{"jsonrpc": "2.0", "id": 1, "method": "initialize"}, start()],
        }
    )
    return result


def record(messages: list[object]) -> dict[str, Any]:
    frames = [message if isinstance(message, str) else json.dumps(message) for message in messages]
    sink = io.StringIO()
    create_server().run(stdin=io.BytesIO("".join(frame + "\n" for frame in frames).encode()), stdout=sink)
    return {"frames": frames, "responses": [json.loads(line) for line in sink.getvalue().splitlines()]}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    arguments = parser.parse_args()
    encoded = json.dumps({name: record(messages) for name, messages in cases().items()}, indent=2) + "\n"
    if not arguments.check:
        TARGET.write_text(encoded, encoding="utf-8")
    elif TARGET.read_text(encoding="utf-8") != encoded:
        print("MCP session responses differ from the reference", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
