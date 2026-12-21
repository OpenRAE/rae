"""Bounded stdio transcripts for the SDK-free MCP server."""

import io
import json

import pytest
from raes_mcp.stdio import StdioServer


def transcript(messages, *, limit=1_000_000):
    server = StdioServer(name="probe", instructions="probe", max_message_bytes=limit)

    @server.tool()
    def echo(value: str) -> str:
        return value

    source = io.BytesIO(b"".join(json.dumps(m).encode() + b"\n" for m in messages))
    sink = io.StringIO()
    server.run(stdin=source, stdout=sink)
    return [json.loads(line) for line in sink.getvalue().splitlines()]


def request(method, params=None, identifier=1):
    return {"jsonrpc": "2.0", "id": identifier, "method": method, "params": params or {}}


def ready():
    return [
        request(
            "initialize",
            {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "probe", "version": "1"}},
        ),
        {"jsonrpc": "2.0", "method": "notifications/initialized"},
    ]


def test_initialize_notification_ping_list_call():
    replies = transcript(
        ready()
        + [
            request("ping"),
            request("tools/list"),
            request("tools/call", {"name": "echo", "arguments": {"value": "hello"}}),
        ]
    )
    assert len(replies) == 4
    assert replies[0]["result"]["protocolVersion"] == "2025-06-18"
    assert replies[1]["result"] == {}
    assert replies[2]["result"]["tools"][0]["inputSchema"]["required"] == ["value"]
    assert replies[3]["result"]["content"] == [{"type": "text", "text": "hello"}]


@pytest.mark.parametrize("method,code", [("tools/list", -32002), ("unknown", -32601)])
def test_premature_and_unknown(method, code):
    messages = [request(method)] if method == "tools/list" else ready() + [request(method)]
    assert transcript(messages)[-1]["error"]["code"] == code


@pytest.mark.parametrize("identifier", [None, True, [], {}])
def test_invalid_ids(identifier):
    assert transcript([request("ping", identifier=identifier)])[0]["error"]["code"] == -32600


def test_negotiation_and_safe_argument_error():
    messages = ready()
    messages[0]["params"]["protocolVersion"] = "future"
    replies = transcript(
        messages + [request("tools/call", {"name": "echo", "arguments": {"value": {"secret-marker": 42}}})]
    )
    assert replies[0]["result"]["protocolVersion"] == "2025-11-25"
    assert replies[-1]["result"]["isError"] is True
    assert "value: expected string (string_type)" in replies[-1]["result"]["content"][0]["text"]
    assert "secret-marker" not in json.dumps(replies)


def test_oversize_frame_stops_without_reading_remainder():
    assert transcript([request("ping", {"oversize": "x" * 500})], limit=128)[0]["error"]["code"] == -32700


@pytest.mark.parametrize(
    "frame,code",
    [
        (b"not-json\n", -32700),
        (b"\xff\n", -32700),
        (b"[]\n", -32600),
        (b'{"jsonrpc":"1.0","id":1,"method":"ping"}\n', -32600),
    ],
)
def test_invalid_frames(frame, code):
    server = StdioServer(name="probe")
    output = io.StringIO()
    server.run(stdin=io.BytesIO(frame), stdout=output)
    assert json.loads(output.getvalue())["error"]["code"] == code


@pytest.mark.parametrize("params", [[], "private-marker", None])
def test_invalid_parameters(params):
    message = request("tools/call")
    message["params"] = params
    replies = transcript(ready() + [message])
    assert replies[-1]["error"]["code"] == -32602
    assert "private-marker" not in json.dumps(replies)


def test_initialized_notification_is_required():
    messages = ready()[:1] + [request("tools/call", {"name": "echo", "arguments": {"value": "hello"}})]
    assert transcript(messages)[-1]["error"]["code"] == -32002


def test_structured_results_and_stdout_are_preserved(capsys):
    server = StdioServer(name="probe")

    @server.tool()
    def noisy() -> dict:
        print("diagnostic")
        return {"result": 42}

    output = io.StringIO()
    messages = ready() + [request("tools/call", {"name": "noisy"})]
    server.run(stdin=io.BytesIO(b"".join(json.dumps(m).encode() + b"\n" for m in messages)), stdout=output)
    result = json.loads(output.getvalue().splitlines()[-1])["result"]
    assert result["structuredContent"] == {"result": 42}
    assert json.loads(result["content"][0]["text"]) == {"result": 42}
    assert "diagnostic" not in output.getvalue()
    assert "diagnostic" in capsys.readouterr().err


def test_console_without_checkout_in_closure_environment(tmp_path):
    import subprocess
    import sys
    from pathlib import Path

    from tools.python_closure_profiles import closure_environment, load_python_closure_profile

    root = Path(__file__).resolve().parents[3]
    profile = load_python_closure_profile(root, "public-linux-x86_64-cp314-all-extras")
    environment = closure_environment(
        profile, context_id=profile.acquisition_context_ids[0], home=tmp_path, cache_dir=tmp_path / "cache"
    )
    # Simulate installed files with no checkout marker, including on hosts whose
    # temporary-directory ancestors contain a synthetic .git marker.
    script = """from pathlib import Path
original = Path.exists
def exists(path):
    return False if path.name in {".git", ".ground-control.yaml"} else original(path)
Path.exists = exists
import runpy
import sys
runpy.run_path(str(Path(sys.executable).parent / "raes-mcp"), run_name="__main__")
"""
    messages = ready() + [request("tools/call", {"name": "sdl_overview", "arguments": {}}, identifier=2)]
    result = subprocess.run(
        [sys.executable, "-c", script],
        input="\n".join(map(json.dumps, messages)) + "\n",
        text=True,
        capture_output=True,
        cwd=tmp_path,
        env=environment,
        timeout=30,
    )
    assert result.returncode == 0, result.stderr
    replies = [json.loads(line) for line in result.stdout.splitlines()]
    assert replies[0]["id"] == 1
    assert replies[1]["id"] == 2
    assert not replies[1]["result"]["isError"]
    assert replies[1]["result"]["content"][0]["text"]
