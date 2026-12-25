#!/usr/bin/env bash
# Set up the development container from a checkout. The image has no Go command:
# this script gets the locked toolchain, then runs the repository setup command.
set -euo pipefail
umask 077

root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
stage="$(mktemp -d)"
trap 'rm -rf -- "${stage}"' EXIT

commands="$(bash "${root}/implementations/tooling/install-go.sh" container-ubuntu-24.04-x86_64 "${stage}/toolchain")"
export GOENV=off GOWORK=off GOTOOLCHAIN=local
"${commands}/go" -C "${root}/implementations/tooling/go" build -mod=readonly -trimpath -o "${stage}/devartifact" ./cmd/devartifact
"${stage}/devartifact" -repo-root "${root}" devcontainer-setup
