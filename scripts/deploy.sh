#!/usr/bin/env bash
#
# Build (unless SKIP_BUILD=1) and deploy the mcvue stack to the mcvue-audit
# namespace. Images are pulled as registry.internal/mcvue/<name>:<tag>.
#
# Environment:
#   IMAGE_TAG     Override the derived git tag.
#   SKIP_BUILD    Set to 1 to use already-pushed images.
#   NAMESPACE     Target namespace (default mcvue-audit).
#   WAIT_TIMEOUT  Rollout timeout (default 180s).
#   JOB_TIMEOUT   Once-job timeout in seconds (default 300).
#   KUBECTL       kubectl executable override.
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091 # common.sh is checked separately by scripts/*.sh
source "${SCRIPT_DIR}/common.sh"

NAMESPACE="${NAMESPACE:-mcvue-audit}"
WAIT_TIMEOUT="${WAIT_TIMEOUT:-180s}"
JOB_TIMEOUT="${JOB_TIMEOUT:-300}"
KUBECTL_BIN="$(resolve_kubectl)"
TAG="$(resolve_tag)"

# The build pushes to REGISTRY, while the cluster pulls through
# REGISTRY_INTERNAL. Fail fast instead of deploying an unpullable tag when a
# custom push registry is configured without a corresponding pull name.
if [[ "${REGISTRY:-zot.deepmine-core.svc:5000}" != "zot.deepmine-core.svc:5000" && -z "${REGISTRY_INTERNAL:-}" ]]; then
  die "REGISTRY is custom but REGISTRY_INTERNAL is unset; set the in-cluster pull registry"
fi

log "Deploying IMAGE_TAG=${TAG} to namespace ${NAMESPACE}"

if [[ "${SKIP_BUILD:-0}" == "1" ]]; then
  log "SKIP_BUILD=1: using existing images"
else
  IMAGE_TAG="${TAG}" "${SCRIPT_DIR}/build-images.sh"
fi

OVERLAY_DIR="$(make_overlay "${TAG}")"
trap 'rm -rf "${OVERLAY_DIR}"' EXIT

"${KUBECTL_BIN}" apply -f "${REPO_ROOT}/deploy/k8s/namespace.yaml"
"${KUBECTL_BIN}" -n "${NAMESPACE}" delete job pinger-once lister-once --ignore-not-found
"${KUBECTL_BIN}" apply -k "${OVERLAY_DIR}"

for deployment in otel-collector pinger lister; do
  log "Waiting for deployment/${deployment}"
  "${KUBECTL_BIN}" -n "${NAMESPACE}" rollout status "deployment/${deployment}" \
    --timeout="${WAIT_TIMEOUT}"
done

for job in pinger-once lister-once; do
  log "Waiting for job/${job} (${JOB_TIMEOUT}s)"
  if ! "${KUBECTL_BIN}" -n "${NAMESPACE}" wait \
    --for=condition=complete "job/${job}" --timeout="${JOB_TIMEOUT}s"; then
    "${KUBECTL_BIN}" -n "${NAMESPACE}" describe "job/${job}" || true
    "${KUBECTL_BIN}" -n "${NAMESPACE}" logs "job/${job}" --all-containers=true || true
    die "job/${job} did not complete"
  fi
done

log "Deployment status:"
"${KUBECTL_BIN}" -n "${NAMESPACE}" get deployments,services,jobs,pods
