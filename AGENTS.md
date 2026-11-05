# Agent Guardrails & Guidelines

This document is the shared guidance for agentic coding tools in this repository.

## 1. Environment & Tooling

- **Mise first:** always use `mise` for toolchains and tasks.
- Check `mise.toml` at the repo root and per-service `mise.toml` files.
- Prefer `mise run <task>` over ad-hoc commands when tasks exist.
- If a tool or flag is unfamiliar, ask or fetch docs before using it.

## 2. Git Workflow & Commits

When asked to commit, follow the two-step process:

### Step 1: Analysis & Planning

1. Inspect `git status` and `git diff`.
2. Group changes into atomic commits.
3. Draft Conventional Commit messages (`feat:`, `fix:`, `chore:`, `docs:`, `ci:`).
4. Ask the user to approve the plan.

### Step 2: Execution (after approval)

1. Run `git add` based on the agreed plan.
2. Create commits with the approved messages.

## 3. Monorepo Layout

- Each service lives in a top-level folder (e.g., `pinger/`, `lister/`).
- Each service must have its Dockerfile in its own folder.
- `compose.yml` must reference service-scoped Dockerfiles.
- Cross-cutting delivery assets live in `deploy/`, `scripts/`, `test/`, `docs/` and `.github/`.

## 4. Build, Lint, Test Commands

Use `mise` tasks when available. The root tasks orchestrate the service-scoped
tasks through mise's monorepo syntax (`//pinger:<task>`, `//lister:<task>`).

### Root (repository-wide)

- Full check: `mise run check`
- Lint everything: `mise run lint`
- Test everything: `mise run test`
- Format everything: `mise run fmt`
- Verify formatting: `mise run fmt:check`
- Biome only: `mise run biome:check`
- Start stack: `mise run compose:up`
- Stop stack: `mise run compose:down`
- Follow collector logs: `mise run compose:logs`
- Show compose status: `mise run compose:ps`
- Validate compose file: `mise run compose:config`

### Pinger service (Go) - from `pinger/` or with `mise run //pinger:<task>`

- Format: `mise run fmt`
- Check formatting: `mise run fmt:check`
- Lint: `mise run lint`
- Build: `mise run build`
- Test all: `mise run test`
- Run binary: `mise run run`
- Full check: `mise run check`
- **Single test**: `go test ./... -run TestName`

### Lister service (TypeScript/Bun) - from `lister/` or with `mise run //lister:<task>`

- Install: `mise run install`
- Run service: `mise run service`
- Run once: `mise run service-once`
- Format: `mise run fmt`
- Lint: `mise run lint`
- Typecheck: `mise run typecheck`
- Tests: `mise run test`
- Full check: `mise run check`

### Cluster delivery (reproducible build/deploy/validate)

- Build and push images: `mise run cluster:build`
- Deploy and wait for rollout: `mise run cluster:deploy`
- Run once-jobs and assert output/telemetry: `mise run cluster:validate`
- Delete the namespace: `mise run cluster:down`

See `README.md` for prerequisites and `docs/validation.md` for exact commands
and expected output. `docs/audit-remediation.md` maps audit findings to fixes.
Do not run cluster tasks unless you are authorized to touch the target cluster.

## 5. Code Style Guidelines

### Go (Pinger)

- **Formatting**: Use `gofmt` for all Go files. Do not hand-format.
- **Imports**: Standard Go grouping (stdlib, third-party, local) via `gofmt`.
- **Naming**: `CamelCase` for exported, `camelCase` for unexported. Descriptive names (`ctx`, `err` are OK).
- **Error Handling**: Handle explicitly. Wrap with context: `fmt.Errorf("...: %w", err)`.
- **Types**: Small, focused structs. Prefer concrete types over `interface{}`.
- **Context**: Pass `context.Context` as the first parameter.

### TypeScript (Lister)

- **Runtime**: Use `bun` for execution and dependency management.
- **Style**: Adhere to `biome.json` rules.
- **Naming**: `PascalCase` for classes/interfaces, `camelCase` for variables/functions.
- **Error Handling**: Use `try/catch` with explicit error types or Zod for validation.
- **Imports**: Use explicit `.ts` or extensionless imports compatible with Bun/ESM.

### Repository files

- Markdown, JSON and YAML are formatted and linted by Biome (`mise run biome:check`).
- Vendored SigNoz assets under `test/signoz/` are excluded from Biome.

## 6. Telemetry & Observability

All services must implement OpenTelemetry (OTLP).

- **Logging**: Dual-sink strategy (OTLP + Console).
- **Verbosity**: repeat `-v` (`-v`, `-vv`, `-vvv`, `-vvvv`) or pass an explicit
  numeric `--verbosity 0..4` (`0` silent, `1` errors, `2` warnings, `3` info,
  `4` debug). `PINGER_VERBOSITY` / `LISTER_VERBOSITY` provide the same levels.
  The default is `1`.
- **Metrics**: Use `snake_case` with service prefix (e.g., `lister_jobs_total`).
- **Standard Env Vars**:
  - `OTEL_SERVICE_NAME` - service name reported in telemetry.
  - `OTEL_EXPORTER_OTLP_ENDPOINT` - collector endpoint, e.g.
    `otel-collector.mcvue-audit.svc:4317`.
  - `OTEL_EXPORTER_OTLP_INSECURE=true` - plaintext gRPC for local/cluster use.
  - `OTEL_EXPORTER_OTLP_PROTOCOL=grpc`.
  - Service-specific overrides: `PINGER_*` and `LISTER_*` (for example
    `PINGER_CONFIG`, `LISTER_CONFIG`, `LISTER_VERBOSITY`).

## 7. Context7 Integration

- Always use Context7 MCP for library/API documentation and code generation.
- Use library IDs when known (e.g., `/supabase/supabase`).
- Specify versions if needed (e.g., `Next.js 14`).
- **Rule**: "Always use Context7 MCP when I need library/API documentation, code generation, setup or configuration steps without me having to explicitly ask."
