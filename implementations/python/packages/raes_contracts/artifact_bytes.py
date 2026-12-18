"""Bounded streaming and caller resource policy for artifact verification."""

from dataclasses import dataclass
from typing import BinaryIO

from .artifact_checksums import checksum_hasher


@dataclass(frozen=True)
class AssociatedArtifactValidationLimits:
    """Caller policy limits for one artifact validation invocation."""

    max_artifacts: int = 1024
    max_artifact_bytes: int = 1024 * 1024 * 1024
    max_total_bytes: int = 4 * 1024 * 1024 * 1024

    def __post_init__(self) -> None:
        if self.max_artifacts < 1 or self.max_artifact_bytes < 0 or self.max_total_bytes < 0:
            raise ValueError("associated-artifact validation limits must be non-negative and allow an artifact")


def read_artifact_bytes(
    reader: BinaryIO,
    algorithm: str,
    declared_size: int,
    *,
    retain_content: bool = False,
) -> tuple[int, str, bytes]:
    """Read at most the declared size plus one byte; optionally retain content.

    Callers enforce resource policy before calling and compare the returned
    size and checksum. This function never acquires or closes a reader.
    """

    digest = checksum_hasher(algorithm)
    total = 0
    chunks = []
    while total <= declared_size:
        requested = min(64 * 1024, declared_size + 1 - total)
        try:
            chunk = reader.read(requested)
        except OSError, TypeError, ValueError, AttributeError:
            raise ValueError("artifact reader failed to supply bounded bytes") from None
        if not isinstance(chunk, bytes) or len(chunk) > requested:
            raise ValueError("artifact reader must return bounded bytes")
        if not chunk:
            break
        digest.update(chunk)
        total += len(chunk)
        if retain_content:
            chunks.append(chunk)
    return total, digest.hexdigest(), b"".join(chunks)


__all__ = ["AssociatedArtifactValidationLimits", "read_artifact_bytes"]
