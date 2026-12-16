#!/usr/bin/env bash
set -euo pipefail
checkout="${PRODUCER_CHECKOUT:-${GITHUB_WORKSPACE}}"
[[ "${checkout}" = /* ]]
test "$(git -C "${checkout}" rev-parse --verify HEAD)" = "${REVISION}"
[[ "${CAPTURE_TOOL}" = /* ]]
test -x "${CAPTURE_TOOL}"
actual="$(sha256sum -- "${CAPTURE_TOOL}")"
test "${actual%% *}" = "${CAPTURE_TOOL_SHA256}"
jq -e 'type == "array" and all(.[]; type == "string" and (explode | all(.[]; . >= 32)))' \
  <<< "${ARTIFACT_REPLACEMENTS}" > /dev/null
mapfile -t replacements < <(jq -r '.[]' <<< "${ARTIFACT_REPLACEMENTS}")
artifact_flags=()
for replacement in "${replacements[@]}"; do
  artifact_flags+=(--artifact "${replacement}")
done
tool_flags=()
if [[ -n "${OBSERVER:-}${OBSERVER_SHA256:-}" ]]; then
  tool_flags+=(--observer "${OBSERVER:-}" --observer-sha256 "${OBSERVER_SHA256:-}")
fi
if [[ -n "${SOLVER:-}${SOLVER_SHA256:-}" ]]; then
  tool_flags+=(--solver "${SOLVER:-}" --solver-sha256 "${SOLVER_SHA256:-}")
fi
if [[ -n "${PROOF:-}${PROOF_SHA256:-}${PROOF_CACHE_ROOT:-}" ]]; then
  tool_flags+=(--proof "${PROOF:-}" --proof-sha256 "${PROOF_SHA256:-}" --proof-cache-root "${PROOF_CACHE_ROOT:-}")
fi
if [[ -n "${REPLAY_INPUTS:-}${REPLAY_INPUTS_SHA256:-}" ]]; then
  tool_flags+=(--replay-inputs "${REPLAY_INPUTS:-}" --replay-inputs-sha256 "${REPLAY_INPUTS_SHA256:-}")
fi
candidate="$(mktemp -d "${RUNNER_TEMP}/research-capture.XXXXXXXX")/artifact"
manifest="$("${CAPTURE_TOOL}" --repo-root "${checkout}" candidate "${FAMILY}" \
  --template "${TEMPLATE}" --snapshot "${SNAPSHOT}" --analysis "${ANALYSIS}" \
  --observation-run "${OBSERVATION_RUN}" --instrument "${INSTRUMENT}" \
  --source-inventory "${SOURCE_INVENTORY}" --source-inventory-sha256 "${SOURCE_INVENTORY_SHA256}" \
  --module-cache "${MODULE_CACHE}" \
  --instrument-sha256 "${INSTRUMENT_SHA256}" --export-dir "${candidate}" "${artifact_flags[@]}" "${tool_flags[@]}")"
inventory="$(sha256sum -- "${candidate}/capture-inventory.json")"
{
  printf 'directory=%s\n' "${candidate}"
  printf 'capture-path=%s\n' "${manifest}"
  printf 'inventory-sha256=%s\n' "${inventory%% *}"
} >> "${GITHUB_OUTPUT}"
