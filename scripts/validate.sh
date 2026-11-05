#!/usr/bin/env bash
#
# Validate the deployed stack end-to-end:
#   * namespace, collector service and all deployments are ready
#   * pinger-once and lister-once jobs are recreated and complete
#   * logs prove a successful ping and a non-empty scrape
#   * the collector received OTLP data from both services
#
# Environment:
#   IMAGE_TAG                  Override the derived git tag.
#   NAMESPACE                  Target namespace (default mcvue-audit).
#   JOB_TIMEOUT                Once-job timeout in seconds (default 300).
#   OTLP_TIMEOUT               Seconds to wait for collector data (default 60).
#   REQUIRE_OTLP               Set to 0 to skip the collector assertion.
#   VALIDATE_TAILNET           Set to 1 to curl the Tailscale ingress from this host.
#   KUBECTL                    kubectl executable override.
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091 # common.sh is checked separately by scripts/*.sh
source "${SCRIPT_DIR}/common.sh"

NAMESPACE="${NAMESPACE:-mcvue-audit}"
JOB_TIMEOUT="${JOB_TIMEOUT:-300}"
OTLP_TIMEOUT="${OTLP_TIMEOUT:-60}"
REQUIRE_OTLP="${REQUIRE_OTLP:-1}"
KUBECTL_BIN="$(resolve_kubectl)"

FAILURES=0
fail() {
  log "FAIL: $*"
  FAILURES=$((FAILURES + 1))
}

if ! "${KUBECTL_BIN}" get namespace "${NAMESPACE}" >/dev/null 2>&1; then
  die "namespace ${NAMESPACE} does not exist; run scripts/deploy.sh first"
fi

# Validate the tag that is actually deployed unless the caller pins one. This
# keeps validation read-only with respect to Deployments.
if [[ -z "${IMAGE_TAG:-}" ]]; then
  DEPLOYED_IMAGE="$("${KUBECTL_BIN}" -n "${NAMESPACE}" get deployment pinger \
    -o jsonpath='{.spec.template.spec.containers[0].image}' 2>/dev/null || true)"
  [[ -n "${DEPLOYED_IMAGE}" ]] || die "cannot determine the deployed pinger image; run scripts/deploy.sh first"
  IMAGE_TAG="${DEPLOYED_IMAGE##*:}"
fi
TAG="${IMAGE_TAG}"
JOBS_OVERLAY_DIR="$(make_jobs_overlay "${TAG}")"
trap 'rm -rf "${JOBS_OVERLAY_DIR}"' EXIT

log "Validating namespace ${NAMESPACE} (IMAGE_TAG=${TAG})"

if ! "${KUBECTL_BIN}" -n "${NAMESPACE}" get service otel-collector >/dev/null 2>&1; then
  die "service/otel-collector is missing in namespace ${NAMESPACE}"
fi

for deployment in otel-collector pinger lister; do
  log "Waiting for deployment/${deployment}"
  if ! "${KUBECTL_BIN}" -n "${NAMESPACE}" rollout status \
    "deployment/${deployment}" --timeout="${JOB_TIMEOUT}s"; then
    fail "deployment/${deployment} is not ready"
  fi
done
if ((FAILURES > 0)); then
  exit 1
fi

log "Recreating once-jobs"
"${KUBECTL_BIN}" -n "${NAMESPACE}" delete job pinger-once lister-once --ignore-not-found
"${KUBECTL_BIN}" apply -k "${JOBS_OVERLAY_DIR}"

wait_for_job() {
  local job="${1:?job is required}"
  local deadline=$((SECONDS + JOB_TIMEOUT))
  local conditions

  while ((SECONDS < deadline)); do
    conditions="$("${KUBECTL_BIN}" -n "${NAMESPACE}" get "job/${job}" \
      -o jsonpath='{range .status.conditions[*]}{.type}={.status} {end}' 2>/dev/null || true)"
    if [[ "${conditions}" == *"Complete=True"* ]]; then
      return 0
    fi
    if [[ "${conditions}" == *"Failed=True"* ]]; then
      return 1
    fi
    sleep 5
  done
  return 1
}

for job in pinger-once lister-once; do
  log "Waiting for job/${job} (${JOB_TIMEOUT}s)"
  if ! wait_for_job "${job}"; then
    "${KUBECTL_BIN}" -n "${NAMESPACE}" describe "job/${job}" || true
    "${KUBECTL_BIN}" -n "${NAMESPACE}" logs "job/${job}" --all-containers=true || true
    fail "job/${job} did not complete successfully"
  fi
done
if ((FAILURES > 0)); then
  exit 1
fi

# Only consider collector records produced after this validation run so a
# previous run within the collector's log window cannot produce a false green.
JOB_START="$("${KUBECTL_BIN}" -n "${NAMESPACE}" get job pinger-once \
  -o jsonpath='{.status.startTime}' 2>/dev/null || true)"
[[ -n "${JOB_START}" ]] || die "cannot determine pinger-once start time"

PINGER_LOGS="$("${KUBECTL_BIN}" -n "${NAMESPACE}" logs job/pinger-once --all-containers=true)"
LISTER_LOGS="$("${KUBECTL_BIN}" -n "${NAMESPACE}" logs job/lister-once --all-containers=true)"

printf '\n===== pinger-once logs =====\n%s\n' "${PINGER_LOGS}"
printf '\n===== lister-once logs =====\n%s\n' "${LISTER_LOGS}"

if ! grep -Eq 'Ping success.*"server": "chunklock-live"' <<<"${PINGER_LOGS}"; then
  fail "pinger did not report a successful ping for chunklock-live"
fi
if grep -Eq 'Ping failed.*"server": "lorania-srv"' <<<"${PINGER_LOGS}"; then
  fail "pinger failed for lorania-srv (SRV target)"
fi

if ! grep -Fq "Scrape completed" <<<"${LISTER_LOGS}"; then
  fail "lister did not report a completed scrape"
fi
ENTRIES="$(grep -oE '"entries":[0-9]+' <<<"${LISTER_LOGS}" | tail -n 1 | cut -d: -f2 || true)"
if [[ -z "${ENTRIES}" || "${ENTRIES}" -le 0 ]]; then
  fail "lister scrape returned no entries"
else
  log "Lister scraped ${ENTRIES} entries"
fi

if ((FAILURES > 0)); then
  exit 1
fi

if [[ "${REQUIRE_OTLP}" == "1" ]]; then
  log "Checking OTLP data in otel-collector logs (timeout ${OTLP_TIMEOUT}s)"
  OTLP_OK=0
  deadline=$((SECONDS + OTLP_TIMEOUT))
  while ((SECONDS < deadline)); do
    COLLECTOR_LOGS="$("${KUBECTL_BIN}" -n "${NAMESPACE}" logs deployment/otel-collector \
      --since-time="${JOB_START}" --tail=-1 2>/dev/null || true)"
    if grep -Eq 'service\.name.*pinger-once' <<<"${COLLECTOR_LOGS}" &&
      grep -Eq 'service\.name.*lister-once' <<<"${COLLECTOR_LOGS}"; then
      OTLP_OK=1
      break
    fi
    sleep 5
  done
  if [[ "${OTLP_OK}" != "1" ]]; then
    fail "otel-collector did not log OTLP data from the pinger-once and lister-once jobs"
  fi
else
  log "REQUIRE_OTLP=0: skipping collector assertion"
fi

if [[ "${VALIDATE_TAILNET:-0}" == "1" ]]; then
  INGRESS_HOST="$("${KUBECTL_BIN}" -n "${NAMESPACE}" get ingress otel-collector \
    -o jsonpath='{.status.loadBalancer.ingress[0].hostname}' 2>/dev/null || true)"
  if [[ -z "${INGRESS_HOST}" ]]; then
    fail "ingress/otel-collector has no Tailscale hostname"
  else
    log "Checking Tailscale ingress https://${INGRESS_HOST}/"
    if ! curl -fsS --max-time 20 "https://${INGRESS_HOST}/" >/dev/null; then
      fail "Tailscale ingress did not return a healthy response"
    fi
  fi
else
  log "VALIDATE_TAILNET=0: skipping Tailscale ingress check"
fi

if ((FAILURES > 0)); then
  exit 1
fi

log "Validation succeeded"
