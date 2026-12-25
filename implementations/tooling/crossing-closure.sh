#!/usr/bin/env bash
# Bind the build-approved file bytes to the crossing build inventory.
# Usage: crossing-closure.sh PROOF_DIRECTORY MODULE_CACHE
set -euo pipefail

root=$PWD
closure="$1/crossing-tooling-closure.json"
cache="$2"
work=$(mktemp -d "$1/closure.XXXXXXXX")
trap 'rm -rf -- "${work}"' EXIT

files='[.GoFiles, .CgoFiles, .CFiles, .CXXFiles, .MFiles, .HFiles, .FFiles, .SFiles, .SwigFiles,
  .SwigCXXFiles, .SysoFiles, .EmbedFiles] | map(. // []) | add'
below='def below($top): if startswith($top + "/") then .[($top | length) + 1:] else error("source is outside its root") end;'

{
  printf '%s\n' implementations/go/go.mod implementations/go/go.sum \
    implementations/tooling/go/go.mod implementations/tooling/go/go.sum
  jq -r --arg root "${root}" "${below} select(.Module.Main) | .Dir as \$dir | ${files}[] | \"\\(\$dir)/\\(.)\" | below(\$root)" "${closure}"
} | LC_ALL=C sort -u > "${work}/sources"
tr '\n' '\0' < "${work}/sources" | xargs -0 sha256sum -- |
  jq -Rn '[inputs | {key: .[66:], value: .[:64]}] | from_entries' > "${work}/pins"
test "$(jq length "${work}/pins")" -eq "$(wc -l < "${work}/sources")"

jq -r --arg cache "${cache}" "${below} select(.Module and (.Module.Main | not)) |
  (.Dir as \$dir | ${files}[] | \"\\(\$dir)/\\(.)\" | below(\$cache)),
  (.Module.Dir | below(\$cache) | capture(\"^(?<module>.+)@(?<version>[^@]+)\$\") |
    \"cache/download/\\(.module)/@v/\\(.version).zip\")" "${closure}" |
  LC_ALL=C sort -u | tr '\n' '\0' > "$1/crossing-cache-paths.nul"

jq -cS -n --arg root "${root}" --slurpfile pins "${work}/pins" --slurpfile build "$1/inputs.json" "${below}
  foreach inputs as \$row (-1; . + 1; . as \$index | \$row |
    if .Module.Main then
      (.Dir as \$dir | ${files} | map(\"\\(\$dir)/\\(.)\" | below(\$root))) as \$names |
      .RAESProjectPins = (\$pins[0] | with_entries(select(.key as \$key | (\$names | index(\$key)) or (\$key | test(\"^implementations/(tooling/)?go/go[.](mod|sum)\$\")))))
    else . end |
    if \$index == 0 then .RAESBuildInputs = \$build[0] else . end)" "${closure}" > "${work}/closure"
mv "${work}/closure" "${closure}"
