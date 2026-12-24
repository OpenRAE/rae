#!/usr/bin/env bash
# Install the locked Go toolchain on a host that has no Go command.
# Usage: install-go.sh HOST_PROFILE NEW_DIRECTORY
# The output is the directory of the go command. The version, size and digest
# come only from the reviewed lock beside this script.
set -euo pipefail
umask 077

refuse() {
  printf 'install-go: %s\n' "$1" >&2
  exit 1
}

if [[ $# -ne 2 ]]; then
  refuse "use: install-go.sh HOST_PROFILE NEW_DIRECTORY"
fi
profile="$1"
destination="$2"
lock="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)/artifacts.lock.json"

# Exactly one Go platform must name the host profile, with one raw archive.
selection="$(jq -er --arg profile "${profile}" '
  [.artifacts[] | select(.artifact_id == "go") | .version as $version | .platforms[]
    | select(.host_profile_ids | index($profile)) | {version: $version, platform: .}]
  | if length == 1 and (.[0].platform.raw_manifest | length) == 1 then .[0] else error("no unique selection") end
  | [.version, .platform.source_urls[0], .platform.raw_manifest[0].sha256, (.platform.raw_manifest[0].size | tostring)]
  | join(" ")' "${lock}" 2>/dev/null)" || refuse "the lock has no unique Go archive for this host profile"
read -r version url digest size <<< "${selection}"
[[ "${url}" == https://* ]] || refuse "the locked source is not an HTTPS address"
[[ "${digest}" =~ ^[0-9a-f]{64}$ && "${size}" =~ ^[0-9]+$ ]] || refuse "the locked archive identity is malformed"

mkdir -- "${destination}" 2>/dev/null || refuse "the destination must be a new directory"
destination="$(cd -- "${destination}" && pwd)"
stage=""
installed=false
# A refusal removes only the directory that this run created.
cleanup() {
  [[ -z "${stage}" ]] || rm -rf -- "${stage}"
  [[ "${installed}" == true ]] || rmdir -- "${destination}" 2> /dev/null || true
}
trap cleanup EXIT
stage="$(mktemp -d "${destination}/.stage.XXXXXX")"
archive="${stage}/archive"

# HTTP/1.1 is necessary because macOS curl does not retry a 503 over HTTP/2.
curl --disable --proto '=https' --proto-redir '=https' --tlsv1.2 --http1.1 --fail --silent --show-error --location \
  --max-redirs 3 --connect-timeout 10 --max-time 120 --retry 2 --retry-delay 1 --retry-max-time 60 --max-filesize "${size}" \
  --output "${archive}" "${url}" || refuse "the Go archive transfer failed"

if command -v sha256sum > /dev/null; then
  observed="$(sha256sum < "${archive}")"
else
  observed="$(shasum -a 256 < "${archive}")"
fi
[[ "$(($(wc -c < "${archive}")))" == "${size}" && "${observed%% *}" == "${digest}" ]] || refuse "the Go archive differs from the lock"

# Bound the expansion before a member is written.
expanded_limit=1073741824
member_limit=100000
contents="${stage}/contents"
gzip -dc < "${archive}" | head -c "$((expanded_limit + 1))" > "${contents}" || refuse "the Go archive is unreadable or too large"
[[ "$(($(wc -c < "${contents}")))" -le "${expanded_limit}" ]] || refuse "the Go archive is unreadable or too large"

# Each member must be a regular file or a directory below go/.
members="$(tar -tf "${contents}")" || refuse "the Go archive is unreadable"
[[ "$(($(wc -l <<< "${members}")))" -le "${member_limit}" ]] || refuse "the Go archive has too many members"
while IFS= read -r member; do
  [[ "${member}" == go/* && "/${member}/" != */../* ]] || refuse "the Go archive has an unexpected member"
done <<< "${members}"
types="$(tar -tvf "${contents}" | cut -c 1 | sort -u | tr -d '\n')" || refuse "the Go archive is unreadable"
[[ "${types}" =~ ^[d-]+$ ]] || refuse "the Go archive has a member that is not a regular file"
tar -xf "${contents}" -C "${stage}" || refuse "the Go archive could not be extracted"

observed="$(GOENV=off GOTOOLCHAIN=local "${stage}/go/bin/go" version)" || refuse "the installed Go command does not start"
[[ "${observed}" == "go version go${version} "* ]] || refuse "the installed Go version differs from the lock"

mv -- "${stage}/go" "${destination}/go"
installed=true
printf '%s\n' "${destination}/go/bin"
