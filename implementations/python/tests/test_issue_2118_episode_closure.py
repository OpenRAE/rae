"""Resolved closure identities for SEM-222 and DSL-120."""

from __future__ import annotations

import json
from pathlib import Path

import pytest
import yaml
from raes._errors import SDLInstantiationError, SDLValidationError
from raes.instantiate import instantiate_scenario
from raes.parser import parse_sdl, parse_sdl_file
from raes_processor.compiler import compile_runtime_model

FIXTURE = (
    Path(__file__).resolve().parents[3]
    / "contracts/fixtures/sdl/participant-episode-policy-v1/valid/analyst-shift-episode.yaml"
)


def _scenario() -> dict:
    return yaml.safe_load(FIXTURE.read_text())


def _policy(data: dict) -> dict:
    return data["behavior_specifications"]["analyst-triage"]["episode_policy"]


@pytest.mark.parametrize("reverse", [False, True])
@pytest.mark.parametrize("evidence", ["ticket-evidence", "queue-evidence"])
@pytest.mark.parametrize("refs", [["duplicate"], ["duplicate", "ticket-closed"]])
def test_aliases_cannot_complete_and_truncate(reverse: bool, evidence: str, refs: list[str]) -> None:
    data = _scenario()
    data["assertions"]["duplicate"] = {
        "proposition": "ticket-closed",
        "role": "postcondition",
        "polarity": "positive",
        "description": "Another name",
    }
    policy = _policy(data)
    policy["truncation_conditions"]["queue-stalled"] = {"assertion_refs": refs, "evidence_requirement_refs": [evidence]}
    if reverse:
        data["assertions"] = dict(reversed(data["assertions"].items()))
        policy["terminal_conditions"] = dict(reversed(policy["terminal_conditions"].items()))
        data["behavior_specifications"]["analyst-triage"]["episode_policy"] = dict(reversed(policy.items()))
    with pytest.raises(SDLValidationError, match="must not reuse the resolved assertions of a completion condition"):
        compile_runtime_model(parse_sdl(json.dumps(data)))


@pytest.mark.parametrize(
    ("proposition", "role", "polarity"),
    [
        ("ticket-closed", "postcondition", "negative"),
        ("ticket-closed", "invariant", "positive"),
        ("queue-stalled", "postcondition", "positive"),
    ],
)
def test_distinct_assertion_meanings_remain_admissible(proposition: str, role: str, polarity: str) -> None:
    data = _scenario()
    data["assertions"]["duplicate"] = {"proposition": proposition, "role": role, "polarity": polarity}
    _policy(data)["truncation_conditions"]["queue-stalled"]["assertion_refs"] = ["duplicate"]
    model = compile_runtime_model(parse_sdl(json.dumps(data)))
    assert {
        c.terminal_reason
        for c in model.participant_episode_policies["participant.episode-policy.analyst-triage"].conditions
    } == {"completed", "timed_out", "truncated"}


def test_partial_overlap_is_not_equivalence() -> None:
    data = _scenario()
    _policy(data)["truncation_conditions"]["queue-stalled"]["assertion_refs"] = ["ticket-closed", "queue-stalled"]
    compile_runtime_model(parse_sdl(json.dumps(data)))


@pytest.mark.parametrize("reverse", [False, True])
def test_conjunction_aliases_ignore_assertion_order(reverse: bool) -> None:
    data = _scenario()
    data["assertions"]["duplicate"] = {"proposition": "ticket-closed", "role": "postcondition"}
    data["assertions"]["queue-alias"] = {"proposition": "queue-stalled", "role": "postcondition"}
    _policy(data)["terminal_conditions"]["ticket-closed"]["assertion_refs"] = ["ticket-closed", "queue-stalled"]
    refs = ["duplicate", "queue-alias"]
    _policy(data)["truncation_conditions"]["queue-stalled"]["assertion_refs"] = refs[::-1] if reverse else refs
    with pytest.raises(SDLValidationError, match="must not reuse the resolved assertions"):
        parse_sdl(json.dumps(data))


def test_missing_member_does_not_create_partial_comparison_key() -> None:
    data = _scenario()
    data["assertions"]["duplicate"] = {"proposition": "ticket-closed", "role": "postcondition"}
    _policy(data)["truncation_conditions"]["queue-stalled"]["assertion_refs"] = ["duplicate", "missing"]
    with pytest.raises(SDLValidationError) as caught:
        parse_sdl(json.dumps(data))
    assert "assertion 'missing' not in assertions section" in str(caught.value)
    assert "resolved assertions" not in str(caught.value)


def test_alias_resolution_repeats_after_proposition_instantiation() -> None:
    data = _scenario()
    data["assertions"]["duplicate"] = {"proposition": "${closure}", "role": "postcondition"}
    data["variables"] = {"closure": {"type": "string", "default": "ticket-closed"}}
    _policy(data)["truncation_conditions"]["queue-stalled"]["assertion_refs"] = ["duplicate"]
    authored = parse_sdl(json.dumps(data))
    with pytest.raises(SDLInstantiationError, match="must not reuse the resolved assertions"):
        instantiate_scenario(authored)


def test_original_fixture_and_condition_order_preserve_compiled_intent() -> None:
    data = _scenario()
    original = compile_runtime_model(parse_sdl(json.dumps(data)))
    policy = _policy(data)
    policy["terminal_conditions"] = dict(reversed(policy["terminal_conditions"].items()))
    reordered = compile_runtime_model(parse_sdl(json.dumps(data)))
    address = "participant.episode-policy.analyst-triage"
    assert set(original.participant_episode_policies[address].conditions) == set(
        reordered.participant_episode_policies[address].conditions
    )


def test_imported_module_cannot_hide_aliases(tmp_path: Path) -> None:
    data = _scenario()
    data["assertions"]["duplicate"] = {"proposition": "ticket-closed", "role": "postcondition"}
    _policy(data)["truncation_conditions"]["queue-stalled"]["assertion_refs"] = ["duplicate"]
    sections = (
        "nodes",
        "entities",
        "propositions",
        "assertions",
        "time_domains",
        "clocks",
        "temporal_constraints",
        "evidence_requirements",
        "action_contracts",
        "agents",
        "behavior_specifications",
    )
    data["module"] = {"id": "acme/episode", "version": "1.0.0", "exports": {s: list(data[s]) for s in sections}}
    (tmp_path / "module.yaml").write_text(json.dumps(data))
    root = tmp_path / "root.yaml"
    root.write_text("name: root\nimports: [{source: 'local:module.yaml', namespace: shared}]\n")
    with pytest.raises(SDLValidationError, match="must not reuse the resolved assertions"):
        parse_sdl_file(root)


def test_unresolved_assertion_member_does_not_create_partial_key() -> None:
    data = _scenario()
    data["assertions"]["duplicate"] = {"proposition": "ticket-closed", "role": "postcondition"}
    data["variables"] = {"extra": {"type": "string", "default": "queue-stalled"}}
    _policy(data)["truncation_conditions"]["queue-stalled"]["assertion_refs"] = ["duplicate", "${extra}"]
    compile_runtime_model(instantiate_scenario(parse_sdl(json.dumps(data))))


def test_distinct_proposition_declarations_do_not_require_predicate_equivalence() -> None:
    data = _scenario()
    data["propositions"]["different"] = dict(data["propositions"]["ticket-closed"])
    data["assertions"]["duplicate"] = {"proposition": "different", "role": "postcondition"}
    _policy(data)["truncation_conditions"]["queue-stalled"]["assertion_refs"] = ["duplicate"]
    compile_runtime_model(parse_sdl(json.dumps(data)))


@pytest.mark.parametrize("uid", ["SEM-222", "DSL-120"])
def test_native_episode_owner_admitted_without_widening_runtime_ownership(uid: str) -> None:
    from tools.policy.requirement_governance import _check_path_ownership, load_policy, match_phase

    root = FIXTURE.parents[5]
    policy = load_policy(root)
    phase = match_phase(policy, uid)
    owner = "implementations/go/internal/sdl/authoring/semantic_episode_policies.go"
    assert _check_path_ownership(policy, phase, [owner], requirement_uid=uid) == []
    unrelated = "implementations/go/runtime/control/manager.go"
    assert _check_path_ownership(policy, phase, [unrelated], requirement_uid=uid)
