#!/usr/bin/env bash
# Launch regression replays and checkout-free contract tests in Bubblewrap.
set -euo pipefail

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
  exec /usr/bin/bwrap "${isolation[@]}" \
    --ro-bind "${binary}" /contract.test --chdir /tmp /contract.test "$@"
fi

case "${1:-}" in
  test) command=(/go/bin/go "$@") ;;
  --probe)
    [[ $# -eq 1 ]]
    command=(/usr/bin/bash -c '[[ -w /tmp && ! -w /replay && ! -e /home && ! -e /run ]]')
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
