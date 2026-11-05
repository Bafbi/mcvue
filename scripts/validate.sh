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
#   REQUIRE_DISCOVERY          Set to 0 to skip the lister-driven target assertions.
#   REQUIRE_OPENOBSERVE        Set to 0 to skip the OpenObserve assertions.
#   REQUIRE_OPENOBSERVE_METRICS Set to 1 to require metric streams (default 0).
#   REQUIRE_DASHBOARD           Set to 0 to skip the dashboard-by-title assertion.
#   OPENOBSERVE_TIMEOUT        Seconds to wait for OpenObserve data (default 60).
#   VALIDATE_TAILNET           Set to 1 to curl the Tailscale ingresses from this host.
#   KUBECTL                    kubectl executable override.
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091 # common.sh is checked separately by scripts/*.sh
source "${SCRIPT_DIR}/common.sh"

NAMESPACE="${NAMESPACE:-mcvue-audit}"
JOB_TIMEOUT="${JOB_TIMEOUT:-300}"
OTLP_TIMEOUT="${OTLP_TIMEOUT:-60}"
REQUIRE_OTLP="${REQUIRE_OTLP:-1}"
REQUIRE_DISCOVERY="${REQUIRE_DISCOVERY:-1}"
REQUIRE_OPENOBSERVE="${REQUIRE_OPENOBSERVE:-1}"
REQUIRE_OPENOBSERVE_METRICS="${REQUIRE_OPENOBSERVE_METRICS:-0}"
REQUIRE_DASHBOARD="${REQUIRE_DASHBOARD:-1}"
OPENOBSERVE_TIMEOUT="${OPENOBSERVE_TIMEOUT:-60}"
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
OPENOBSERVE_PF_PID=""
OPENOBSERVE_PF_LOG=""
LISTER_PF_PID=""
LISTER_PF_LOG=""
cleanup() {
  if [[ -n "${OPENOBSERVE_PF_PID}" ]]; then
    kill "${OPENOBSERVE_PF_PID}" >/dev/null 2>&1 || true
  fi
  if [[ -n "${OPENOBSERVE_PF_LOG}" ]]; then
    rm -f "${OPENOBSERVE_PF_LOG}"
  fi
  if [[ -n "${LISTER_PF_PID}" ]]; then
    kill "${LISTER_PF_PID}" >/dev/null 2>&1 || true
  fi
  if [[ -n "${LISTER_PF_LOG}" ]]; then
    rm -f "${LISTER_PF_LOG}"
  fi
  rm -rf "${JOBS_OVERLAY_DIR}"
}
trap cleanup EXIT

log "Validating namespace ${NAMESPACE} (IMAGE_TAG=${TAG})"

if ! "${KUBECTL_BIN}" -n "${NAMESPACE}" get service otel-collector >/dev/null 2>&1; then
  die "service/otel-collector is missing in namespace ${NAMESPACE}"
fi
if [[ "${REQUIRE_OPENOBSERVE}" == "1" ]] && ! "${KUBECTL_BIN}" -n "${NAMESPACE}" get service openobserve >/dev/null 2>&1; then
  die "service/openobserve is missing in namespace ${NAMESPACE}"
fi

if [[ "${REQUIRE_OPENOBSERVE}" == "1" ]]; then
  log "Waiting for statefulset/openobserve"
  if ! "${KUBECTL_BIN}" -n "${NAMESPACE}" rollout status statefulset/openobserve \
    --timeout="${JOB_TIMEOUT}s"; then
    fail "statefulset/openobserve is not ready"
  fi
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

if [[ "${REQUIRE_DISCOVERY}" == "1" ]]; then
  log "Checking lister target API and pinger discovery"
  if ! "${KUBECTL_BIN}" -n "${NAMESPACE}" get service lister >/dev/null 2>&1; then
    fail "service/lister is missing"
  else
    LISTER_PF_LOG="$(mktemp)"
    "${KUBECTL_BIN}" -n "${NAMESPACE}" port-forward svc/lister :8080 \
      >"${LISTER_PF_LOG}" 2>&1 &
    LISTER_PF_PID=$!

    LISTER_PORT=""
    for _ in $(seq 1 30); do
      LISTER_PORT="$(grep -oE '127\.0\.0\.1:[0-9]+' "${LISTER_PF_LOG}" | head -n 1 | cut -d: -f2 || true)"
      [[ -n "${LISTER_PORT}" ]] && break
      sleep 1
    done

    if [[ -z "${LISTER_PORT}" ]]; then
      fail "could not establish a port-forward to service/lister"
    else
      LISTER_BASE="http://127.0.0.1:${LISTER_PORT}"
      TARGETS_JSON=""
      TARGETS_DEADLINE=$((SECONDS + OPENOBSERVE_TIMEOUT))
      while ((SECONDS < TARGETS_DEADLINE)); do
        TARGETS_JSON="$(curl -fsS --max-time 5 "${LISTER_BASE}/targets" 2>/dev/null || true)"
        if [[ -n "${TARGETS_JSON}" ]]; then break; fi
        sleep 2
      done
      TARGET_COUNT="$(grep -o '"address"' <<<"${TARGETS_JSON}" | wc -l | tr -d ' ')"
      if [[ -z "${TARGETS_JSON}" || "${TARGET_COUNT}" -le 0 ]]; then
        fail "lister /targets returned no targets"
      else
        log "Lister exposed ${TARGET_COUNT} discovered targets"
      fi
    fi
  fi

  if ! grep -Fq "Discovery loaded" <<<"${PINGER_LOGS}"; then
    fail "pinger did not load a discovery snapshot"
  elif ! grep -Eq '"discovered":[[:space:]]*[1-9][0-9]*' <<<"${PINGER_LOGS}"; then
    fail "pinger discovery snapshot contained no targets"
  fi

  ATTEMPTS="$(grep -oE '"server": "[^"]+"' <<<"${PINGER_LOGS}" | sort -u | wc -l | tr -d ' ')"
  if ((ATTEMPTS <= 2)); then
    fail "pinger did not attempt a discovered target (unique servers=${ATTEMPTS})"
  else
    log "Pinger attempted ${ATTEMPTS} unique servers (2 static canaries + discovered)"
  fi

  SUCCESSES="$(grep -c 'Ping success' <<<"${PINGER_LOGS}" || true)"
  CANARY_SUCCESSES="$(grep -Ec 'Ping success.*"server": "(chunklock-live|lorania-srv)"' <<<"${PINGER_LOGS}" || true)"
  if ((SUCCESSES - CANARY_SUCCESSES <= 0)); then
    fail "no discovered target succeeded (successes=${SUCCESSES}, canaries=${CANARY_SUCCESSES})"
  else
    log "Discovered targets succeeded (non-canary successes=$((SUCCESSES - CANARY_SUCCESSES)))"
  fi
else
  log "REQUIRE_DISCOVERY=0: skipping discovery assertions"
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

if [[ "${REQUIRE_OPENOBSERVE}" == "1" ]]; then
  log "Checking OpenObserve ingestion (timeout ${OPENOBSERVE_TIMEOUT}s)"
  OO_EMAIL="$("${KUBECTL_BIN}" -n "${NAMESPACE}" get secret openobserve-auth \
    -o jsonpath='{.data.ZO_ROOT_USER_EMAIL}' 2>/dev/null | base64 -d || true)"
  OO_PASS="$("${KUBECTL_BIN}" -n "${NAMESPACE}" get secret openobserve-auth \
    -o jsonpath='{.data.ZO_ROOT_USER_PASSWORD}' 2>/dev/null | base64 -d || true)"

  if [[ -z "${OO_EMAIL}" || -z "${OO_PASS}" ]]; then
    fail "openobserve-auth is missing root credentials"
  else
    OPENOBSERVE_PF_LOG="$(mktemp)"
    "${KUBECTL_BIN}" -n "${NAMESPACE}" port-forward svc/openobserve :5080 \
      >"${OPENOBSERVE_PF_LOG}" 2>&1 &
    OPENOBSERVE_PF_PID=$!

    O2_PORT=""
    for _ in $(seq 1 30); do
      O2_PORT="$(grep -oE '127\.0\.0\.1:[0-9]+' "${OPENOBSERVE_PF_LOG}" | head -n 1 | cut -d: -f2 || true)"
      [[ -n "${O2_PORT}" ]] && break
      sleep 1
    done

    if [[ -z "${O2_PORT}" ]]; then
      fail "could not establish a port-forward to service/openobserve"
    else
      O2_BASE="http://127.0.0.1:${O2_PORT}"
      O2_READY=0
      O2_DEADLINE=$((SECONDS + OPENOBSERVE_TIMEOUT))
      while ((SECONDS < O2_DEADLINE)); do
        if curl -fsS --max-time 3 "${O2_BASE}/healthz" >/dev/null 2>&1; then
          O2_READY=1
          break
        fi
        sleep 2
      done

      if [[ "${O2_READY}" != "1" ]]; then
        fail "OpenObserve health endpoint did not become ready"
      else
        O2_STREAMS_OK=0
        O2_DEADLINE=$((SECONDS + OPENOBSERVE_TIMEOUT))
        while ((SECONDS < O2_DEADLINE)); do
          O2_STREAMS="$(curl -fsS --max-time 5 -u "${OO_EMAIL}:${OO_PASS}" \
            "${O2_BASE}/api/default/streams?type=logs" 2>/dev/null || true)"
          if grep -Eq '"name"[[:space:]]*:[[:space:]]*"mcvue"' <<<"${O2_STREAMS}"; then
            O2_STREAMS_OK=1
            break
          fi
          sleep 3
        done
        if [[ "${O2_STREAMS_OK}" != "1" ]]; then
          fail "OpenObserve has no mcvue log stream"
        fi

        JOB_START_EPOCH="$(date -u -d "${JOB_START}" +%s)"
        NOW_US=$(( $(date +%s) * 1000000 ))
        START_US=$(( (JOB_START_EPOCH - 5) * 1000000 ))
        O2_PINGER_OK=0
        O2_LISTER_OK=0
        O2_DEADLINE=$((SECONDS + OPENOBSERVE_TIMEOUT))
        while ((SECONDS < O2_DEADLINE)); do
          for service in pinger-once lister-once; do
            O2_SEARCH_BODY=$(cat <<EOF
{"query":{"sql":"SELECT service_name FROM \"mcvue\" WHERE service_name = '${service}' ORDER BY _timestamp DESC LIMIT 5","start_time":${START_US},"end_time":${NOW_US},"from":0,"size":5}}
EOF
)
            O2_SEARCH="$(curl -fsS --max-time 10 -u "${OO_EMAIL}:${OO_PASS}" \
              -H 'Content-Type: application/json' \
              -X POST "${O2_BASE}/api/default/_search?type=logs" \
              -d "${O2_SEARCH_BODY}" 2>/dev/null || true)"
            if grep -q "${service}" <<<"${O2_SEARCH}"; then
              if [[ "${service}" == "pinger-once" ]]; then
                O2_PINGER_OK=1
              else
                O2_LISTER_OK=1
              fi
            fi
          done
          if [[ "${O2_PINGER_OK}" == "1" && "${O2_LISTER_OK}" == "1" ]]; then
            break
          fi
          sleep 3
        done
        if [[ "${O2_PINGER_OK}" != "1" || "${O2_LISTER_OK}" != "1" ]]; then
          fail "OpenObserve search did not find this run's pinger-once and lister-once logs in stream mcvue"
        else
          log "OpenObserve found this run's pinger-once and lister-once logs"
        fi

        O2_METRICS="$(curl -fsS --max-time 5 -u "${OO_EMAIL}:${OO_PASS}" \
          "${O2_BASE}/api/default/streams?type=metrics" 2>/dev/null || true)"
        if grep -Eq '"name"[[:space:]]*:[[:space:]]*"(pinger|lister)_' <<<"${O2_METRICS}"; then
          log "OpenObserve has pinger/lister metric streams"
        elif [[ "${REQUIRE_OPENOBSERVE_METRICS}" == "1" ]]; then
          fail "OpenObserve has no pinger/lister metric streams"
        else
          log "WARN: no pinger/lister metric stream detected yet (metrics are best-effort)"
        fi

        if [[ "${REQUIRE_DASHBOARD}" == "1" ]]; then
          O2_DASHBOARDS="$(curl -fsS --max-time 10 -u "${OO_EMAIL}:${OO_PASS}" \
            "${O2_BASE}/api/default/dashboards" 2>/dev/null || true)"
          if ! grep -Fq 'mcvue — Minecraft Telemetry' <<<"${O2_DASHBOARDS}"; then
            fail "OpenObserve dashboard 'mcvue — Minecraft Telemetry' is missing"
          else
            DASH_ID="$(grep -o '"dashboardId"[[:space:]]*:[[:space:]]*"[0-9]*"' <<<"${O2_DASHBOARDS}" | head -n 1 | grep -o '[0-9]\+' || true)"
            if [[ -z "${DASH_ID}" ]]; then
              fail "could not determine the OpenObserve dashboard id"
            else
              DASH_DETAIL="$(curl -fsS --max-time 10 -u "${OO_EMAIL}:${OO_PASS}" \
                "${O2_BASE}/api/default/dashboards/${DASH_ID}" 2>/dev/null || true)"
              DASH_PANELS="$(grep -o '"id"[[:space:]]*:[[:space:]]*"panel_' <<<"${DASH_DETAIL}" | wc -l | tr -d ' ')"
              DASH_VARS="$(grep -oE '"name"[[:space:]]*:[[:space:]]*"(server|service_name|severity)"' <<<"${DASH_DETAIL}" | wc -l | tr -d ' ')"
              if ((DASH_PANELS < 11 || DASH_VARS < 3)); then
                fail "OpenObserve dashboard is incomplete (panels=${DASH_PANELS}, variables=${DASH_VARS})"
              else
                log "OpenObserve dashboard is provisioned (id=${DASH_ID}, panels=${DASH_PANELS}, variables=${DASH_VARS})"
              fi
            fi
          fi
        else
          log "REQUIRE_DASHBOARD=0: skipping dashboard assertion"
        fi
      fi
    fi
  fi
else
  log "REQUIRE_OPENOBSERVE=0: skipping OpenObserve assertions"
fi

if [[ "${VALIDATE_TAILNET:-0}" == "1" ]]; then
  for ingress in otel-collector openobserve; do
    INGRESS_HOST="$("${KUBECTL_BIN}" -n "${NAMESPACE}" get ingress "${ingress}" \
      -o jsonpath='{.status.loadBalancer.ingress[0].hostname}' 2>/dev/null || true)"
    if [[ -z "${INGRESS_HOST}" ]]; then
      fail "ingress/${ingress} has no Tailscale hostname"
      continue
    fi
    log "Checking Tailscale ingress https://${INGRESS_HOST}/healthz"
    if ! curl -fsS --retry 5 --retry-delay 5 --max-time 30 "https://${INGRESS_HOST}/healthz" >/dev/null; then
      fail "Tailscale ingress https://${INGRESS_HOST}/healthz did not return a healthy response"
    fi
  done
else
  log "VALIDATE_TAILNET=0: skipping Tailscale ingress check"
fi

if ((FAILURES > 0)); then
  exit 1
fi

log "Validation succeeded"
