"""Checks that ADR-019 and the authority READMEs stay consistent with the manifest."""

from __future__ import annotations

import re
from pathlib import Path

from tools.authority_boundary.manifest import (
    ADR_AUTHORITY_RELATIVE_PATH,
    ADR_SEAM_REF,
    ADR_SEAM_RELATIVE_PATH,
    AUTHORITY_BOUNDARY_RELATIVE_PATH,
    CONTRACTS_README_RELATIVE_PATH,
    SPECS_README_RELATIVE_PATH,
)
from tools.policy.common import PolicyFailure, read_text_or_none


def check_adr_drift(repo_root: Path, authority_roots: list[dict[str, str]]) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []

    adr_path = repo_root / ADR_AUTHORITY_RELATIVE_PATH
    adr_text: str | None = None
    if not adr_path.is_file():
        failures.append(
            PolicyFailure(
                "authority-boundary-adr-missing",
                f"{ADR_AUTHORITY_RELATIVE_PATH} is missing",
                ADR_AUTHORITY_RELATIVE_PATH,
            )
        )
    else:
        adr_text = read_text_or_none(adr_path)
        if adr_text is None:
            failures.append(
                PolicyFailure(
                    "authority-boundary-adr-missing",
                    f"{ADR_AUTHORITY_RELATIVE_PATH} could not be read",
                    ADR_AUTHORITY_RELATIVE_PATH,
                )
            )

    # ADR-019 (the canonical-seam decision) must exist and be readable. The
    # drift-token union only covers `concept-authority` via ADR-019, and the
    # README references point at ADR-019 as the governing decision; if the
    # file disappears, the manifest's governance link is broken even when
    # adr_refs still names it.
    seam_path = repo_root / ADR_SEAM_RELATIVE_PATH
    seam_text: str | None = None
    if not seam_path.is_file():
        failures.append(
            PolicyFailure(
                "authority-boundary-seam-adr-missing",
                f"{ADR_SEAM_RELATIVE_PATH} is missing",
                ADR_SEAM_RELATIVE_PATH,
            )
        )
    else:
        seam_text = read_text_or_none(seam_path)
        if seam_text is None:
            failures.append(
                PolicyFailure(
                    "authority-boundary-seam-adr-missing",
                    f"{ADR_SEAM_RELATIVE_PATH} could not be read",
                    ADR_SEAM_RELATIVE_PATH,
                )
            )

    if adr_text is None and seam_text is None:
        # Nothing to drift-check against.
        return failures

    # The drift guard checks the family token against the UNION of ADR-009
    # (the immutable authority decision) and ADR-019 (the canonical-seam
    # decision that governs THIS file). ADR-009 names the four authority
    # families it introduced (`prose`, `schemas`, `fixtures`, `profiles`);
    # `concept-authority` was added by ADR-012 and is named verbatim in
    # ADR-019 so the gate stays self-contained.
    union_parts = [text for text in (adr_text, seam_text) if text is not None]
    union_text = "\n".join(union_parts)

    for entry in authority_roots:
        family = entry["family"]
        # Word-boundary match on the family token; substring matching would
        # let `prose` falsely satisfy a doc that mentions `prosecution`, or
        # let a short family token match unrelated words. The root path is
        # also accepted (it is path-shaped and effectively self-delimited),
        # but only as an exact occurrence, not as a substring of a longer
        # path like `old/contracts/profiles/`.
        family_pattern = rf"(?<!\w){re.escape(family)}(?!\w)"
        if not re.search(family_pattern, union_text):
            failures.append(
                PolicyFailure(
                    "authority-boundary-adr-drift",
                    (
                        f"neither {ADR_AUTHORITY_RELATIVE_PATH} nor {ADR_SEAM_RELATIVE_PATH} "
                        f"mentions authority family '{family}' (root='{entry['root']}', id={entry['id']!r}); "
                        "the immutable ADR pair must reference every authority family or it has drifted"
                    ),
                    ADR_AUTHORITY_RELATIVE_PATH,
                )
            )
    return failures


# Parse Markdown link targets `[text](target)` and inline code spans
# `` `target` ``. The README drift guard checks the accepted manifest paths
# against these tokens rather than against raw substrings, so a stale link
# like `../old/specs/authority/authority-boundary.yaml` cannot satisfy the
# canonical path by sharing its suffix.
_MARKDOWN_LINK_TARGET_RE = re.compile(r"\(([^)]+)\)")


_MARKDOWN_INLINE_CODE_RE = re.compile(r"`([^`\n]+)`")


# Canonical paths each README may use to reference the manifest. Anything
# else (e.g. `old/authority-boundary.yaml`) is a stale link and must fail the
# drift guard rather than satisfying it. Keys are README paths; values are
# the accepted manifest reference strings (absolute repo-relative + the
# README-relative shorthand).
_README_MANIFEST_REFERENCES: dict[str, tuple[str, ...]] = {
    CONTRACTS_README_RELATIVE_PATH: (
        AUTHORITY_BOUNDARY_RELATIVE_PATH,
        "../specs/authority/authority-boundary.yaml",
    ),
    SPECS_README_RELATIVE_PATH: (
        AUTHORITY_BOUNDARY_RELATIVE_PATH,
        "authority/authority-boundary.yaml",
    ),
}


def check_readme_drift(
    repo_root: Path,
    readme_relative_path: str,
    missing_rule: str,
    drift_rule: str,
) -> list[PolicyFailure]:
    readme_path = repo_root / readme_relative_path
    if not readme_path.is_file():
        return [
            PolicyFailure(
                missing_rule,
                f"{readme_relative_path} is missing",
                readme_relative_path,
            )
        ]
    text = read_text_or_none(readme_path)
    if text is None:
        return [
            PolicyFailure(
                missing_rule,
                f"{readme_relative_path} could not be read",
                readme_relative_path,
            )
        ]

    failures: list[PolicyFailure] = []
    accepted_paths = _README_MANIFEST_REFERENCES.get(readme_relative_path, (AUTHORITY_BOUNDARY_RELATIVE_PATH,))
    # Parse every Markdown link target out of the README and compare against
    # the accepted set as whole tokens. A substring like `../old/authority-
    # boundary.yaml` then no longer satisfies the canonical path
    # `authority-boundary.yaml`, and an inline code fence `code` that names
    # the accepted path still counts as a reference.
    link_targets = set(_MARKDOWN_LINK_TARGET_RE.findall(text))
    code_targets = set(_MARKDOWN_INLINE_CODE_RE.findall(text))
    referenced_tokens = link_targets | code_targets
    if not any(reference in referenced_tokens for reference in accepted_paths):
        failures.append(
            PolicyFailure(
                drift_rule,
                (
                    f"{readme_relative_path} must reference the canonical authority manifest at one of "
                    f"{list(accepted_paths)} as a Markdown link target or inline-code token; "
                    "a partial-substring like 'old/authority-boundary.yaml' does not satisfy this check"
                ),
                readme_relative_path,
            )
        )
    # ADR-019 must appear as a word-boundary match (so `ADR-0190` cannot
    # falsely satisfy it).
    if not re.search(rf"(?<!\w){re.escape(ADR_SEAM_REF)}(?!\w)", text):
        failures.append(
            PolicyFailure(
                drift_rule,
                f"{readme_relative_path} must reference {ADR_SEAM_REF} (canonical-seam ADR)",
                readme_relative_path,
            )
        )
    return failures
