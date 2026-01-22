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
3. Draft Conventional Commit messages (`feat:`, `fix:`, `chore:`, `docs:`).
4. Ask the user to approve the plan.

### Step 2: Execution (after approval)
1. Run `git add` based on the agreed plan.
2. Create commits with the approved messages.

## 3. Monorepo Layout
- Each service lives in a top-level folder (e.g., `pinger/`, `lister/`).
- Each service must have its Dockerfile in its own folder.
- `compose.yml` must reference service-scoped Dockerfiles.

## 4. Build, Lint, Test Commands
Use `mise` tasks when available.

### Root (compose and local runs)
- Start stack: `mise run compose:up`
- Stop stack: `mise run compose:down`
- Follow collector logs: `mise run compose:logs`
- Show compose status: `mise run compose:ps`

### Pinger service (Go) - from `pinger/`
- Format: `mise run fmt`
- Lint: `mise run lint`
- Build: `mise run build`
- Test all: `mise run test`
- Run binary: `mise run run`
- Full check: `mise run check`
- **Single test**: `go test ./... -run TestName`

### Lister service (TypeScript/Bun) - from `lister/`
- Install: `mise run install`
- Run service: `mise run service`
- Run once: `mise run service-once`
- **Lint/Format**: `biome check .` (via root)
- **Tests**: `bun test` (if applicable)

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

## 6. Telemetry & Observability
All services must implement OpenTelemetry (OTLP).

- **Logging**: Dual-sink strategy (OTLP + Console).
- **Verbosity**: Implement `-v` through `-vvvv` flags for console output control.
- **Metrics**: Use `snake_case` with service prefix (e.g., `lister_jobs_total`).
- **Standard Env Vars**: Support `OTEL_SERVICE_NAME`, `OTEL_EXPORTER_OTLP_ENDPOINT`.

## 7. Context7 Integration
- Always use Context7 MCP for library/API documentation and code generation.
- Use library IDs when known (e.g., `/supabase/supabase`).
- Specify versions if needed (e.g., `Next.js 14`).
- **Rule**: "Always use Context7 MCP when I need library/API documentation, code generation, setup or configuration steps without me having to explicitly ask."
