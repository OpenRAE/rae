"""Catalog paths, table regexes, and normative-owner link constants."""

from __future__ import annotations

import re

SECTIONS_PATH = "specs/sdl/sections.md"
REFERENCES_PATH = "specs/sdl/references.md"
RUNTIME_PATH = "specs/sdl/runtime-inventory.md"
DOCUMENT_MODEL_PATH = "specs/sdl/document-model.md"
VARIABLES_PATH = "specs/sdl/variables-and-instantiation.md"
DIAGNOSTICS_PATH = "specs/sdl/diagnostics.md"
PHASES_PATH = "specs/formal/sdl-phases/README.md"
SCHEMA_PATH = "contracts/schemas/sdl/sdl-authoring-input-v1.json"

TOP_LEVEL_HEADING = "## Complete top-level field catalog"
REFERENCE_HEADING = "## 6. Machine-checkable reference-edge index"
RUNTIME_HEADING = "## 2. Family index"
PHASE_HEADING = "## Phase-specific member catalog"
SUMMARY_RE = re.compile(
    r"<!-- sdl-catalog-summary "
    r"top-level=(?P<top>\d+) metadata-composition=(?P<meta>\d+) "
    r"sections=(?P<sections>\d+) maps=(?P<maps>\d+) lists=(?P<lists>\d+) -->"
)
SEPARATOR_RE = re.compile(r"^:?-{2,}:?$")
BACKTICK_RE = re.compile(r"`([^`]+)`")
MARKDOWN_LINK_RE = re.compile(r"(?<!!)\[[^\]]+\]\((?P<target>[^)]+)\)")
IMPLEMENTATION_TERM_RE = re.compile(
    r"\b(?:Python|Pydantic|ValidationError|SDLParseError|SDLInstantiationError|SDLValidationError|"
    r"SDLMigrationPolicy)\b"
)
VALID_KINDS = frozenset({"metadata", "composition", "section"})
VALID_SHAPES = frozenset({"scalar", "mapping", "map", "list"})
VALID_LIFECYCLE = frozenset({"normalized", "expanded", "instantiated"})
MAX_CATALOG_BYTES = 512 * 1024
MAX_CATALOG_ROWS = 512
METADATA_FIELDS = frozenset({"name", "version", "description", "semantic_revision"})
COMPOSITION_FIELDS = frozenset({"module", "imports", "realization"})

SEMANTIC = "semantic validation"
STRUCTURAL = "structural validation"
DANGLING = "fatal dangling or ambiguous"
NODE_ROLES = "derived:node_roles"
DANGLING_ROLE = "fatal dangling role when non-empty"
SWITCH_BACKED = "fatal unless the target is switch-backed"
DANGLING_CYCLIC = "fatal dangling, ambiguous, or cyclic"
NON_PRECONDITION_ROLE = "fatal dangling, ambiguous, or non-precondition role"
STRUCTURAL_MODEL = "structural model validation"
ARTIFACT_VOLUME_FIELDS = "generated_artifacts,persistent_volumes"
MAIL_SERVICE_SCOPE = "fatal outside the target mail service"
MIXED_CONTROL_IDS = "derived:mixed_control_local_ids"
STRUCTURAL_SEMANTIC = "structural and semantic validation"
STALE_LOCAL_REF = "fatal dangling, stale, reversed, or ambiguously ordered local ref"
_UNKNOWN_VOCABULARY = "fatal unknown vocabulary identifier"
WRONG_SLOT_CANDIDATE = "fatal dangling or wrong slot candidate type"
VARIATION_MEMBERS = "derived:variation_members"
VARIATION_SCOPE = "fatal outside the resolved variation point"
ORDER_POINT_SCOPE = "fatal outside the owning order point"
DANGLING_UNREACHABLE = "fatal dangling, cyclic, or unreachable"

# This independently owned expectation makes every normative reference row a
# checked contract. The catalog is not generated from this registry; changing
