#!/usr/bin/env bash
# shellcheck shell=bash
#
# Shared helpers for the delivery scripts. Sourced, never executed directly.

set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd -- "${SCRIPT_DIR}/.." && pwd)"
readonly SCRIPT_DIR REPO_ROOT

log() {
  printf '[%s] %s\n' "${0##*/}" "$*" >&2
}

die() {
  log "ERROR: $*"
  exit 1
}

# resolve_tag prints IMAGE_TAG when set, otherwise <short-sha>[-dirty].
resolve_tag() {
  if [[ -n "${IMAGE_TAG:-}" ]]; then
    printf '%s\n' "${IMAGE_TAG}"
    return 0
  fi

  local sha
  if ! sha="$(git -C "${REPO_ROOT}" rev-parse --short HEAD 2>/dev/null)"; then
    die "IMAGE_TAG is unset and git metadata is unavailable"
  fi

  if [[ -n "$(git -C "${REPO_ROOT}" status --porcelain)" ]]; then
    printf '%s-dirty\n' "${sha}"
  else
    printf '%s\n' "${sha}"
  fi
}

# resolve_kubectl prints the kubectl executable to use.
resolve_kubectl() {
  if [[ -n "${KUBECTL:-}" ]]; then
    printf '%s\n' "${KUBECTL}"
    return 0
  fi
  if command -v kubectl >/dev/null 2>&1; then
    command -v kubectl
    return 0
  fi
  if command -v mise >/dev/null 2>&1; then
    mise which kubectl 2>/dev/null && return 0
  fi
  die "kubectl not found; install it or set KUBECTL"
}

# make_overlay <tag> prints the path of a temporary kustomize overlay that
# rewrites the image references to the cluster-internal registry.
make_overlay() {
  local tag="${1:?tag is required}"
  local registry="${REGISTRY_INTERNAL:-registry.internal}"
  local dir

  dir="$(mktemp -d "${REPO_ROOT}/deploy/.kustomize-overlay.XXXXXX")"
  cat >"${dir}/kustomization.yaml" <<EOF
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
namespace: ${NAMESPACE:-mcvue-audit}
resources:
  - ../k8s
images:
  - name: mcvue/pinger
    newName: ${registry}/mcvue/pinger
    newTag: ${tag}
  - name: mcvue/lister
    newName: ${registry}/mcvue/lister
    newTag: ${tag}
EOF
  printf '%s\n' "${dir}"
}

# make_jobs_overlay <tag> prints the path of a temporary kustomize overlay that
# renders only the once-validation Jobs. Used by validate.sh so a validation
# run can never rewrite a healthy Deployment to a missing image tag.
make_jobs_overlay() {
  local tag="${1:?tag is required}"
  local registry="${REGISTRY_INTERNAL:-registry.internal}"
  local dir

  dir="$(mktemp -d "${REPO_ROOT}/deploy/.kustomize-jobs.XXXXXX")"
  cat >"${dir}/kustomization.yaml" <<EOF
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
namespace: ${NAMESPACE:-mcvue-audit}
resources:
  - ../k8s/jobs
images:
  - name: mcvue/pinger
    newName: ${registry}/mcvue/pinger
    newTag: ${tag}
  - name: mcvue/lister
    newName: ${registry}/mcvue/lister
    newTag: ${tag}
EOF
  printf '%s\n' "${dir}"
}
