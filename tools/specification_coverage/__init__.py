"""Split support package for the specification-coverage checker (tools/check_specification_coverage.py)."""

from tools.specification_coverage._analysis import recompute_analysis, validate_analysis
from tools.specification_coverage._keys import (
    EXPECTED_CLASSIFICATIONS,
    EXPECTED_STRATA,
    MANIFEST_KEYS,
    MANIFEST_PATH,
    MANIFEST_SCHEMA_VERSION,
    MAX_FILE_BYTES,
    SHA256_RE,
)
from tools.specification_coverage._protocol import validate_protocol
from tools.specification_coverage._snapshot import validate_snapshot

__all__ = (
    "EXPECTED_CLASSIFICATIONS",
    "EXPECTED_STRATA",
    "MANIFEST_KEYS",
    "MANIFEST_PATH",
    "MANIFEST_SCHEMA_VERSION",
    "MAX_FILE_BYTES",
    "SHA256_RE",
    "recompute_analysis",
    "validate_analysis",
    "validate_protocol",
    "validate_snapshot",
)
