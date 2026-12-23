#!/usr/bin/env python3
"""Record reference language and inspection results beyond the corpus requests.

The parity corpus calls each language and inspection tool with few argument
values: completions at the root, references to one bare symbol, edits of the
name, and the element nodes.web. For the corpus inputs and for documents from
the reference relationship tests, this recorder calls the reference tools with
bounded argument matrices: each reference cursor, each qualified symbol, an
edit matrix, each section element and filter, and each section check.
--check compares without writing.
"""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
import asyncio
import gzip
import json
import sys
from collections.abc import Iterator
from functools import lru_cache
from itertools import chain, islice
from pathlib import Path
from typing import Any

import yaml
from raes.language_service import (
    _completion_target_section,
    language_completions,
    language_references,
)
from raes_mcp.server import create_server
from raes_mcp.stdio import StdioServer
from raes_mcp.tools.operation_support import json_response

from tools.parity_storage import read_blob
from tools.parity_support import json_output, machine_text

ROOT = Path(__file__).resolve().parents[1]

PARITY = ROOT / "implementations/go/internal/parity"
CASES = PARITY / "testdata/cases/mcp"
OUTPUT = PARITY / "language-vectors.json.gz"
# Documents that the reference relationship-candidate tests build, and the cursors they ask about.
INPUTS = PARITY / "language-inputs"
TEST_CURSORS = (
    "/relationships/pair/target",
    "/relationships/probe/source",
    "/relationships/probe/target",
    "/relationships/supervises/participant/scope_refs",
    "/relationships/supervises/participant/scope_refs/0",
    "/relationships/supervises/participant/scope_refs/" + "9" * 5000,
    "/relationships/link/participant/source_action_refs",
    "/relationships/link/participant/scope_refs",
    "/relationships/link/participant/authority_basis_refs",
)
ARGUMENTS = "arguments.json"
DIGEST_PREFIX = "sha256:"


def corpus_inputs(tool: str) -> Iterator[tuple[str, str]]:
    """Yield the name and SDL text of each corpus case of a tool, in file order."""
    for path in sorted((CASES / tool).glob("*.json")):
        case = json.loads(path.read_bytes())
        identity = case["files"][ARGUMENTS]
        if not identity.startswith(DIGEST_PREFIX):
            raise ValueError("a corpus argument file has no sha256 identity")
        arguments = json.loads(read_blob(PARITY / "testdata", identity.removeprefix(DIGEST_PREFIX)))
        content = arguments.get("sdl_content")
        if isinstance(content, str):
            yield case["name"], content


MAX_DEPTH = 12
MAX_POINTERS = 20_000


def plain_token(key: object) -> bool:
    """Return whether a mapping key is a pointer token that needs no escape."""
    return isinstance(key, str) and "/" not in key and "~" not in key


def children(value: object, tokens: list[str]) -> list[tuple[object, list[str]]]:
    """Return each child of a node with its pointer tokens, in authored order."""
    if isinstance(value, dict):
        return [(child, [*tokens, key]) for key, child in value.items() if plain_token(key)]
    if isinstance(value, list):
        return [(child, [*tokens, str(index)]) for index, child in enumerate(value)]
    return []


def pointers(value: object, tokens: list[str], path: tuple[int, ...] = ()) -> Iterator[list[str]]:
    """Yield the pointer of each authored node to a fixed depth.

    Keys that need escapes are skipped. An alias cycle stops at its first repeat.
    """
    if tokens:
        yield tokens
    if len(tokens) < MAX_DEPTH and id(value) not in path:
        for child, child_tokens in children(value, tokens):
            yield from pointers(child, child_tokens, (*path, id(value)))


# Edit inputs: small corpus edit documents, one for each set of top-level keys.
MAX_EDIT_INPUT_BYTES = 6_000
MAX_EDIT_INPUTS = 20
EDIT_VALUES = ('"edited"', '{"b": 1, "a": [1, 2.5, true, null]}', "not json")
NAME_POINTER = "/name"


def first_list(value: object, tokens: list[str]) -> tuple[list[str], list[object]] | None:
    """Return the tokens and items of the first sequence in authored order."""
    if isinstance(value, list):
        return tokens, value
    for child, child_tokens in children(value, tokens) if isinstance(value, dict) else []:
        found = first_list(child, child_tokens)
        if found is not None:
            return found
    return None


def edits(data: dict[str, Any]) -> list[tuple[str, str, str]]:
    """Return the edit matrix of one document as (operation, pointer, value_json)."""
    matrix = [("set", "/description", value) for value in EDIT_VALUES]
    matrix += [
        ("delete", "/description", "null"),
        ("append", NAME_POINTER, '"x"'),
        ("set", "/missing/child", "1"),
        ("bogus", NAME_POINTER, '"x"'),
        (" Set ", NAME_POINTER, '"y"'),
        ("set", "name", '"x"'),
        ("delete", "", "null"),
    ]
    sections = [key for key, value in data.items() if isinstance(value, dict) and value]
    if sections:
        entry = next(iter(data[sections[0]]))
        if plain_token(entry):
            matrix.append(("delete", f"/{sections[0]}/{entry}", "null"))
    found = first_list(data, [])
    if found and found[0]:
        tokens, items = found
        pointer = "/" + "/".join(tokens)
        size = len(items)
        matrix += [
            ("append", pointer, '"x"'),
            ("set", f"{pointer}/{size}", '"x"'),
            ("set", f"{pointer}/99", '"x"'),
            ("delete", f"{pointer}/0", "null"),
            ("set", f"{pointer}/-", '"x"'),
        ]
    return matrix


def edit_inputs() -> Iterator[tuple[str, str, dict[str, Any]]]:
    """Yield small corpus edit inputs, one for each set of top-level keys."""
    shapes: set[frozenset[str]] = set()
    for name, content in corpus_inputs("sdl_apply_edit"):
        if len(shapes) >= MAX_EDIT_INPUTS or len(content.encode()) > MAX_EDIT_INPUT_BYTES:
            continue
        try:
            data = yaml.safe_load(content)
        except yaml.YAMLError:
            continue
        if not isinstance(data, dict) or frozenset(map(str, data)) in shapes:
            continue
        shapes.add(frozenset(map(str, data)))
        yield name, content, data


@lru_cache(maxsize=1)
def mcp_server() -> StdioServer:
    return create_server()


def tool_result(tool: str, arguments: dict[str, Any]) -> object:
    """Return the machine form of the tool text, as the corpus recorder does.

    A prose refusal that parses as YAML is free text, not machine data
    (decision maintainer-1786-2026-11-29), so its Go form is null.
    """
    blocks, _structured = asyncio.run(mcp_server().call_tool(tool, arguments))
    text = blocks[0].text
    machine = machine_text(text)
    return None if text.startswith("PARSE ERROR") and isinstance(machine, dict) else machine


def section_names(data: dict[str, Any]) -> list[str]:
    """Return the top-level keys that hold a mapping or a sequence, in authored order."""
    return [str(key) for key, value in data.items() if isinstance(value, dict | list)]


def element_names(data: dict[str, Any]) -> list[str]:
    """Return the qualified and bare name of the first entry of each section, and a missing name."""
    names = ["missing.entry"]
    for section in section_names(data):
        entries = data[section]
        first = next(iter(entries), None) if isinstance(entries, dict) else None
        if isinstance(first, str):
            names += [name for name in (f"{section}.{first}", first) if name not in names]
    return names


MAX_SECTION_INPUTS = 10


def section_checks(data: dict[str, Any]) -> list[dict[str, str]]:
    """Return a check of each mapping section with its context, a broken section and an unreadable context."""
    checks = []
    for section in section_names(data):
        if isinstance(data[section], dict):
            context = {key: value for key, value in data.items() if key != section}
            checks.append(
                {
                    "section": section,
                    "section_yaml": yaml.safe_dump(data[section]),
                    "context_yaml": yaml.safe_dump(context),
                }
            )
    if checks:
        broken = yaml.safe_dump({"broken-entry": {"unknown_field": 1}})
        checks.append({"section": checks[0]["section"], "section_yaml": broken, "context_yaml": ""})
        checks.append(
            {"section": checks[0]["section"], "section_yaml": checks[0]["section_yaml"], "context_yaml": "{{"}
        )
    return checks


def edit_calls() -> Iterator[tuple[str, str, dict[str, str]]]:
    """Yield the edit matrix of each edit input."""
    for name, _content, data in edit_inputs():
        for operation, pointer, value_json in edits(data):
            yield "sdl_apply_edit", name, {"operation": operation, "pointer": pointer, "value_json": value_json}


def element_calls() -> Iterator[tuple[str, str, dict[str, str]]]:
    """Yield an element request for each element name of each element input."""
    for name, content in corpus_inputs("sdl_get_element"):
        data = loaded(content)
        for element in element_names(data) if data is not None else []:
            yield "sdl_get_element", name, {"element_name": element}


def list_calls() -> Iterator[tuple[str, str, dict[str, str]]]:
    """Yield a listing for each section of each listing input, and for a missing section."""
    for name, content in corpus_inputs("sdl_list_elements"):
        data = loaded(content)
        for section in [*section_names(data), "missing"] if data is not None else []:
            yield "sdl_list_elements", name, {"section": section}


def section_calls() -> Iterator[tuple[str, str, dict[str, str]]]:
    """Yield the section checks of the first element inputs that load."""
    documents = [data for _name, content in corpus_inputs("sdl_get_element") if (data := loaded(content)) is not None]
    for data in documents[:MAX_SECTION_INPUTS]:
        for check in section_checks(data):
            yield "sdl_validate_section", "", check


def tool_calls() -> Iterator[tuple[str, str, dict[str, str]]]:
    """Yield (tool, corpus case, replaced arguments) for each recorded tool call."""
    return chain(edit_calls(), element_calls(), list_calls(), section_calls())


def loaded(content: str) -> dict[str, Any] | None:
    """Return the YAML mapping of a document, or None."""
    try:
        data = yaml.safe_load(content)
    except yaml.YAMLError:
        return None
    return data if isinstance(data, dict) else None


# Tools whose corpus inputs supply the sdl_content of tool calls.
TOOLS = ("sdl_apply_edit", "sdl_get_element", "sdl_list_elements")
RELATIONSHIP_FIELDS = frozenset({"description", "properties", "source", "target", "type"})


def relationship_kind(data: dict[str, Any], name: str) -> str:
    """Return the type and detail fields of a relationship."""
    entries = data.get("relationships")
    entry = entries.get(name) if isinstance(entries, dict) else None
    if not isinstance(entry, dict):
        return "#"
    details = sorted(str(field) for field in entry if field not in RELATIONSHIP_FIELDS)
    return f"{entry.get('type')}:{','.join(details)}"


def cursor_shape(data: dict[str, Any], tokens: list[str]) -> tuple[str, ...]:
    """Return the shape of a cursor.

    List positions and entry names do not change the code path. A relationship
    keeps its type and detail fields, because they select the candidates.
    """
    relationship = tokens[0] == "relationships"
    return tuple(
        relationship_kind(data, token)
        if position == 1 and relationship
        else "#"
        if token.isdecimal() or position == 1
        else token
        for position, token in enumerate(tokens)
    )


def is_reference(data: dict[str, Any], tokens: list[str]) -> bool:
    """Return whether the completion context of a cursor is a reference."""
    reference = tokens[:-1] if tokens[-1].isdecimal() else tokens
    return _completion_target_section(reference, data) is not None


def reference_cursors(
    content: str,
    shapes: set[tuple[str, ...]] | None = None,
    relationship_shapes: set[tuple[str, ...]] | None = None,
) -> list[str]:
    """Return one cursor for each new shape whose completion context is a reference.

    Shared shapes deduplicate cursors across documents. Shared relationship
    shapes deduplicate only the relationship cursors across documents. A
    document with more than MAX_POINTERS nodes has no cursors.
    """
    data = loaded(content)
    candidates = list(islice(pointers(data, []), MAX_POINTERS + 1)) if data is not None else []
    if data is None or len(candidates) > MAX_POINTERS:
        return []
    shapes = set() if shapes is None else shapes
    relationship_shapes = shapes if relationship_shapes is None else relationship_shapes
    cursors = []
    for tokens in (tokens for tokens in candidates if is_reference(data, tokens)):
        seen = relationship_shapes if tokens[0] == "relationships" else shapes
        shape = cursor_shape(data, tokens)
        if shape not in seen:
            seen.add(shape)
            cursors.append("/" + "/".join(tokens))
    return cursors


def declared_symbols(content: str) -> list[str]:
    """Return the qualified symbol of the first entry of each section, in authored order."""
    data = loaded(content)
    symbols: list[str] = []
    for section, entries in data.items() if data is not None else []:
        if isinstance(section, str) and isinstance(entries, dict):
            # One symbol for each section: the entry name does not change the code path.
            names = [name for name in entries if isinstance(name, str)]
            symbols += [f"{section}.{names[0]}"] if names else []
    return symbols


class Results:
    """Distinct results, each stored once in first-use order."""

    def __init__(self) -> None:
        self.encoded: dict[str, int] = {}

    def index(self, result: dict[str, Any]) -> int:
        """Store the machine form of the tool text, as the corpus recorder does."""
        return self.machine(json_output(json_response(result)))

    def machine(self, machine: object) -> int:
        """Store a machine result."""
        encoded = json.dumps(machine, ensure_ascii=True, sort_keys=True)
        return self.encoded.setdefault(encoded, len(self.encoded))


def completion_vectors(results: Results) -> list[dict[str, Any]]:
    """Return the completion vectors of the corpus inputs and of the input documents."""
    completions: list[dict[str, Any]] = []
    # A relationship kind and field select the same candidate rules in every document.
    relationship_shapes: set[tuple[str, ...]] = set()
    for name, content in corpus_inputs("sdl_completions"):
        for cursor in reference_cursors(content, relationship_shapes=relationship_shapes):
            result = language_completions(content, cursor_path=cursor)
            if str(result.get("context", "")).startswith("reference:"):
                completions.append({"case": name, "cursor": cursor, "result": results.index(result)})
    # The input documents share most entries, so their cursor shapes are shared too.
    shapes: set[tuple[str, ...]] = set()
    for path in sorted(INPUTS.glob("*.yaml")):
        content = path.read_text()
        cursors = reference_cursors(content, shapes)
        cursors += [cursor for cursor in TEST_CURSORS if cursor not in cursors]
        for cursor in cursors:
            result = language_completions(content, cursor_path=cursor)
            completions.append({"cursor": cursor, "input": path.name, "result": results.index(result)})
    return completions


def reference_vectors(results: Results) -> list[dict[str, Any]]:
    """Return the reference lookup vectors of the corpus reference inputs."""
    references: list[dict[str, Any]] = []
    for name, content in corpus_inputs("sdl_references"):
        for symbol in declared_symbols(content):
            result = language_references(content, symbol)
            references.append({"case": name, "symbol": symbol, "result": results.index(result)})
    return references


def call_vectors(results: Results) -> list[dict[str, Any]]:
    """Return the tool call vectors."""
    calls: list[dict[str, Any]] = []
    contents = {name: content for tool in TOOLS for name, content in corpus_inputs(tool)}
    for tool, name, replaced in tool_calls():
        arguments = {"sdl_content": contents[name], **replaced} if name else dict(replaced)
        result = results.machine(tool_result(tool, arguments))
        calls.append({"arguments": replaced, "case": name, "result": result, "tool": tool})
    return calls


def record() -> str:
    """Return the vectors of all tools."""
    results = Results()
    completions = completion_vectors(results)
    references = reference_vectors(results)
    calls = call_vectors(results)
    document = {
        "calls": calls,
        "completions": completions,
        "references": references,
        "results": [json.loads(result) for result in results.encoded],
    }
    return json.dumps(document, indent=1, ensure_ascii=True, sort_keys=True) + "\n"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="compare without writing the vectors")
    args = parser.parse_args()
    encoded = record()
    if args.check:
        if not OUTPUT.exists() or gzip.decompress(OUTPUT.read_bytes()).decode() != encoded:
            print("language vectors differ from the reference owner", file=sys.stderr)
            return 1
        return 0
    OUTPUT.write_bytes(gzip.compress(encoded.encode(), compresslevel=9, mtime=0))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
