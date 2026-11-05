#!/usr/bin/env bash
#
# Delete the mcvue-audit namespace and everything in it. Safe to re-run.
#
# Environment:
#   NAMESPACE     Target namespace (default mcvue-audit).
#   WAIT_TIMEOUT  Deletion timeout (default 120s).
#   KUBECTL       kubectl executable override.
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091 # common.sh is checked separately by scripts/*.sh
source "${SCRIPT_DIR}/common.sh"

NAMESPACE="${NAMESPACE:-mcvue-audit}"
WAIT_TIMEOUT="${WAIT_TIMEOUT:-120s}"
KUBECTL_BIN="$(resolve_kubectl)"

log "Deleting namespace ${NAMESPACE}"
"${KUBECTL_BIN}" delete namespace "${NAMESPACE}" \
  --ignore-not-found --wait=true --timeout="${WAIT_TIMEOUT}"
log "Namespace ${NAMESPACE} removed"
