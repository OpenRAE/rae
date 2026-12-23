"""Split support package for the SDL catalog parity checker (tools/check_sdl_catalog_parity.py)."""

from tools.sdl_catalog_parity._checks import check_phase_members, check_references, check_runtime, check_top_level
from tools.sdl_catalog_parity._expected import failure
from tools.sdl_catalog_parity._paths import (
    COMPOSITION_FIELDS,
    DIAGNOSTICS_PATH,
    DOCUMENT_MODEL_PATH,
    METADATA_FIELDS,
    PHASES_PATH,
    REFERENCES_PATH,
    RUNTIME_PATH,
    SCHEMA_PATH,
    SECTIONS_PATH,
    VARIABLES_PATH,
)
from tools.sdl_catalog_parity._prose_checks import check_diagnostic_normative_layer, check_internal_links
from tools.sdl_catalog_parity._rows import CatalogParseError, parse_reference_catalog, parse_top_level_catalog

__all__ = (
    "COMPOSITION_FIELDS",
    "CatalogParseError",
    "DIAGNOSTICS_PATH",
    "DOCUMENT_MODEL_PATH",
    "METADATA_FIELDS",
    "PHASES_PATH",
    "REFERENCES_PATH",
    "RUNTIME_PATH",
    "SCHEMA_PATH",
    "SECTIONS_PATH",
    "VARIABLES_PATH",
    "check_diagnostic_normative_layer",
    "check_internal_links",
    "check_phase_members",
    "check_references",
    "check_runtime",
    "check_top_level",
    "failure",
    "parse_reference_catalog",
    "parse_top_level_catalog",
)
