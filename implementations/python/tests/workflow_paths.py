"""GitHub Actions path filter matching for workflow trigger tests."""

from __future__ import annotations

import re

__all__ = ["path_filter", "paths_match"]


def path_filter(pattern: str) -> re.Pattern[str]:
    """Translate one path filter: ``**`` crosses directories and ``*`` does not.

    GitHub Actions also gives ``?``, ``+``, ``[]`` and ``{}`` a meaning. This
    matcher does not implement them, so it refuses a filter that uses them.
    """

    if any(character in pattern for character in "?+[]{}"):
        raise ValueError(f"unsupported path filter syntax: {pattern}")
    # "**/" also matches zero directories, so "tools/**/x.py" matches "tools/x.py".
    parts = re.split(r"(\*\*/|\*\*|\*)", pattern)
    translated = {"**/": "(?:.*/)?", "**": ".*", "*": "[^/]*"}
    return re.compile("".join(translated.get(part, re.escape(part)) for part in parts))


def paths_match(path: str, patterns: list[str]) -> bool:
    """Apply path filters in order: a later ``!`` pattern excludes an earlier match."""

    matched = False
    for pattern in patterns:
        negated = pattern.startswith("!")
        if path_filter(pattern.removeprefix("!")).fullmatch(path):
            matched = not negated
    return matched
