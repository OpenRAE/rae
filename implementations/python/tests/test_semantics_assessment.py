"""Assessment resource-kind tests (SEM-206, post ADR-073).

Per ADR-073 the OCR-inherited SDL scoring chain
(``metric -> evaluation -> TLO -> goal``) was removed from the language. Graded
scoring, reward, and evaluation outputs live in the experiment/evaluator plane
(ADR-055/064/069), not in authored SDL. What remains in
``raes.semantics.assessment`` is the resource-kind qualifier that objective
success references carry: objective success composes backend-neutral assertions,
so ``ASSERTION`` is the sole member.

These tests pin that reduced surface so a future revival of the removed scoring
sections is a visible, deliberate change rather than an accident.
"""

from __future__ import annotations

import re
from enum import Enum
from pathlib import Path

import pytest
import yaml
from raes import SDLParseError, parse_sdl
from raes.semantics import assessment as compat_assessment
from raes.semantics.assessment import AssessmentResourceKind

_ROOT = Path(__file__).resolve().parents[3]
_REFERENCE = _ROOT / "docs/explain/reference/assessment-semantics.md"
_EXAMPLE = _ROOT / "examples/scenarios/reconciliation-demo-v2.sdl.yaml"


class TestAssessmentResourceKind:
    def test_assertion_is_the_only_member(self) -> None:
        assert [kind.name for kind in AssessmentResourceKind] == ["ASSERTION"]

    def test_assertion_value(self) -> None:
        assert AssessmentResourceKind.ASSERTION.value == "assertion"

    def test_is_str_enum(self) -> None:
        assert issubclass(AssessmentResourceKind, str)
        assert issubclass(AssessmentResourceKind, Enum)

    def test_removed_scoring_symbols_are_gone(self) -> None:
        # The OCR scoring pipeline surface (ADR-073) must not reappear.
        for removed in (
            "Metric",
            "Evaluation",
            "TLO",
            "Goal",
            "analyze_assessment_pipeline",
            "AssessmentReference",
            "AssessmentIssue",
            "AssessmentPipelineAnalysis",
            "AssessmentResourceDependencies",
            "AssessmentDependencyRole",
            "ASSESSMENT_DEPENDENCY_ROLES",
            "partition_assessment_dependencies",
        ):
            assert not hasattr(compat_assessment, removed)

    def test_removed_kinds_are_gone(self) -> None:
        for removed in ("METRIC", "EVALUATION", "TLO", "GOAL"):
            assert removed not in AssessmentResourceKind.__members__


class TestAssessmentReferenceExample:
    def test_extract_matches_a_valid_scenario(self) -> None:
        extract = re.search(r"```yaml\n(.*?)```", _REFERENCE.read_text(encoding="utf-8"), re.DOTALL)
        assert extract is not None
        example = _EXAMPLE.read_text(encoding="utf-8")

        parse_sdl(example)

        source = yaml.safe_load(example)
        assert yaml.safe_load(extract.group(1)) == {
            section: source[section] for section in ("assertions", "workflows", "objectives")
        }

    @pytest.mark.parametrize("consumer", ["objective", "workflow"])
    def test_documented_migration_diagnostics(self, consumer: str) -> None:
        payload = yaml.safe_load(_EXAMPLE.read_text(encoding="utf-8"))
        owner = {
            "objective": payload["objectives"]["initial"]["success"],
            "workflow": payload["workflows"]["flow"]["steps"]["branch"]["when"],
        }[consumer]
        del owner["assertions"]
        owner["conditions"] = ["health"]

        with pytest.raises(SDLParseError) as error:
            parse_sdl(yaml.safe_dump(payload))

        documented = re.findall(r"\| `([^`|]+ cannot state [^`|]+)` \|", _REFERENCE.read_text(encoding="utf-8"))
        expected = [message for message in documented if message.startswith(consumer)]
        assert len(documented) == 2
        assert len(expected) == 1
        assert [message for message in documented if message in str(error.value)] == expected
