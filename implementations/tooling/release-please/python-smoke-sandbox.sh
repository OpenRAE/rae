#!/usr/bin/env bash
# Source this file in the release build job; only installed candidates execute here.
run_release_python_smoke() {
  local prefix
  case "${1:-}" in
    "${SMOKE_VENV}/bin/raes"|"${SMOKE_VENV}/bin/python") ;;
    *) return 1 ;;
  esac
  prefix="$(/usr/bin/readlink -f "${RELEASE_SMOKE_PYTHON_PREFIX}")" || return 1
  test -n "${prefix}" && test "${prefix}" != / || return 1
  /usr/bin/bwrap \
    --unshare-all --unshare-user --disable-userns --die-with-parent --new-session --clearenv --cap-drop ALL \
    --ro-bind /usr /usr --ro-bind-try /lib /lib --ro-bind-try /lib64 /lib64 \
    --ro-bind-try /etc/ld.so.cache /etc/ld.so.cache \
    --dev /dev --proc /proc --tmpfs /tmp \
    --ro-bind "${prefix}" "${prefix}" \
    --ro-bind "${prefix}" "${RELEASE_SMOKE_PYTHON_PREFIX}" \
    --ro-bind "${SMOKE_VENV}" "${SMOKE_VENV}" \
    --ro-bind-try "${RELEASE_SMOKE_REPORT}" /report/conformance.json \
    --chdir /tmp --setenv HOME /tmp --setenv TMPDIR /tmp --setenv PATH /nonexistent \
    --setenv LANG C.UTF-8 --setenv LC_ALL C.UTF-8 \
    --setenv EXPECTED_VERSION "${EXPECTED_TAG#v}" --setenv REPORT_PATH /report/conformance.json \
    -- "$@"
}
