"""Support package for the published-schema coverage gate (ASR-501, issue #1330).

``tools/check_schema_coverage.py`` is the entry point; the closed key sets, the
evidence checks, and the declaration validator live here so no single module
carries the whole rule.

The ``tools`` package puts the source tree on the import path (ADR-123), so
these modules import the standard-library-only ``raes_contracts.errors`` also in
the frozen tooling environment, which does not install the RAES distribution.
"""

from tools.schema_coverage._classify import classify
from tools.schema_coverage._keys import (
    CATALOG_RULE_ID,
    CORPUS,
    COVERAGE_KEY,
    DECLARATION_RULE_ID,
    DECLARED,
    FORMAL,
    MAX_SOURCES,
    MISSING_RULE_ID,
    UNCOVERED,
)

__all__ = (
    "CATALOG_RULE_ID",
    "CORPUS",
    "COVERAGE_KEY",
    "DECLARATION_RULE_ID",
    "DECLARED",
    "FORMAL",
    "MAX_SOURCES",
    "MISSING_RULE_ID",
    "UNCOVERED",
    "classify",
)
