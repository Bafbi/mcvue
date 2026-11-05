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
#   OPENOBSERVE_TIMEOUT  OpenObserve StatefulSet timeout (default 300s).
#   JOB_TIMEOUT   Once-job timeout in seconds (default 300).
#   OPENOBSERVE_EMAIL / OPENOBSERVE_PASSWORD  First-install root credentials
#                   (defaults: admin@mcvue.local and a random 24-byte hex value).
#   KUBECTL       kubectl executable override.
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091 # common.sh is checked separately by scripts/*.sh
source "${SCRIPT_DIR}/common.sh"

NAMESPACE="${NAMESPACE:-mcvue-audit}"
WAIT_TIMEOUT="${WAIT_TIMEOUT:-180s}"
OPENOBSERVE_TIMEOUT="${OPENOBSERVE_TIMEOUT:-300s}"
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

ensure_openobserve_secret() {
  local email pass basic

  if "${KUBECTL_BIN}" -n "${NAMESPACE}" get secret openobserve-auth >/dev/null 2>&1; then
    email="$("${KUBECTL_BIN}" -n "${NAMESPACE}" get secret openobserve-auth \
      -o jsonpath='{.data.ZO_ROOT_USER_EMAIL}' | base64 -d)"
    pass="$("${KUBECTL_BIN}" -n "${NAMESPACE}" get secret openobserve-auth \
      -o jsonpath='{.data.ZO_ROOT_USER_PASSWORD}' | base64 -d)"
    [[ -n "${email}" && -n "${pass}" ]] || die "openobserve-auth exists but lacks root credentials"
    log "Using existing openobserve-auth secret"
  else
    email="${OPENOBSERVE_EMAIL:-admin@mcvue.local}"
    # OpenObserve requires upper/lower/digit/special on first boot.
    pass="${OPENOBSERVE_PASSWORD:-Mcv-$(openssl rand -hex 16)-9!}"
    log "Creating openobserve-auth secret"
  fi

  basic="$(printf '%s:%s' "${email}" "${pass}" | base64 | tr -d '\n')"
  "${KUBECTL_BIN}" -n "${NAMESPACE}" create secret generic openobserve-auth \
    --from-literal=ZO_ROOT_USER_EMAIL="${email}" \
    --from-literal=ZO_ROOT_USER_PASSWORD="${pass}" \
    --from-literal=OPENOBSERVE_BASIC_AUTH="${basic}" \
    --dry-run=client -o yaml | "${KUBECTL_BIN}" apply -f -
}

OVERLAY_DIR="$(make_overlay "${TAG}")"
trap 'rm -rf "${OVERLAY_DIR}"' EXIT

"${KUBECTL_BIN}" apply -f "${REPO_ROOT}/deploy/k8s/namespace.yaml"
ensure_openobserve_secret
"${KUBECTL_BIN}" -n "${NAMESPACE}" delete job pinger-once lister-once --ignore-not-found
"${KUBECTL_BIN}" apply -k "${OVERLAY_DIR}"

log "Waiting for statefulset/openobserve"
"${KUBECTL_BIN}" -n "${NAMESPACE}" rollout status statefulset/openobserve \
  --timeout="${OPENOBSERVE_TIMEOUT}"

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
"${KUBECTL_BIN}" -n "${NAMESPACE}" get statefulsets,deployments,services,jobs,pods,ingress
