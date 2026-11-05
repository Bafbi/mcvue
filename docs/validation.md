# Cluster validation

These steps reproduce the build, deploy and validation of the `mcvue-audit`
namespace. The reference environment provides:

- an in-cluster BuildKit daemon in namespace `deepmine-build` (service
  `buildkitd:1234`); the build script streams the worktree into that pod and
  runs `buildctl` over its unix socket by default;
- a TCP BuildKit endpoint as an alternative, selected with
  `BUILDKIT_ADDR=tcp://127.0.0.1:1234` (requires a port-forward or other
  reachable gRPC endpoint);
- push access to `zot.deepmine-core.svc:5000`, whose contents are pulled inside
  the cluster as `registry.internal`;
- a `kubectl` context pointing at the target cluster.

No credentials, digests or registry passwords are stored in the repository.

## 0. Install tools and sanity-check the manifests

```sh
mise install
mise x -- biome check .
mise x -- shellcheck scripts/*.sh
mise x -- kubectl kustomize deploy/k8s > /tmp/mcvue.yaml
mise x -- kubectl apply --dry-run=client -f /tmp/mcvue.yaml
```

Expected: every command exits 0 and the dry run reports the namespace, five
configmaps (including the generated `openobserve-dashboard` ConfigMap), four
services, three deployments, one StatefulSet, two ingresses and three jobs
(`pinger-once`, `lister-once`, `openobserve-dashboard-import`) as
`created (dry run)`. The `openobserve-auth` Secret is created by `deploy.sh`,
not by `kubectl apply -k`, because it must never be committed.

## 1. Build and push images

```sh
mise run cluster:build
# or: IMAGE_TAG=audit-1 PLATFORMS=linux/amd64 mise run cluster:build
```

The tag is `IMAGE_TAG` when set, otherwise `<short-sha>` plus `-dirty` for a
modified worktree. The build script defaults to the in-cluster exec transport;
set `BUILDKIT_ADDR` to use a TCP BuildKit instead. Expected tail:

```
Pushed images:
  zot.deepmine-core.svc:5000/mcvue/pinger:<tag>
  zot.deepmine-core.svc:5000/mcvue/lister:<tag>
```

Record `<tag>` for the next steps.

## 2. Deploy

```sh
mise run cluster:deploy
# or, reusing the images from step 1:
SKIP_BUILD=1 IMAGE_TAG=<tag> mise run cluster:deploy
```

`deploy.sh` creates `mcvue-audit`, creates the `openobserve-auth` Secret if it
does not exist, deletes stale once-jobs, renders a temporary kustomize overlay
that rewrites `mcvue/{pinger,lister}` to
`registry.internal/mcvue/{pinger,lister}:<tag>`, applies it, and waits for the
OpenObserve StatefulSet, collector, pinger and lister Deployments. Each once-job
has an init container that waits for the collector, so a Job never races
collector startup. A third Job, `openobserve-dashboard-import`, runs an
`oven/bun:1.4.4` script (bundled into the `openobserve-dashboard` ConfigMap by
kustomize) that waits for OpenObserve `/healthz`, authenticates with
`openobserve-auth`, and idempotently creates-or-updates the dashboard by title.
Expected:

```
statefulset.apps/openobserve condition met
deployment "otel-collector" successfully rolled out
deployment "pinger" successfully rolled out
deployment "lister" successfully rolled out
job/pinger-once condition met
job/lister-once condition met
job/openobserve-dashboard-import condition met
```

If `openobserve-auth` is missing while `data-openobserve-0` exists, deploy stops:
OpenObserve stores its root password on the PVC, so restoring the Secret is the
safe path. `OPENOBSERVE_ALLOW_RESET=1` deletes the PVC and all telemetry to reset
the root account.

The final status block lists the deployments, service, jobs and pods.

## 3. Validate

```sh
mise run cluster:validate
# or with an explicit tag:
IMAGE_TAG=<tag> mise run cluster:validate
```

`validate.sh` is read-only with respect to Deployments. It reads the tag from
the running `pinger` Deployment unless `IMAGE_TAG` is set, then renders and
applies **only** the once-jobs overlay. It:

1. verifies the namespace and `service/otel-collector` exist, then waits for all
   three deployments;
2. deletes and recreates `pinger-once` and `lister-once`, waiting up to
   `JOB_TIMEOUT` (default 300s) for `Complete=True`;
3. asserts the pinger log contains a successful `Ping success` for
   `chunklock-live` and no `Ping failed` for `lorania-srv`. The SRV target is
   resolved through `_minecraft._tcp.play.lorania.fr` to
   `mc.lorania.fr:22054`. Static canaries are strict; individual discovered
   target failures are optional and do not fail the once-job;
4. asserts the lister log contains `Scrape completed` and an `"entries":N` value
   greater than zero;
5. port-forwards `service/lister` and requires `/targets` to return a non-empty
   target set; then requires the pinger log to contain `Discovery loaded` with
   `discovered > 0`, at least one ping attempt for a non-canary target, and at
   least one non-canary `Ping success`. Set `REQUIRE_DISCOVERY=0` to skip;
6. polls the collector logs (up to `OTLP_TIMEOUT`, default 60s) until the
   debug exporter shows `service.name ... pinger-once` **and**
   `service.name ... lister-once`. Using the job-specific service names proves
   the once-jobs exported telemetry, not just the long-running Deployments.
   Set `REQUIRE_OTLP=0` to skip this assertion;
7. port-forwards `service/openobserve` on a free local port, waits for
   `/healthz`, confirms the `mcvue` log stream, runs a `_search` constrained to
   this run's `JOB_START` with `service_name IN ('pinger-once','lister-once')`,
   and (best-effort) checks for `pinger_*` / `lister_*` metric streams. Set
   `REQUIRE_OPENOBSERVE=0` to skip; set `REQUIRE_OPENOBSERVE_METRICS=1` to make
   metric streams mandatory;
8. using the same port-forward, asserts the `mcvue — Minecraft Telemetry`
   dashboard exists by title via `GET /api/default/dashboards` and fetches the
   dashboard detail to require 11 panels and the
   `server`/`service_name`/`severity` variables. Set `REQUIRE_DASHBOARD=0` to
   skip;
9. with `VALIDATE_TAILNET=1`, resolves both Tailscale Ingresses and curls their
   `/healthz` endpoints from this host, with retries for certificate issuance.

Expected tail:

```
[...] Lister scraped <N> entries
[...] Checking OTLP data in otel-collector logs
[...] Validation succeeded
```

The script prints the full pinger and lister job logs and exits non-zero if any
assertion fails. Both services return a non-zero exit code on ping/scrape
failures, and the once-jobs use `backoffLimit: 0` and
`activeDeadlineSeconds: 300`.

## Tailnet ingress

`deploy/k8s/ingress.yaml` creates a `networking.k8s.io/v1` Ingress with
`ingressClassName: tailscale`. It exposes the collector health endpoint on the
tailnet only (no `tailscale.com/funnel`), using the operator-managed proxy and
the default `tag:k8s` tag:

```sh
kubectl -n mcvue-audit get ingress otel-collector
# NAME             CLASS       HOSTS        ADDRESS                        PORTS
# otel-collector   tailscale   mcvue-otel   mcvue-otel.tail41e568.ts.net   80, 443

curl -fsS https://mcvue-otel.tail41e568.ts.net/healthz
# {"status":"Server available", ...}
curl -fsS https://mcvue-observe.tail41e568.ts.net/healthz
# {"status":"ok"}
open https://mcvue-observe.tail41e568.ts.net/web/
```

`openobserve-auth` is created by `deploy.sh` and is not part of the kustomize
render. OpenObserve retains 7 days of telemetry on the `data-openobserve-0`
PVC. **`mise run cluster:down` deletes the namespace, the PVC, and all ingested
telemetry.** Root credentials are only consumed on first boot; rotating them
requires the OpenObserve API or `OPENOBSERVE_ALLOW_RESET=1` (destructive).

Certificate issuance is asynchronous; the first request can return a TLS
handshake failure for a minute or two while the operator obtains the
`*.ts.net` certificate. The exact hostname suffix depends on the tailnet.

## Declarative dashboard

`deploy/k8s/dashboard/mcvue-dashboard.json` is a declarative OpenObserve
dashboard (schema v1, the format `openobserve:v1.0.1` stores natively) titled
**"mcvue — Minecraft Telemetry"**. It is not clicked together in the UI:
`kustomize` bundles the JSON and `import-dashboard.ts` into the
`openobserve-dashboard` ConfigMap, and the `openobserve-dashboard-import` Job
runs the import script on every `cluster:deploy`. The script is idempotent — it
lists dashboards by title and creates or updates in place, so re-running deploy
never duplicates the dashboard.

The dashboard shows:

1. fleet summary stats (active/discovered/up targets, ping success vs error);
2. a per-server up/down table (`server_name`, `server_address`, up);
3. ping latency over time, per server;
4. players online and players max over time, per server;
5. ping outcomes (success vs error) as a donut;
6. lister scrape health (jobs by status, entries found over time);
7. a recent logs & errors table from stream `mcvue`;
8. `server`, `service_name` and `severity` variables. `server` filters the
   latency/players panels; all three filter the logs table. Fleet stats, the
   outcome donut and the summary tables are fleet-wide.

View it at <https://mcvue-observe.tail41e568.ts.net/web/> (Dashboards → "mcvue —
Minecraft Telemetry"). `scripts/check-dashboard.sh` validates the JSON and the
import script offline (wired into `mise run check` and CI), and
`REQUIRE_DASHBOARD=1` (default) makes `cluster:validate` assert the title via
`GET /api/default/dashboards` **and** fetches the dashboard detail to require
11 panels and the `server`/`service_name`/`severity` variables (set
`REQUIRE_DASHBOARD=0` to skip).

## 4. Inspect and tear down

```sh
mise x -- kubectl -n mcvue-audit get all,jobs
mise x -- kubectl -n mcvue-audit logs deployment/otel-collector --tail=100
mise run cluster:down
```

`cluster:down` deletes the namespace and waits for removal. It is safe to run
when the namespace does not exist.

## Environment reference

| Variable             | Default                       | Purpose                                     |
| -------------------- | ----------------------------- | ------------------------------------------- |
| `IMAGE_TAG`          | `<short-sha>[-dirty]`         | Image tag for build/deploy/validate         |
| `BUILDKIT_MODE`      | `exec` (or `tcp` if ADDR set) | BuildKit transport                          |
| `BUILDKIT_ADDR`      | empty                         | TCP BuildKit endpoint (selects tcp mode)    |
| `BUILDKIT_NAMESPACE` | `deepmine-build`              | Namespace containing buildkitd (exec mode)  |
| `BUILDKIT_POD`       | auto-detected                 | buildkitd pod (exec mode)                   |
| `REGISTRY`           | `zot.deepmine-core.svc:5000`  | Push registry                               |
| `REGISTRY_INTERNAL`  | `registry.internal`           | Pull registry used in the kustomize overlay |
| `PLATFORMS`          | `linux/amd64`                 | Build platforms                             |

## Troubleshooting

| Symptom                             | Cause / action                                                                                                                                                         |
| ----------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Image tag ends in `-dirty`          | The worktree had uncommitted changes during the build. Commit or set `IMAGE_TAG` explicitly for build, deploy and validate.                                            |
| `ErrImagePull` / `ImagePullBackOff` | The tag was not pushed to `zot.deepmine-core.svc:5000`, or the pull path `registry.internal` does not map to it. Re-run `cluster:build` and check the printed refs.    |
| `job/pinger-once` fails             | Inspect `kubectl -n mcvue-audit logs job/pinger-once`. A public target may be down; the SRV path can be checked with `dig +short SRV _minecraft._tcp.play.lorania.fr`. |
| Lister has no entries               | The scrape returned zero entries or failed. Inspect the job logs for `Scrape failed`; the once-job exits non-zero and validation also requires `entries > 0`.          |
| Collector assertion fails           | Confirm the jobs use `OTEL_SERVICE_NAME=pinger-once` / `lister-once` and `OTEL_EXPORTER_OTLP_ENDPOINT=otel-collector:4317`, with `OTEL_EXPORTER_OTLP_INSECURE=true`.   |
| `kubectl port-forward` drops builds | Use the default exec mode; the cluster resets long-lived port-forward streams. Set `BUILDKIT_ADDR` only when a stable TCP endpoint is available.                       |
