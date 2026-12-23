#!/usr/bin/env bash
# Rehearse the activated SDL checkout (#1897). #1804 retires this script.
# Usage: candidate.sh CHECKOUT STAGED_SOURCE NEW_DIRECTORY
set -euo pipefail

checkout="$1"
staged="$2"
work="$3"
module="implementations/go"
public="github.com/OpenRAE/rae/${module}"
export GOENV=off GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0
export GOFLAGS="-mod=readonly -buildvcs=false"

# Use the staged module in place of the combined module. Keep the other repository inputs.
mkdir "${work}"
git -C "${checkout}" archive HEAD | tar -x -C "${work}"
mv "${work}/${module}/testdata/consumer" "${work}/consumer"
rm -r "${work:?}/${module}"
cp -R "${staged}/${module}" "${work}/${module}"
test ! -e "${work}/${module}/runtime"
test ! -e "${work}/${module}/internal/parity"

go -C "${work}/${module}" mod download
go -C "${work}/${module}" mod verify

# Install the server, and do an SDL compilation and a plan through the protocol.
mkdir "${work}/bin"
GOBIN="${work}/bin" go -C "${work}/${module}" install -trimpath ./cmd/raes-mcp
sha256sum "${work}/bin/raes-mcp"
coproc "${work}/bin/raes-mcp"
server_pid="${COPROC_PID}"
server_input="${COPROC[1]}"
server_output="${COPROC[0]}"
request() {
  printf '%s\n' "$1" >&"${server_input}"
  IFS= read -r -t 120 reply <&"${server_output}"
}
call() {
  request "$(jq -nc --arg tool "$1" --rawfile source "${work}/docs/public/_static/examples/first-scenario.sdl.yaml" \
    '{jsonrpc: "2.0", id: 2, method: "tools/call", params: {name: $tool, arguments: {sdl_content: $source}}}')"
  jq -e ".id == 2 and (.result.isError | not) and (.result.content[0].text | fromjson | $2)" <<< "${reply}" > /dev/null
}
request '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"sdl-candidate","version":"1"}}}'
jq -e '.id == 1 and .result.serverInfo.name == "raes"' <<< "${reply}" > /dev/null
printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/initialized"}' >&"${server_input}"
call sdl_compile '.diagnostics == [] and .runtime_model.domains.provisioning.nodes == 1'
call sdl_plan '(.claim_boundary | length > 0) and (.diagnostics | type == "array")'
exec {server_input}>&-
wait "${server_pid}"

# Build an external consumer of the public packages against the staged module.
go -C "${work}/consumer" mod edit -replace="${public}=${work}/${module}"
GOFLAGS="-mod=mod -buildvcs=false" go -C "${work}/consumer" mod tidy
test "$(go -C "${work}/consumer" list -m -f '{{.Dir}}' "${public}")" = "${work}/${module}"
go -C "${work}/consumer" test -count=1 ./...

go -C "${work}/${module}" test -count=1 -timeout 20m ./...
