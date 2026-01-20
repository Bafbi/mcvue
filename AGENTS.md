# Agent Guardrails & Guidelines

This document is the shared guidance for agentic coding tools in this repository.

## 1. Environment & Tooling
- **Mise first:** always use `mise` for toolchains and tasks.
- Check `mise.toml` at the repo root and per-service `mise.toml` files.
- Prefer `mise run <task>` over ad-hoc commands when tasks exist.
- If a tool or flag is unfamiliar, ask or fetch docs before using it.

## 2. Planning & Implementation
- **Mandatory planning phase:** before any new feature, create or update `IMPLEMENTATION_PLAN.md`.
  1. Draft detailed steps and verification strategy.
  2. Present the plan to the user.
  3. **Stop and wait** for approval before coding.
  4. Do not commit `IMPLEMENTATION_PLAN.md` (add to `.gitignore` if needed).
- Keep `PLAN.md` in sync with project direction.
- If scope changes after approval, update the plan and re-approve.

## 3. Git Workflow & Commits
When asked to commit, follow the two-step process:

### Step 1: Analysis & Planning
1. Inspect `git status` and `git diff`.
2. Group changes into atomic commits.
3. Draft Conventional Commit messages (`feat:`, `fix:`, `chore:`, `docs:`).
4. Ask the user to approve the plan.

### Step 2: Execution (after approval)
1. Run `git add` based on the agreed plan.
2. Create commits with the approved messages.

## 4. Monorepo Layout
- Each service lives in a top-level folder (e.g., `pinger/`).
- Each service must have its Dockerfile in its own folder (e.g., `pinger/Dockerfile`).
- `compose.yml` must reference service-scoped Dockerfiles.

## 5. Build, Lint, Test Commands
Use `mise` tasks when available.

### Root (compose and local runs)
- Start stack (mc + otel + pinger): `mise run compose:up`
- Stop stack: `mise run compose:down`
- Follow collector logs: `mise run compose:logs`
- Show compose status: `mise run compose:ps`
- Run pinger locally: `mise run pinger:run`

### Pinger service (from `pinger/`)
- Format: `mise run fmt`
- Format check: `mise run fmt:check`
- Lint: `mise run lint`
- Build: `mise run build`
- Test all: `mise run test`
- Run binary: `mise run run`
- Full check: `mise run check`

### Single test (Go)
- Run one test by name:
  - From `pinger/`: `go test ./... -run TestName`
- Run one test in a package:
  - From `pinger/`: `go test ./path/to/pkg -run TestName`

## 6. Code Style Guidelines (Go)
### Formatting
- Use `gofmt` for all Go files. Do not hand-format.
- Keep lines readable; avoid excessive nesting.

### Imports
- Use standard Go import grouping (stdlib, third-party, local) via `gofmt`.
- Avoid unused imports; rely on the compiler/gofmt for cleanup.

### Naming
- Use idiomatic Go naming: `CamelCase` for exported, `camelCase` for unexported.
- Prefer descriptive names; avoid abbreviations unless standard (`ctx`, `err`).
- Use `NewType` for constructors and `ParseX` for parsing functions.

### Types & Structs
- Keep structs small and focused; group related fields.
- Prefer concrete types over `interface{}` unless required by APIs.
- Use `time.Duration` for timeouts and intervals.

### Error Handling
- Handle errors explicitly; no ignored errors unless justified.
- Wrap errors with context using `fmt.Errorf("...: %w", err)`.
- Fail fast on unrecoverable setup errors with clear messages.

### Context Usage
- Pass `context.Context` as the first parameter when needed.
- Use timeouts for network operations.

### Logging & Output
- Use `fmt.Println`/`fmt.Printf` for CLI output (current pattern).
- Keep logs concise and actionable.

### Testing
- Use table-driven tests when multiple cases exist.
- Name tests `TestXxx` and keep assertions clear.

## 7. Documentation Standards
- If asked to create/update `README.md`, follow professional standards:
  - Title, description, install, usage, roadmap/status, license.
- Always verify commands and dependencies from `mise.toml`, `go.mod`, etc.

## 8. External Rule Files
- No `.cursor/rules/`, `.cursorrules`, or `.github/copilot-instructions.md` present at this time.
