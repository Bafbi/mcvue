# Cluster validation

These steps reproduce the build, deploy and validation of the `mcvue-audit`
namespace. They assume the delivery environment has:

- a BuildKit daemon reachable at `tcp://127.0.0.1:1234` (override with
  `BUILDKIT_ADDR`; the daemon trusts the insecure `zot.deepmine-core.svc:5000`
  registry);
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

Expected: every command exits 0 and the dry run reports the namespace,
three configmaps, one service, three deployments and two jobs as
`created (dry run)`.

## 1. Build and push images

```sh
mise run cluster:build
# or: IMAGE_TAG=audit-1 PLATFORMS=linux/amd64 mise run cluster:build
```

The tag is `IMAGE_TAG` when set, otherwise `<short-sha>` plus `-dirty` for a
modified worktree. Expected tail:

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

`deploy.sh` creates `mcvue-audit`, deletes stale once-jobs, renders a temporary
kustomize overlay that rewrites `mcvue/{pinger,lister}` to
`registry.internal/mcvue/{pinger,lister}:<tag>`, applies it, and waits for:

```
deployment "otel-collector" successfully rolled out
deployment "pinger" successfully rolled out
deployment "lister" successfully rolled out
job/pinger-once condition met
job/lister-once condition met
```

The final status block lists the deployments, service, jobs and pods.

## 3. Validate

```sh
mise run cluster:validate
# or with an explicit tag:
IMAGE_TAG=<tag> mise run cluster:validate
```

The script:

1. verifies the namespace and `service/otel-collector` exist, then waits for all
   three deployments;
2. deletes and recreates `pinger-once` and `lister-once`, waiting up to
   `JOB_TIMEOUT` (default 300s) for `Complete=True`;
3. asserts the pinger log contains `Ping success for survival-local` (the real
   in-cluster Minecraft server at
   `survival.deepmine-dev-net-demo.svc.cluster.local:25565`);
4. reports the SRV target `lorania-srv`. It is a warning by default because the
   pinger currently resolves plain A records; set
   `REQUIRE_ALL_PINGER_TARGETS=1` to make it fatal;
5. asserts the lister log contains `Scrape completed` and an `"entries":N` value
   greater than zero;
6. polls the collector logs (up to `OTLP_TIMEOUT`, default 60s) until both
   `service.name ... pinger` and `service.name ... lister` appear in the debug
   exporter output. Set `REQUIRE_OTLP=0` to skip this assertion.

Expected tail:

```
[...] Lister scraped <N> entries
[...] Validation succeeded
```

The script prints the full pinger and lister job logs and exits non-zero if any
assertion fails. The once-jobs use `backoffLimit: 0` and
`activeDeadlineSeconds: 300`, so they cannot be retried indefinitely. The
service binaries log ping/scrape failures but exit 0 by design; `validate.sh`
is the authoritative semantic gate for those cases.

## 4. Inspect and tear down

```sh
mise x -- kubectl -n mcvue-audit get all,jobs
mise x -- kubectl -n mcvue-audit logs deployment/otel-collector --tail=100
mise run cluster:down
```

`cluster:down` deletes the namespace and waits for removal. It is safe to run
when the namespace does not exist.

## Troubleshooting

| Symptom                               | Cause / action                                                                                                                                                                                     |
| ------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Image tag ends in `-dirty`            | The worktree had uncommitted changes during the build. Commit or set `IMAGE_TAG` explicitly for build, deploy and validate.                                                                        |
| `ErrImagePull` / `ImagePullBackOff`   | The tag was not pushed to `zot.deepmine-core.svc:5000`, or the cluster pull path `registry.internal` does not map to it. Re-run `cluster:build` and check the printed refs.                        |
| `job/pinger-once` waits until timeout | The local Minecraft service was unreachable. Check `kubectl -n mcvue-audit logs job/pinger-once` for `Ping failed for survival-local` and network policy/DNS.                                      |
| Lister has no entries                 | The scrape returned zero entries or failed. Inspect the job logs for `Scrape failed`; the validation fails on `entries <= 0` even though the service exits 0 by design.                            |
| Collector assertion fails             | Confirm the service `OTEL_EXPORTER_OTLP_ENDPOINT` value is `otel-collector.mcvue-audit.svc:4317` and the collector debug exporter is running. Use `REQUIRE_OTLP=0` only to isolate other failures. |
| `lorania-srv` warning                 | This target relies on a DNS SRV record and currently only resolves plain A records. The local target remains the hard assertion.                                                                   |
