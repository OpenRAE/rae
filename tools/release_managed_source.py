"""Normalize source bytes whose version is managed by release tooling."""

import re

from raes_contracts.errors import InvalidInputError

RELEASE_MANAGED_VERSION_SOURCE = "implementations/python/packages/raes/_version.py"
_RELEASE_VERSION_MARKER = "x-release-please-version"
_RELEASE_VERSION_LINE = re.compile(
    r'^(__version__ = ")\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?(" {2}# x-release-please-version)$',
    re.MULTILINE | re.ASCII,
)


def release_managed_source_bytes(relative: str, content: bytes) -> bytes:
    """Return the bytes a source pin binds; only the release version literal is abstracted."""
    if relative != RELEASE_MANAGED_VERSION_SOURCE:
        return content
    try:
        text = content.decode("utf-8")
    except UnicodeDecodeError as exc:
        raise InvalidInputError("release-managed version source must be UTF-8 text") from exc
    normalized, replaced = _RELEASE_VERSION_LINE.subn(r"\g<1>release-managed\g<2>", text)
    if replaced != 1 or text.count(_RELEASE_VERSION_MARKER) != 1:
        raise InvalidInputError("release-managed version source must carry exactly one marked version literal")
    return normalized.encode("utf-8")
