#!/usr/bin/env bash
#
# Build and push the pinger and lister images with BuildKit.
#
# Two transports are supported:
#   * exec (default): stream the working tree into the in-cluster buildkitd pod
#     and run buildctl over its unix socket. This is the most reliable path for
#     this cluster (kubectl port-forward resets long gRPC build streams).
#   * tcp: use an existing BuildKit gRPC endpoint such as tcp://127.0.0.1:1234.
#     Set BUILDKIT_ADDR to select this mode.
#
# Environment:
#   IMAGE_TAG          Override the derived git tag.
#   BUILDKIT_MODE      exec (default) or tcp.
#   BUILDKIT_ADDR      BuildKit gRPC address (tcp mode only).
#   BUILDKIT_NAMESPACE Namespace containing buildkitd (default deepmine-build).
#   BUILDKIT_POD       buildkitd pod name (default: auto-detected by label).
#   PLATFORMS          Target platforms (default linux/amd64). The first
#                      positional argument overrides this value.
#   REGISTRY           Push registry (default zot.deepmine-core.svc:5000).
#   BUILDCTL           Path to buildctl (tcp mode only; default PATH, then mise).
#   KUBECTL            Path to kubectl (exec mode; default PATH, then mise).
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091 # common.sh is checked separately by scripts/*.sh
source "${SCRIPT_DIR}/common.sh"

PLATFORMS="${1:-${PLATFORMS:-linux/amd64}}"
REGISTRY="${REGISTRY:-zot.deepmine-core.svc:5000}"
BUILDKIT_NAMESPACE="${BUILDKIT_NAMESPACE:-deepmine-build}"
BUILDKIT_ADDR="${BUILDKIT_ADDR:-}"
if [[ -n "${BUILDKIT_ADDR}" ]]; then
  BUILDKIT_MODE="${BUILDKIT_MODE:-tcp}"
else
  BUILDKIT_MODE="${BUILDKIT_MODE:-exec}"
fi
TAG="$(resolve_tag)"

REMOTE_CONTEXT=""
cleanup() {
  if [[ -n "${REMOTE_CONTEXT}" ]]; then
    "${KUBECTL_BIN}" -n "${BUILDKIT_NAMESPACE}" exec "${BUILDKIT_POD}" -- \
      rm -rf "${REMOTE_CONTEXT}" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

resolve_buildctl() {
  if [[ -n "${BUILDCTL:-}" ]]; then
    printf '%s\n' "${BUILDCTL}"
    return 0
  fi
  if command -v buildctl >/dev/null 2>&1; then
    command -v buildctl
    return 0
  fi
  if command -v mise >/dev/null 2>&1; then
    mise which buildctl 2>/dev/null && return 0
  fi
  die "buildctl not found; install it (mise install) or set BUILDCTL"
}

resolve_buildkit_pod() {
  if [[ -n "${BUILDKIT_POD:-}" ]]; then
    printf '%s\n' "${BUILDKIT_POD}"
    return 0
  fi
  local pod
  pod="$("${KUBECTL_BIN}" -n "${BUILDKIT_NAMESPACE}" get pod \
    -l app.kubernetes.io/name=buildkitd \
    -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)"
  [[ -n "${pod}" ]] || die "no buildkitd pod found in namespace ${BUILDKIT_NAMESPACE}"
  printf '%s\n' "${pod}"
}

if [[ "${BUILDKIT_MODE}" == "tcp" ]]; then
  BUILDCTL_BIN="$(resolve_buildctl)"
  [[ -n "${BUILDKIT_ADDR}" ]] || die "BUILDKIT_ADDR is required in tcp mode"
else
  [[ "${BUILDKIT_MODE}" == "exec" ]] || die "BUILDKIT_MODE must be exec or tcp"
  KUBECTL_BIN="$(resolve_kubectl)"
  BUILDKIT_POD="$(resolve_buildkit_pod)"
  REMOTE_CONTEXT="/tmp/mcvue-build-${TAG}-$$"
  log "Uploading working tree to ${BUILDKIT_NAMESPACE}/${BUILDKIT_POD}:${REMOTE_CONTEXT}"
  tar -C "${REPO_ROOT}" \
    --exclude=./.git \
    --exclude=./lister/node_modules \
    --exclude=./deploy \
    --exclude=./docs \
    --exclude=./test \
    --exclude=./.github \
    --exclude=./audit-report.html \
    -cf - . |
    "${KUBECTL_BIN}" -n "${BUILDKIT_NAMESPACE}" exec -i "${BUILDKIT_POD}" -- \
      sh -c "rm -rf '${REMOTE_CONTEXT}' && mkdir -p '${REMOTE_CONTEXT}' && tar -xf - -C '${REMOTE_CONTEXT}'"
fi

build_image() {
  local name="${1:?image name is required}"
  local dockerfile_dir="${2:?dockerfile directory is required}"
  local ref="${REGISTRY}/mcvue/${name}:${TAG}"
  local -a cmd

  log "Building ${ref} for ${PLATFORMS}"
  if [[ "${BUILDKIT_MODE}" == "exec" ]]; then
    cmd=(
      "${KUBECTL_BIN}" -n "${BUILDKIT_NAMESPACE}" exec "${BUILDKIT_POD}" --
      buildctl --addr unix:///run/buildkit/buildkitd.sock build
      --frontend dockerfile.v0
      --local "context=${REMOTE_CONTEXT}"
      --local "dockerfile=${REMOTE_CONTEXT}/${dockerfile_dir}"
      --opt filename=Dockerfile
      --opt "platform=${PLATFORMS}"
      --progress=plain
      --output "type=image,name=${ref},push=true"
    )
  else
    cmd=(
      "${BUILDCTL_BIN}" --addr "${BUILDKIT_ADDR}" build
      --frontend dockerfile.v0
      --local "context=${REPO_ROOT}"
      --local "dockerfile=${REPO_ROOT}/${dockerfile_dir}"
      --opt filename=Dockerfile
      --opt "platform=${PLATFORMS}"
      --progress=plain
      --output "type=image,name=${ref},push=true"
    )
  fi

  if ! "${cmd[@]}"; then
    die "build/push failed for ${ref}"
  fi

  printf '%s\n' "${ref}"
}

IMAGE_REFS=()
IMAGE_REFS+=("$(build_image pinger pinger)")
IMAGE_REFS+=("$(build_image lister lister)")

printf '\nPushed images:\n'
for ref in "${IMAGE_REFS[@]}"; do
  printf '  %s\n' "${ref}"
done
