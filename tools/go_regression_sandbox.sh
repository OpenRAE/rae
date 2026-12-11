#!/usr/bin/env bash
# Launch regression replays and checkout-free contract tests in isolation.
set -euo pipefail

docker_sandbox() {
  [[ "${RAES_GO_TEST_SANDBOX_IMAGE}" =~ ^docker\.io/library/ubuntu@sha256:[0-9a-f]{64}$ ]]
  exec /usr/bin/docker run --rm --init --pull=never --network none --read-only \
    --cap-drop ALL --security-opt no-new-privileges --pids-limit 512 \
    --user "$(id -u):$(id -g)" --tmpfs /tmp:rw,exec,nosuid,nodev,mode=1777 \
    --env HOME=/tmp --env TMPDIR=/tmp "$@"
}

isolation=(
  --unshare-all --unshare-user --disable-userns --die-with-parent --new-session --clearenv
  --ro-bind /usr /usr --symlink usr/lib /lib --symlink usr/lib64 /lib64
  --ro-bind /etc/ld.so.cache /etc/ld.so.cache --dev /dev --proc /proc --tmpfs /tmp
  --setenv HOME /tmp --setenv TMPDIR /tmp
)

if [[ "${1:-}" == --contract-test ]]; then
  shift
  binary="${1:?Supply the absolute path of a built contract test.}"
  [[ "${binary}" == /* && -f "${binary}" && ! -L "${binary}" ]]
  shift
  if [[ -n "${RAES_GO_TEST_SANDBOX_IMAGE:-}" ]]; then
    docker_sandbox --volume "${binary}:/contract.test:ro" --workdir /tmp \
      "${RAES_GO_TEST_SANDBOX_IMAGE}" /usr/bin/timeout --kill-after=5s 5m /contract.test "$@"
  fi
  exec /usr/bin/bwrap "${isolation[@]}" \
    --ro-bind "${binary}" /contract.test --chdir /tmp /contract.test "$@"
fi

case "${1:-}" in
  test) command=(/go/bin/go "$@") ;;
  --probe)
    [[ $# -eq 1 ]]
    command=(/usr/bin/bash -c '[[ -w /tmp && ! -w /replay && ! -w /home && ! -w /run ]]')
    ;;
  *) echo 'The sandbox only runs Go tests.' >&2; exit 2 ;;
esac

replay_root=$(git rev-parse --show-toplevel)
replay_dir=$(pwd -P)
if [[ "${replay_dir}" != "${replay_root}" && "${replay_dir}" != "${replay_root}/"* ]]; then
  echo 'The Go replay directory is outside its worktree.' >&2
  exit 2
fi

: "${RAES_REPLAY_GOROOT:?Set the trusted Go root.}"
: "${RAES_REPLAY_MODCACHE:?Set the prepared Go module cache.}"

if [[ -n "${RAES_GO_TEST_SANDBOX_IMAGE:-}" ]]; then
  docker_sandbox \
    --volume "${RAES_REPLAY_GOROOT}:/go:ro" \
    --volume "${RAES_REPLAY_MODCACHE}:/modules:ro" \
    --volume "${replay_root}:/replay:ro" --workdir "/replay${replay_dir#"${replay_root}"}" \
    --env PATH=/go/bin:/usr/bin --env GOENV=off --env GOROOT=/go --env GOWORK=off \
    --env GOTOOLCHAIN=local --env GOFLAGS=-mod=readonly --env GOCACHE=/tmp/go-cache \
    --env GOMODCACHE=/modules --env GOPROXY=off --env GOSUMDB=off \
    "${RAES_GO_TEST_SANDBOX_IMAGE}" /usr/bin/timeout --kill-after=5s 10m "${command[@]}"
fi

exec /usr/bin/bwrap "${isolation[@]}" \
  --ro-bind "${RAES_REPLAY_GOROOT}" /go \
  --ro-bind "${RAES_REPLAY_MODCACHE}" /modules \
  --ro-bind "${replay_root}" /replay --chdir "/replay${replay_dir#"${replay_root}"}" \
  --setenv PATH /go/bin:/usr/bin \
  --setenv GOENV off --setenv GOROOT /go --setenv GOWORK off \
  --setenv GOTOOLCHAIN local --setenv GOFLAGS -mod=readonly \
  --setenv GOCACHE /tmp/go-cache --setenv GOMODCACHE /modules \
  --setenv GOPROXY off --setenv GOSUMDB off \
  "${command[@]}"
