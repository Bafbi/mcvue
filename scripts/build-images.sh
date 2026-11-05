#!/usr/bin/env bash
#
# Build and push the pinger and lister images with BuildKit.
#
# Environment:
#   IMAGE_TAG        Override the derived git tag.
#   BUILDKIT_ADDR    BuildKit address (default tcp://127.0.0.1:1234).
#   PLATFORMS        Target platforms (default linux/amd64). The first
#                    positional argument overrides this value.
#   REGISTRY         Push registry (default zot.deepmine-core.svc:5000).
#   BUILDCTL         Path to buildctl (default: PATH, then mise).
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091 # common.sh is checked separately by scripts/*.sh
source "${SCRIPT_DIR}/common.sh"

BUILDKIT_ADDR="${BUILDKIT_ADDR:-tcp://127.0.0.1:1234}"
PLATFORMS="${1:-${PLATFORMS:-linux/amd64}}"
REGISTRY="${REGISTRY:-zot.deepmine-core.svc:5000}"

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

BUILDCTL_BIN="$(resolve_buildctl)"
TAG="$(resolve_tag)"

build_image() {
  local name="${1:?image name is required}"
  local dockerfile_dir="${2:?dockerfile directory is required}"
  local ref="${REGISTRY}/mcvue/${name}:${TAG}"

  log "Building ${ref} for ${PLATFORMS}"
  "${BUILDCTL_BIN}" --addr "${BUILDKIT_ADDR}" build \
    --frontend dockerfile.v1 \
    --local "context=${REPO_ROOT}" \
    --local "dockerfile=${REPO_ROOT}/${dockerfile_dir}" \
    --opt filename=Dockerfile \
    --opt "platform=${PLATFORMS}" \
    --progress=plain \
    --output "type=image,name=${ref},push=true"

  printf '%s\n' "${ref}"
}

IMAGE_REFS=()
IMAGE_REFS+=("$(build_image pinger pinger)")
IMAGE_REFS+=("$(build_image lister lister)")

printf '\nPushed images:\n'
for ref in "${IMAGE_REFS[@]}"; do
  printf '  %s\n' "${ref}"
done
