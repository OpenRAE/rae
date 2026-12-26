#!/usr/bin/env bash
# Project-specific implementation checks.
# Sourced by the user-level verify-implementation.sh Stop hook.
# $CHANGED is passed in as an env var containing the git diff file list.
# Output any failure reasons to stdout; empty output = all checks pass.

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"

for tool in repo-policy requirement-governance; do
  if ! output=$(GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly \
    go -C "$ROOT/implementations/tooling/go" run ./cmd/policycheck -tool "$tool" -repo-root "$ROOT" 2>&1); then
    printf '%s failed: %s' "$tool" "$(printf '%s' "$output" | tr '\n' ' ')"
    exit 0
  fi
done
