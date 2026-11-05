# Audit remediation

This table maps the original audit findings to the integrated remediation.
Evidence commands assume the repository root and a clean checkout.

| ID  | Finding                                                                 | Remediation                                                                                                                                                                                                                 | Evidence                                                                                                                      |
| --- | ----------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| C1  | Lister scraper matched 0 elements after the serveur-prive.net redesign. | Rewrote selectors for `.serveur-item`, `.serveur-item-title`, `.serveur-connection-address`, `.serveur-item-description`, votes/players/rank/tags/sponsored; pagination from `.pagination-list`; comma/nbsp number parsing. | `bun test` (81 tests); live `--once` returns 46-69 entries; cluster `lister-once` returns 46.                                 |
| C2  | No CI; `tsc` and `biome check .` failed at HEAD.                        | Added `.github/workflows/ci.yml`; fixed both tsc errors; updated Biome schema/ignores; `mise run check` runs services, formatting, Biome and compose validation.                                                            | `SKIP_COMPOSE=1 mise run check` exits 0; `bunx tsc --noEmit` exits 0; `biome check .` exits 0.                                |
| H1  | `--once` exited 0 on total failure; pinger failures invisible.          | `runOnce` now aggregates outcomes and returns an error; both CLIs exit 1 on failure or zero entries; pinger failures log at ERROR.                                                                                          | `go test ./...`; live bad-target run exits 1 with `ERROR Ping failed`; lister bad-URL run exits 1.                            |
| H2  | Pinger had no Minecraft SRV resolution.                                 | Added `_minecraft._tcp` lookup with priority/weight selection and A/AAAA fallback; handshake still uses the original host/port.                                                                                             | `go test ./...`; cluster `lorania-srv` resolves to `mc.lorania.fr:22054` and succeeds.                                        |
| H3  | Vulnerable dependencies and untidy `go.mod`.                            | `go mod tidy`; upgraded Go OTel/gRPC/x/net (govulncheck: no vulnerabilities); upgraded OTel JS/cheerio/zod and added overrides (bun audit: 0).                                                                              | `govulncheck ./...`; `bun audit`; `go mod tidy -diff` empty.                                                                  |
| H4  | Lister image ran as root.                                               | `USER bun`, `--chown=bun:bun`, exact `oven/bun:1.4.4` base; Kubernetes runs as uid 1000 with read-only root and dropped capabilities.                                                                                       | `trivy config lister/Dockerfile` (DS-0002 fixed); cluster pod securityContext.                                                |
| H5  | Lister had no fetch timeout and overlapping scrapes.                    | `AbortSignal` timeout combined with caller signals, bounded retries with abortable backoff, per-source in-flight guard, interval jitter.                                                                                    | `bun test` timeout/abort tests; `service.ts` overlap-guard tests.                                                             |
| H6  | Telemetry naming/env/TLS inconsistency; no traces.                      | Metrics renamed `pinger_*` / `lister_*`; consistent snake_case attributes; `OTEL_SERVICE_NAME` honored; OTLP TLS follows scheme + `OTEL_EXPORTER_OTLP_INSECURE`; consistent down-target series. Traces remain out of scope. | Collector logs show `pinger_*` and `lister_*` metrics with `server_name`; unit tests for OTLP resolution.                     |
| H7  | Compose mounted a missing dashboards dir, never pinged local MC; no CI. | Added `test/signoz/dashboards/.gitkeep`, `mc:25565` local target, restart policies, pinned collector, and the CI workflow.                                                                                                  | Compose YAML parses; `grep` checks; CI workflow file.                                                                         |
| M1  | Missing mise tasks; `fmt:check` never failed.                           | Root/service tasks added (`build`, `run`, `fmt:check`, `typecheck`, `check`, `compose:*`, `cluster:*`); Go/TS format checks fail on drift.                                                                                  | `mise tasks`; `mise run fmt:check`; intentionally unformatted file fails.                                                     |
| M2  | `-vvvv` unsupported / verbosity inconsistent.                           | Both CLIs support repeated `-v` plus numeric `--verbosity`; env `PINGER_VERBOSITY` / `LISTER_VERBOSITY`; invalid levels rejected.                                                                                           | Live `-vvvv` emits debug; `--verbosity 9` exits 1; env parsing tests.                                                         |
| M3  | Env parsing discarded valid vars on one invalid value.                  | Lister parses each `LISTER_*` field independently; invalid values are reported without dropping valid config.                                                                                                               | `coreConfig.test.ts`.                                                                                                         |
| M4  | Ignored `NewMinecraftConn` error, sequential pings.                     | Explicit nil guard (the second return is a startReadLoop function), bounded 8-way `--once` concurrency, startup jitter, backoff tests.                                                                                      | `go test ./...` concurrency test; live run.                                                                                   |
| M5  | No lister tests; low pinger coverage.                                   | Added 81 lister tests and 3 HTML fixtures; pinger SRV/OTLP/verbosity/exit/concurrency/log-level tests.                                                                                                                      | `bun test` 81 pass; `go test ./...`; coverage increased.                                                                      |
| M6  | No README/deployment path/runbook.                                      | Added `README.md`, `deploy/k8s`, reproducible `build-images.sh`/`deploy.sh`/`validate.sh`, CI, `docs/validation.md`.                                                                                                        | Cluster build/deploy/validate all succeed.                                                                                    |
| M7  | No tailnet access to the deployed stack.                                | Added a Tailscale operator Ingress (`deploy/k8s/ingress.yaml`) for the collector health endpoint; tailnet-only (no Funnel), TLS via the operator.                                                                           | `kubectl -n mcvue-audit get ingress otel-collector`; `curl https://mcvue-otel.tail41e568.ts.net/` returns `Server available`. |
| L1  | Image/toolchain drift and floating tags.                                | Pinned mise tool versions, `golang:1.26.10`, `oven/bun:1.4.4`, distroless nonroot; collector pinned `0.164.0`.                                                                                                              | `mise ls`; Dockerfile review; successful BuildKit build.                                                                      |
| L2  | Documentation drift.                                                    | Updated AGENTS.md, README, `docs/validation.md` and job comments to match the implemented exit codes, targets, verbosity and build transports.                                                                              | Docs review.                                                                                                                  |

## Verification commands

```sh
SKIP_COMPOSE=1 mise run check
mise run fmt:check
mise x -- go mod tidy -diff
mise x -- go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...
(cd lister && mise x -- bun audit)
mise x -- shellcheck scripts/*.sh
mise x -- kubectl kustomize deploy/k8s > /tmp/mcvue.yaml
mise x -- kubectl apply --dry-run=client -f /tmp/mcvue.yaml
```

Cluster evidence:

```sh
IMAGE_TAG=<tag> mise run cluster:build
IMAGE_TAG=<tag> SKIP_BUILD=1 mise run cluster:deploy
IMAGE_TAG=<tag> mise run cluster:validate
```

See [`docs/validation.md`](validation.md) for the exact expected output.
