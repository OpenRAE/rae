#!/usr/bin/env bash
# Bootstrap the approved Go toolchain for the documentation hosts.
set -euo pipefail
cd "$(dirname "$0")/../.."

case "$(uname -sm)" in
    'Linux x86_64') platform=linux-x86_64 ;;
    'Linux aarch64') platform=linux-arm64 ;;
    *) printf 'Unsupported documentation build host.\n' >&2; exit 1 ;;
esac

lock=$(jq -er --arg platform "$platform" '
    [.artifacts[] | select(.artifact_id == "go").platforms[]
      | select(.platform_id == $platform)]
    | if length == 1 then .[0] else error("Go toolchain selection") end
    | [.source_urls[0], .raw_manifest[0].sha256, .raw_manifest[0].size]
    | @tsv
' implementations/tooling/artifacts.lock.json)
IFS=$'\t' read -r url digest size <<< "$lock"
[[ "$url" =~ ^https://dl\.google\.com/go/go[0-9.]+\.linux-(amd64|arm64)\.tar\.gz$ ]]
[[ "$digest" =~ ^[0-9a-f]{64}$ && "$size" =~ ^[1-9][0-9]{0,8}$ ]]

mkdir -p docs/_build
kit=$(mktemp -d "$PWD/docs/_build/go.XXXXXXXX")
archive="$kit/go.tar.gz"
trap 'rm -f -- "$archive"' EXIT
curl --disable --fail --silent --show-error --proto '=https' --max-time 180 \
    --max-filesize "$size" --output "$archive" "$url"
[[ $(wc -c < "$archive") -eq "$size" ]]
printf '%s  %s\n' "$digest" "$archive" | sha256sum --check --status
tar -xzf "$archive" -C "$kit"
printf '%s\n' "$kit/go/bin"
