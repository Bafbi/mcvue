#!/usr/bin/env bun
//
// Idempotently import the mcvue dashboard into OpenObserve.
//
// The script waits for OpenObserve /healthz, authenticates with the
// openobserve-auth secret, lists dashboards by title, then creates the
// dashboard when it is missing or updates it in place when it already exists.
// Re-running deploy therefore updates the same dashboard instead of creating
// a duplicate.
//
// Environment:
//   OPENOBSERVE_URL   Base URL (default http://openobserve:5080).
//   OPENOBSERVE_ORG   Organisation (default "default").
//   DASHBOARD_FILE    Path to the dashboard JSON (default /etc/dashboard/mcvue-dashboard.json).
//   DASHBOARD_TITLE   Exact title used to detect an existing dashboard.
//   ZO_ROOT_USER_EMAIL    Root email from openobserve-auth.
//   ZO_ROOT_USER_PASSWORD Root password from openobserve-auth.
//   OPENOBSERVE_BASIC_AUTH Optional precomputed "email:password" base64; used
//                     instead of ZO_ROOT_USER_EMAIL/PASSWORD when present.
//   HEALTH_TIMEOUT_S  Seconds to wait for /healthz (default 600).

const url = (process.env.OPENOBSERVE_URL || "http://openobserve:5080").replace(
  /\/+$/,
  "",
);
const org = process.env.OPENOBSERVE_ORG || "default";
const dashboardFile =
  process.env.DASHBOARD_FILE || "/etc/dashboard/mcvue-dashboard.json";
const title = process.env.DASHBOARD_TITLE || "mcvue \u2014 Minecraft Telemetry";
const healthTimeoutS = Number(process.env.HEALTH_TIMEOUT_S || 600);

function authHeader(): string {
  const basic = process.env.OPENOBSERVE_BASIC_AUTH;
  if (basic) return `Basic ${basic}`;
  const email = process.env.ZO_ROOT_USER_EMAIL;
  const password = process.env.ZO_ROOT_USER_PASSWORD;
  if (!email || !password) {
    throw new Error(
      "OPENOBSERVE_BASIC_AUTH or ZO_ROOT_USER_EMAIL/ZO_ROOT_USER_PASSWORD is required",
    );
  }
  return `Basic ${btoa(`${email}:${password}`)}`;
}

function log(msg: string): void {
  console.log(`[import-dashboard] ${msg}`);
}

async function waitForHealth(): Promise<void> {
  const deadline = Date.now() + healthTimeoutS * 1000;
  while (Date.now() < deadline) {
    try {
      const res = await fetch(`${url}/healthz`);
      if (res.ok) {
        log("OpenObserve /healthz is ready");
        return;
      }
    } catch {
      // not ready yet
    }
    await new Promise((r) => setTimeout(r, 2000));
  }
  throw new Error(
    `OpenObserve /healthz did not become ready within ${healthTimeoutS}s`,
  );
}

interface DashboardEntry {
  dashboard_id: string;
  title: string;
  hash: string;
  version: number;
}

async function main(): Promise<void> {
  await waitForHealth();

  const header = authHeader();
  const dashboard = JSON.parse(await Bun.file(dashboardFile).text());

  // Sanity-check the title so we never create a dashboard under the wrong name.
  if (dashboard.title !== title) {
    throw new Error(
      `dashboard file title "${dashboard.title}" does not match DASHBOARD_TITLE "${title}"`,
    );
  }

  const listRes = await fetch(`${url}/api/${org}/dashboards`, {
    headers: { Authorization: header },
  });
  if (!listRes.ok) {
    throw new Error(
      `list dashboards failed: ${listRes.status} ${await listRes.text()}`,
    );
  }
  const listBody = (await listRes.json()) as { dashboards?: DashboardEntry[] };
  const existing = (listBody.dashboards || []).find((d) => d.title === title);

  if (!existing) {
    log(`creating dashboard "${title}"`);
    const res = await fetch(`${url}/api/${org}/dashboards`, {
      method: "POST",
      headers: { Authorization: header, "Content-Type": "application/json" },
      body: JSON.stringify(dashboard),
    });
    if (!res.ok) {
      throw new Error(
        `create dashboard failed: ${res.status} ${await res.text()}`,
      );
    }
    const created = (await res.json()) as { v1?: { dashboardId?: string } };
    log(`created dashboard id=${created.v1?.dashboardId}`);
    return;
  }

  log(`updating existing dashboard "${title}" (id=${existing.dashboard_id})`);
  const res = await fetch(
    `${url}/api/${org}/dashboards/${existing.dashboard_id}?hash=${encodeURIComponent(existing.hash)}`,
    {
      method: "PUT",
      headers: { Authorization: header, "Content-Type": "application/json" },
      body: JSON.stringify(dashboard),
    },
  );
  if (!res.ok) {
    throw new Error(
      `update dashboard failed: ${res.status} ${await res.text()}`,
    );
  }
  log(`updated dashboard id=${existing.dashboard_id}`);
}

main().catch((err) => {
  console.error(
    `[import-dashboard] ERROR: ${err instanceof Error ? err.message : String(err)}`,
  );
  process.exit(1);
});
