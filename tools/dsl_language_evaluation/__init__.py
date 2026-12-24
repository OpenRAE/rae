"""Split support package for the DSL language-evaluation checker."""

from tools.dsl_language_evaluation._analysis import AnalysisContext, validate_analysis
from tools.dsl_language_evaluation._claims import resolve_claim_strata, validate_claim_binding, validate_claim_scope
from tools.dsl_language_evaluation._keys import (
    BUNDLE_ENTRY_KEYS,
    MANIFEST_KEYS,
    MANIFEST_PATH,
    MAX_FILE_BYTES,
    REQUIRED_DIMENSION_IDS,
    REQUIRED_PERSONA_IDS,
    REQUIRED_TASK_KINDS,
)
from tools.dsl_language_evaluation._measures import (
    recompute_dimension_results,
    recompute_measure_results,
    recompute_stratum_results,
)
from tools.dsl_language_evaluation._protocol import validate_protocol
from tools.dsl_language_evaluation._snapshot import validate_snapshot

__all__ = (
    "AnalysisContext",
    "BUNDLE_ENTRY_KEYS",
    "MANIFEST_KEYS",
    "MANIFEST_PATH",
    "MAX_FILE_BYTES",
    "REQUIRED_DIMENSION_IDS",
    "REQUIRED_PERSONA_IDS",
    "REQUIRED_TASK_KINDS",
    "recompute_dimension_results",
    "recompute_measure_results",
    "recompute_stratum_results",
    "resolve_claim_strata",
    "validate_analysis",
    "validate_claim_binding",
    "validate_claim_scope",
    "validate_protocol",
    "validate_snapshot",
)
