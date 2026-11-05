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
#   REQUIRE_ALL_PINGER_TARGETS Set to 1 to fail on any failed ping target.
#   KUBECTL                    kubectl executable override.
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091 # common.sh is checked separately by scripts/*.sh
source "${SCRIPT_DIR}/common.sh"

NAMESPACE="${NAMESPACE:-mcvue-audit}"
JOB_TIMEOUT="${JOB_TIMEOUT:-300}"
OTLP_TIMEOUT="${OTLP_TIMEOUT:-60}"
REQUIRE_OTLP="${REQUIRE_OTLP:-1}"
REQUIRE_ALL_PINGER_TARGETS="${REQUIRE_ALL_PINGER_TARGETS:-0}"
KUBECTL_BIN="$(resolve_kubectl)"
TAG="$(resolve_tag)"

FAILURES=0
fail() {
  log "FAIL: $*"
  FAILURES=$((FAILURES + 1))
}

OVERLAY_DIR="$(make_overlay "${TAG}")"
trap 'rm -rf "${OVERLAY_DIR}"' EXIT

log "Validating namespace ${NAMESPACE} (IMAGE_TAG=${TAG})"

if ! "${KUBECTL_BIN}" get namespace "${NAMESPACE}" >/dev/null 2>&1; then
  die "namespace ${NAMESPACE} does not exist; run scripts/deploy.sh first"
fi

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
"${KUBECTL_BIN}" apply -k "${OVERLAY_DIR}"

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

PINGER_LOGS="$("${KUBECTL_BIN}" -n "${NAMESPACE}" logs job/pinger-once --all-containers=true)"
LISTER_LOGS="$("${KUBECTL_BIN}" -n "${NAMESPACE}" logs job/lister-once --all-containers=true)"

printf '\n===== pinger-once logs =====\n%s\n' "${PINGER_LOGS}"
printf '\n===== lister-once logs =====\n%s\n' "${LISTER_LOGS}"

if ! grep -Fq "Ping success for survival-local" <<<"${PINGER_LOGS}"; then
  fail "pinger did not report a successful ping for survival-local"
fi
if grep -Fq "Ping failed for lorania-srv" <<<"${PINGER_LOGS}"; then
  if [[ "${REQUIRE_ALL_PINGER_TARGETS}" == "1" ]]; then
    fail "pinger failed for lorania-srv (SRV target)"
  else
    log "WARN: lorania-srv did not answer on plain TCP/25565; local target validated (set REQUIRE_ALL_PINGER_TARGETS=1 to require it)"
  fi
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
      --since=15m --tail=-1 2>/dev/null || true)"
    if grep -Eq 'service\.name.*pinger' <<<"${COLLECTOR_LOGS}" &&
      grep -Eq 'service\.name.*lister' <<<"${COLLECTOR_LOGS}"; then
      OTLP_OK=1
      break
    fi
    sleep 5
  done
  if [[ "${OTLP_OK}" != "1" ]]; then
    fail "otel-collector did not log OTLP data for both pinger and lister"
  fi
else
  log "REQUIRE_OTLP=0: skipping collector assertion"
fi

if ((FAILURES > 0)); then
  exit 1
fi

log "Validation succeeded"
