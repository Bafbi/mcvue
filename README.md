# mcvue

`mcvue` collects Minecraft server telemetry:

- **pinger** (Go) pings configured Minecraft servers and exports OTLP logs/metrics.
- **lister** (TypeScript/Bun) scrapes `serveur-prive.net` and exports OTLP logs/metrics.
- A local compose stack runs both services against a Minecraft server and a SigNoz
  collector stack. A Kubernetes deployment lives in `deploy/k8s`.

## Repository layout

```
pinger/            Go service, Dockerfile and service-scoped mise tasks
lister/            Bun service, Dockerfile and service-scoped mise tasks
test/              Compose stack, service configs, SigNoz stack
deploy/k8s/        Kustomize manifests for the mcvue-audit namespace
scripts/           Reproducible build/deploy/validate/teardown scripts
docs/              Validation and audit-remediation notes
.github/workflows/ CI pipeline
```

## Prerequisites

- [mise](https://mise.jdx.dev/) for toolchains and tasks.
- Docker with the Compose plugin (local stack only).
- `kubectl` and access to the target cluster (cluster delivery only).
- Network access to the BuildKit daemon and the in-cluster registry (cluster build only).

```sh
mise install
```

## Local checks

```sh
mise run fmt:check   # gofmt + Biome formatting checks
mise run lint        # golangci-lint, Biome, lister lint
mise run test        # Go and Bun tests
mise run check       # service checks + Biome + compose config validation
```

The full check needs Docker because `compose:config` validates `test/compose.yml`.

## Local compose stack

```sh
mise run compose:up
mise run compose:ps
mise run compose:logs   # follow the OTel collector
mise run compose:down
```

The stack starts a local Paper server (`mc`), the pinger, the lister, an OTel
collector, and SigNoz. The pinger config includes `mc:25565`, so the local demo
actually pings the compose Minecraft server. SigNoz UI: <http://localhost:18080>.

## Cluster build, deploy and validate

The scripts target a BuildKit daemon and an insecure registry that are only
expected inside the delivery environment. No credentials are stored in the repo.

```sh
# Build pinger/lister and push to zot.deepmine-core.svc:5000/mcvue/<name>:<tag>
mise run cluster:build

# Apply deploy/k8s, rewriting images to registry.internal/mcvue/<name>:<tag>,
# then wait for rollouts and the once-jobs.
mise run cluster:deploy

# Re-run pinger-once/lister-once and assert ping/scrape/OTLP output.
mise run cluster:validate

# Delete the mcvue-audit namespace.
mise run cluster:down
```

Environment knobs:

| Variable             | Default                                        | Purpose                             |
| -------------------- | ---------------------------------------------- | ----------------------------------- |
| `IMAGE_TAG`          | short git SHA, `-dirty` when the tree is dirty | Image tag for build/deploy/validate |
| `BUILDKIT_MODE`      | `exec` (or `tcp` when `BUILDKIT_ADDR` is set)  | BuildKit transport                  |
| `BUILDKIT_ADDR`      | empty                                          | TCP BuildKit endpoint               |
| `BUILDKIT_NAMESPACE` | `deepmine-build`                               | Namespace containing buildkitd      |
| `BUILDKIT_POD`       | auto-detected                                  | buildkitd pod (exec mode)           |
| `PLATFORMS`          | `linux/amd64`                                  | Build platforms                     |
| `REGISTRY`           | `zot.deepmine-core.svc:5000`                   | Push registry                       |
| `REGISTRY_INTERNAL`  | `registry.internal`                            | Pull registry in kustomize overlay  |
| `SKIP_BUILD`         | `0`                                            | `1` reuses already-pushed images    |
| `NAMESPACE`          | `mcvue-audit`                                  | Target namespace                    |
| `KUBECTL`            | `kubectl` from PATH/mise                       | kubectl override                    |

Images are pushed to `zot.deepmine-core.svc:5000/mcvue/<name>:<tag>` and pulled
by the cluster as `registry.internal/mcvue/<name>:<tag>`.

The `otel-collector` Service is also exposed to the tailnet through the
Tailscale operator Ingress (`ingressClassName: tailscale`, no Funnel):

```sh
kubectl -n mcvue-audit get ingress otel-collector
curl -fsS https://mcvue-otel.tail41e568.ts.net/
```

The hostname suffix is tailnet-specific. See
[`docs/validation.md`](docs/validation.md) for the expected output of every step.

## Service configuration and telemetry

- Pinger config: TOML servers/defaults; `PINGER_CONFIG` selects the file.
- Lister config: TOML sources/defaults; `LISTER_CONFIG` selects the file.
- Verbosity: repeat `-v` (`-v`, `-vv`, `-vvv`, `-vvvv`) or use the explicit
  numeric `--verbosity 0..4` (0 silent, 1 errors, 2 warnings, 3 info,
  4 debug). `PINGER_VERBOSITY` / `LISTER_VERBOSITY` provide the same levels.
- OTLP: `OTEL_SERVICE_NAME`, `OTEL_EXPORTER_OTLP_ENDPOINT`,
  `OTEL_EXPORTER_OTLP_INSECURE=true`, `OTEL_EXPORTER_OTLP_PROTOCOL=grpc`.
- Service-specific overrides use `PINGER_*` and `LISTER_*` prefixes.

## Documentation

- [`docs/validation.md`](docs/validation.md) - reproducible cluster validation steps.
- [`docs/audit-remediation.md`](docs/audit-remediation.md) - audit finding to fix mapping.
- [`AGENTS.md`](AGENTS.md) - repository conventions for agentic tools.
