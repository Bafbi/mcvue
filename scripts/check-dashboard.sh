#!/usr/bin/env bash
#
# Validate the declarative OpenObserve dashboard and its import script without a
# live cluster: the JSON must parse and carry the expected title, panel count
# and variable count, and the import script must be syntactically valid
# TypeScript. This is the offline counterpart to the live REQUIRE_DASHBOARD
# assertion in validate.sh.
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd -- "${SCRIPT_DIR}/.." && pwd)"
DASHBOARD="${REPO_ROOT}/deploy/k8s/dashboard/mcvue-dashboard.json"
IMPORT_SCRIPT="${REPO_ROOT}/deploy/k8s/dashboard/import-dashboard.ts"
BUILD_DIR="$(mktemp -d)"
trap 'rm -rf "${BUILD_DIR}"' EXIT

# Resolve bun (PATH, then mise).
BUN_BIN="${BUN:-bun}"
if ! command -v "${BUN_BIN}" >/dev/null 2>&1 && command -v mise >/dev/null 2>&1; then
  BUN_BIN="$(mise which bun 2>/dev/null || printf 'bun')"
fi

# shellcheck disable=SC2016 # the ${...} below are JS template literals, not shell
DASHBOARD="${DASHBOARD}" "${BUN_BIN}" -e '
import { readFileSync } from "node:fs";
const path = process.env.DASHBOARD;
const d = JSON.parse(readFileSync(path, "utf8"));
if (d.title !== "mcvue \u2014 Minecraft Telemetry") {
  throw new Error(`unexpected title: ${d.title}`);
}
if (d.version !== 1) throw new Error(`unexpected dashboard version: ${d.version}`);
if (!Array.isArray(d.panels) || d.panels.length !== 11) {
  throw new Error(`expected 11 panels, got ${d.panels?.length ?? 0}`);
}
if (!Array.isArray(d.layouts) || d.layouts.length !== d.panels.length) {
  throw new Error("layout count does not match panel count");
}
const vars = d.variables?.list ?? [];
if (vars.length !== 3 || !["server", "service_name", "severity"].every((name) => vars.some((v) => v.name === name))) {
  throw new Error(`expected server, service_name and severity variables, got ${JSON.stringify(vars.map((v) => v.name))}`);
}
for (const p of d.panels) {
  if (!p.id || !p.type || !p.query || !p.fields?.stream || !p.fields?.stream_type) {
    throw new Error(`malformed panel: ${p.id ?? "(missing id)"}`);
  }
}
console.log(`dashboard OK: ${d.panels.length} panels, ${vars.length} variables`);
'

# The import script must parse/build as TypeScript (catches syntax regressions).
"${BUN_BIN}" build --no-bundle --target=bun "${IMPORT_SCRIPT}" \
  --outdir="${BUILD_DIR}" >/dev/null

printf 'import script OK\n'
