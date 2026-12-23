"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

import json
from dataclasses import replace

from paths import REPO_ROOT
from raes_contracts.canonical import canonical_json_digest
from raes_contracts.contracts import (
    ExperimentManifestReferenceModel,
    ExperimentProcessorReferenceModel,
    ExperimentTaskModel,
    ProcessorManifestV2Model,
)
from raes_processor.trial_compiler import TrialCompilationRequest
from raes_processor.trial_realization import TrialRealizationInputs
from sce_002_trial_compiler_fixture import _request

_PROCESSOR_FIXTURE = (
    REPO_ROOT / "contracts" / "fixtures" / "processor-manifest" / "processor-manifest-v2" / "valid" / "reference.json"
)


_BACKEND_KEY = ("backend", "backend-a", "1", "backend-manifest/v2")


def _request_with_processor() -> TrialCompilationRequest:
    request = _request(run_count=2, sample=True)
    payload = json.loads(_PROCESSOR_FIXTURE.read_text(encoding="utf-8"))
    payload["compatibility"]["backends"] = ["backend-a"]
    processor = ProcessorManifestV2Model.model_validate(payload)
    processor_ref = ExperimentManifestReferenceModel(
        ref_kind="manifest",
        ref_id=processor.identity.name,
        ref_version=processor.schema_version,
        ref_digest=canonical_json_digest(processor.model_dump(mode="json")),
        subject_ref=ExperimentProcessorReferenceModel(
            ref_kind="processor",
            ref_id=processor.identity.name,
            ref_version=processor.identity.version,
        ),
    )
    apparatus = request.apparatus.model_copy(
        update={"manifest_refs": [*request.apparatus.manifest_refs, processor_ref]}
    )
    manifests = {
        **request.apparatus_manifests,
        (
            "processor",
            processor.identity.name,
            processor.identity.version,
            processor.schema_version,
        ): processor,
    }
    return replace(request, apparatus=apparatus, apparatus_manifests=manifests)


def _realization_inputs(
    request: TrialCompilationRequest,
    plan,
    task: ExperimentTaskModel,
    *,
    apparatus_manifests=None,
) -> TrialRealizationInputs:
    return TrialRealizationInputs(
        plan=plan,
        family=request.family,
        experiment=request.experiment,
        task=task,
        capture_specs=request.capture_specs,
        apparatus_manifests=request.apparatus_manifests if apparatus_manifests is None else apparatus_manifests,
        realization_envelope=request.realization_envelope,
        backend_key=_BACKEND_KEY,
    )
