#!/usr/bin/env bash
# Shared native reducer. Keep the retained canonical producer unchanged through #1804.
set -euo pipefail
shopt -s nullglob
coverage_directories=("${RUNNER_TEMP}/go-shards/"*/data)
if [ -d "${RUNNER_TEMP}/go-shards/data" ]; then
  coverage_directories+=("${RUNNER_TEMP}/go-shards/data")
fi
if [ "${#coverage_directories[@]}" -ne "${EXPECTED_GROUPS}" ]; then
  echo "Missing or unexpected Go test-group artifacts" >&2
  exit 1
fi
package_inventories=()
statement_profiles=()
for coverage_directory in "${coverage_directories[@]}"; do
  group_directory="${coverage_directory%/data}"
  if [ ! -s "${group_directory}/packages.txt" ] ||
    [ ! -s "${group_directory}/package-profile.out" ] ||
    ! compgen -G "${coverage_directory}/covmeta.*" > /dev/null ||
    ! compgen -G "${coverage_directory}/covcounters.*" > /dev/null; then
    echo "Missing native Go coverage data for a test group" >&2
    exit 1
  fi
  package_inventories+=("${group_directory}/packages.txt")
  statement_profiles+=("${group_directory}/package-profile.out")
done
go list ./... | LC_ALL=C sort > "${RUNNER_TEMP}/expected-go-packages.txt"
cat "${package_inventories[@]}" | LC_ALL=C sort > "${RUNNER_TEMP}/tested-go-packages.txt"
diff -u "${RUNNER_TEMP}/expected-go-packages.txt" "${RUNNER_TEMP}/tested-go-packages.txt"
if [ "${TOOLING_COVERAGE}" = true ]; then
  for exercise in proof mcrl2 research research-replay; do
    coverage_directory="${RUNNER_TEMP}/go-tool-execution/go-tool-execution-coverage-${exercise}-${COVERAGE_REF}"
    if ! compgen -G "${coverage_directory}/covmeta.*" > /dev/null ||
      ! compgen -G "${coverage_directory}/covcounters.*" > /dev/null; then
      echo "Missing native Go coverage data for ${exercise}" >&2
      exit 1
    fi
    coverage_directories+=("${coverage_directory}")
  done
fi
if [ "${PRODUCT_COVERAGE}" = true ]; then
  coverage_directory="${RUNNER_TEMP}/go-product-execution"
  if ! compgen -G "${coverage_directory}/covmeta.*" > /dev/null ||
    ! compgen -G "${coverage_directory}/covcounters.*" > /dev/null; then
    echo "Missing native crossing observation coverage" >&2
    exit 1
  fi
  coverage_directories+=("${coverage_directory}")
fi
coverage_inputs="$(printf '%s,' "${coverage_directories[@]}")"
coverage_inputs="${coverage_inputs%,}"
mkdir "${RUNNER_TEMP}/go-merged"
go tool covdata merge -i="${coverage_inputs}" -o="${RUNNER_TEMP}/go-merged"
go tool covdata textfmt -i="${RUNNER_TEMP}/go-merged" -o=cover.out
awk '$1 != "mode:" { print $1, $2 }' "${statement_profiles[@]}" |
  LC_ALL=C sort -u > "${RUNNER_TEMP}/expected-go-statements.txt"
awk '$1 != "mode:" { print $1, $2 }' cover.out |
  LC_ALL=C sort -u > "${RUNNER_TEMP}/actual-go-statements.txt"
diff -u "${RUNNER_TEMP}/expected-go-statements.txt" "${RUNNER_TEMP}/actual-go-statements.txt"
total="$(go tool cover -func=cover.out | awk '/^total:/ { sub(/%/, "", $3); print $3 }')"
if ! awk -v total="${total}" 'BEGIN { exit !(total >= 90) }'; then
  echo "Go statement coverage ${total}% is below the 90% floor (ADR-125)" >&2
  exit 1
fi
echo "Go module statement coverage ${total}%"
