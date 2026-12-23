"""The repository tools import no private name of another module (issue #1731, ADR-123 §3).

The ADR-117 private-import analyzer scans the ``tools`` package. A plain AST scan
covers ``noxfile.py``, ``implementations/tooling/*.py`` and the formal package.
The listed package internals stay until the package chunk that owns them makes
them public; the maintainer decided this on issue #1731.
"""

from __future__ import annotations

import ast
from pathlib import Path

from tools.policy.private_imports import collect_private_imports, is_private_name
from tools.policy.source_index import build_source_index

REPO_ROOT = Path(__file__).resolve().parents[3]
FORMAL_PACKAGE = "implementations.formal.participant_crossing"

# Importer and imported package internal, with the package chunk that owns the internal.
PACKAGE_INTERNALS = {
    ("tools.sdl_catalog_parity._checks", "raes._language_metadata.REFERENCE_COMPLETION_TARGETS"): "#1715",
    ("tools.sdl_catalog_parity._checks", "raes._module_symbols.HASHMAP_SECTIONS"): "#1718",
    ("tools.example_library_checks", "raes_contracts.experiment_spec._load_yaml"): "#1713",
    (
        f"{FORMAL_PACKAGE}.runtime_mapping_integrity",
        "raes_runtime.control_plane_store._require_operation_audit_binding",
    ): "#1725",
    (
        f"{FORMAL_PACKAGE}.runtime_mapping_integrity",
        "raes_runtime.control_plane_store._require_operation_record_transition",
    ): "#1725",
    (f"{FORMAL_PACKAGE}.runtime_mapping_integrity", "raes_runtime.control_plane_store._snapshot_payload"): "#1725",
    (
        f"{FORMAL_PACKAGE}.runtime_mapping_integrity",
        "raes_runtime.control_plane_store_records._record_from_payload",
    ): "#1725",
    (
        f"{FORMAL_PACKAGE}.runtime_mapping_integrity",
        "raes_runtime.control_plane_store_records._record_payload",
    ): "#1725",
}

# The parity recorders read the retained Python reference to record its results. #1804 removes the
# recorders and the internals together (ADR-125), so these internals do not become public.
PARITY_RECORDER_INTERNALS = {
    "tools.parity_authoring_vectors": {
        "raes._composition_budget.CompositionTraversal",
        "raes._declaration_sources.attach_declaration_sources",
        "raes._declaration_sources.semantic_source_diagnostics",
        "raes._errors.SDLError",
        "raes._errors.SDLValidationError",
        "raes._source_profile.SDLParserLimits",
        "raes._source_profile.SDLSourceParseOptions",
        "raes._supplied_sources.SuppliedSources",
        "raes.module_registry._digests._normalize_exact_or_range",
        "raes.module_registry._digests._satisfies_version",
        "raes.parser._load_normalized_data",
        "raes.validator._variation_satisfiability._SelectionBudgetExceeded",
        "raes.validator._variation_satisfiability._SelectionGroup",
        "raes.validator._variation_satisfiability._SelectionSatisfiability",
    },
    "tools.parity_capability_authority": {
        "raes_contracts.contracts.time_manifest_capabilities._TIME_CAPABILITY_TERMS",
    },
    "tools.parity_format_bytes": {
        "raes._errors.SDLError",
        "raes._errors.SDLParseError",
    },
    "tools.parity_full_admission": {
        "raes_conformance.conformance.validators._SEMANTIC_CONTEXT_REQUIRED_CONTRACTS",
    },
    "tools.parity_instantiation_vectors": {
        "raes._errors.SDLError",
    },
    "tools.parity_language_vectors": {
        "raes.language_service._completion_target_section",
    },
    "tools.parity_migration_vectors": {
        "test_classification_migration._migration_inputs",
        "test_issue_1338_identity_migration._legacy",
        "test_issue_1363_mixed_control_migration._legacy",
        "test_issue_1363_mixed_control_migration._state",
        "test_issue_847_runtime_package_repositories._package",
    },
    "tools.parity_module_policy_vectors": {
        "raes._errors.SDLError",
        "raes.module_registry._digests._normalize_exact_or_range",
        "raes.module_registry._digests._satisfies_version",
    },
    "tools.parity_module_vectors": {
        "raes.module_registry.publishing._build_module_bundle",
    },
    "tools.parity_realization_references": {
        "raes_runtime.control_plane_api_models._provisioning_plan",
    },
    "tools.parity_rewrite_vectors": {
        "raes._errors.SDLError",
        "raes._module_symbols.HASHMAP_SECTIONS",
        "raes._module_symbols.symbol_index",
        "raes._transformation_rename._preserve_explicit_shape",
        "raes.composition._rewrite_payload_with_symbols",
    },
    "tools.parity_runtime_experiment": {
        "raes_runtime.runtime_experiment_records._run_metadata",
        "raes_runtime.runtime_study_records._authored_definition",
        "raes_runtime.runtime_study_records._study_snapshot",
    },
    "tools.parity_safe_state": {
        "raes._transformation_rename.rename_sdl_declaration",
        "raes._transformation_types.RenameSDLDeclarationRequest",
    },
    "tools.parity_sdl_comparison": {
        "raes.parser._load_normalized_data",
        "raes_processor.semantic_comparison_adapters._scenario_child_payloads",
        "raes_processor.semantic_comparison_projections._owner_semantic_payload",
        "raes_processor.semantic_comparison_projections._owner_structural_payload",
    },
    "tools.parity_sdl_constructors": {
        "raes._runtime_service_families.RUNTIME_SERVICE_FAMILIES",
        "raes._runtime_service_families.RuntimeReferenceChild",
        "raes._runtime_service_families.RuntimeServiceFamily",
    },
    "tools.parity_sdl_field_rules": {
        "raes._runtime_datastore_support._require_object_name",
        "raes.runtime_database._db_listen_address_or_var",
        "raes.runtime_database._require_object_name",
        "raes.runtime_mail_service._elements._domain_name_or_var",
        "raes.runtime_mail_service._elements._mail_address_or_var",
        "raes.stateful_resources._validate_relative_path",
        "raes_contracts._validation.require_distinct",
        "raes_contracts._validation.require_non_blank",
    },
    "tools.parity_shared": {
        "raes_contracts._base.ContractModel",
        "raes_contracts._base.PrefixedDigestString",
    },
    "tools.parity_shared_rule_vectors": {
        "raes._source_profile.DEFAULT_PARSER_LIMITS",
    },
    "tools.parity_source_vectors": {
        "raes._errors.SDLParseDiagnostic",
        "raes._mapping_scopes.MappingScope",
        "raes._runtime_service_families.RUNTIME_SERVICE_FAMILIES",
        "raes._source_profile.SDLSourceParseOptions",
        "raes._yaml_loader.SDLSourceLocations",
        "raes._yaml_loader.load_sdl_yaml",
        "raes.parser._normalize_keys",
    },
    "tools.parity_transformation_vectors": {
        "test_artifact_transformations._concept_binding_inputs",
    },
    "tools.parity_trial_compiler": {
        "raes._errors.SDLError",
        "raes_processor.trial_compiler.compiler._compile",
    },
    "tools.parity_trial_references": {
        "raes_contracts._sealing.sealing",
    },
}
PACKAGE_INTERNALS |= {
    (importer, target): "#1804" for importer, targets in PARITY_RECORDER_INTERNALS.items() for target in targets
}


def _module_name(path: Path) -> str:
    parts = list(path.relative_to(REPO_ROOT).with_suffix("").parts)
    return ".".join(parts[:-1] if parts[-1] == "__init__" else parts)


def _absolute_source(importer: str, path: Path, node: ast.ImportFrom) -> str:
    if node.level == 0:
        return node.module or ""
    package = importer if path.name == "__init__.py" else importer.rpartition(".")[0]
    for _ in range(node.level - 1):
        package = package.rpartition(".")[0]
    return f"{package}.{node.module}" if node.module else package


def _private_target(importer: str, target: str) -> bool:
    """A private name, or a module path with a private part outside the importer's package."""

    parts = target.split(".")
    if is_private_name(parts[-1]):
        return True
    for index, part in enumerate(parts[:-1]):
        if is_private_name(part) and not importer.startswith(".".join(parts[:index]) + "."):
            return True
    return False


def _scripts_and_formal_findings() -> set[tuple[str, str]]:
    paths = [REPO_ROOT / "noxfile.py", *sorted((REPO_ROOT / "implementations" / "tooling").glob("*.py"))]
    paths += sorted(path for path in (REPO_ROOT / "implementations" / "formal").rglob("*.py"))
    findings: set[tuple[str, str]] = set()
    for path in paths:
        if "__pycache__" in path.parts:
            continue
        importer = _module_name(path)
        for node in ast.walk(ast.parse(path.read_text(encoding="utf-8"))):
            if isinstance(node, ast.ImportFrom):
                source = _absolute_source(importer, path, node)
                for alias in node.names:
                    target = f"{source}.{alias.name}"
                    if _private_target(importer, target):
                        findings.add((importer, target))
            elif isinstance(node, ast.Import):
                for alias in node.names:
                    if _private_target(importer, alias.name):
                        findings.add((importer, alias.name))
    return findings


def test_tools_import_no_private_name_of_another_module() -> None:
    tools_findings = {
        (finding.importer, finding.target) for finding in collect_private_imports(build_source_index(REPO_ROOT, ["."]))
    }

    assert tools_findings | _scripts_and_formal_findings() == set(PACKAGE_INTERNALS)


def test_the_scan_recognizes_a_private_name_and_a_private_module_path() -> None:
    assert _private_target("tools.check_x", "tools.x._shape.exact_keys")
    assert _private_target("tools.check_x", "tools.x.shape._exact_keys")
    assert not _private_target("tools.x.analysis", "tools.x._shape.exact_keys")
    assert not _private_target("tools.check_x", "tools.x.exact_keys")
