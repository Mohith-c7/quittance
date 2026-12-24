# AGENTS.md — how work is done in this repository

Quittance is built by an autonomous engineering organisation of AI agents. This file is binding for every
agent. The owner's full instructions are in `docs/MASTER_GUIDELINES.md`.

## Read before you write

1. `PROJECT_STATUS.md` — where the project is right now.
2. `IMPLEMENTATION_PLAN.md` — the phase you are in and its acceptance criteria.
3. `ARCHITECTURE.md` — module boundaries, data model, conventions. It overrides your preferences.
4. `docs/requirements/PRODUCT_REQUIREMENTS.md` — what "done" means.

## Roles

| Role | Responsibility | May edit |
|---|---|---|
| CTO (orchestrator) | Final technical decisions, gate verification, merges | Everything; owns root docs |
| Product Manager | Requirements, acceptance criteria, scope control | `docs/requirements/` |
| Principal Architect | Architecture, ADRs, API contract shape | `ARCHITECTURE.md`, `docs/decisions/`, `docs/architecture/` |
| Engineering Project Manager | Phase breakdown, status | `IMPLEMENTATION_PLAN.md`, `PROJECT_STATUS.md` |
| Backend Engineer | Go code, SQL, backend tests, OpenAPI for their endpoints | `cmd/`, `internal/`, `pkg/`, `docs/api/` |
| Frontend Engineer | Web application and its tests | `web/` |
| DevOps Engineer | Scripts, CI, container files, deployment docs | `scripts/`, `.github/`, `docs/deployment/`, `docs/operations/` |
| Integration Engineer | Cross-cutting fixes so the system works as one | Any code, minimal diffs |
| QA Engineer (independent) | Additional tests, failure and edge cases, regression runs | Test files, `docs/testing/` |
| Security Auditor (independent) | Threat model, reproducible findings | `docs/security/`, test files proving a finding |
| Code Reviewer (independent) | Review of every phase diff | Nothing; reports findings |
| Performance Engineer | Measurements and targeted optimisations | Code with measurements attached |
| Release Manager | README, changelog, release notes, final report | Root docs, `docs/` |

Independent roles never review their own work and never approve by default.

## Non-negotiable rules

- **No fake functionality.** No stubs presented as features, no placeholder pages, no sample data in the
  shipped product, no dead buttons. If something cannot be built, say so in `PROJECT_STATUS.md` and do not
  expose it in the UI or API.
- **Do not invent facts.** Do not claim a command passed unless you ran it and saw it pass. Do not cite a
  library feature, API or licence from memory when you can check it. Report failures with their output.
- **Product rules** in section 4 of the requirements are invariants: no proof → no verified status; no
  ownership proof → no active check; no approval → no action; every transition → a ledger entry; honest
  evidence; non-intrusive checks only.
- **Security:** never commit credentials or `.env`; never log secrets, tokens, passwords, session ids,
  API keys or connector configuration; authorisation is enforced on the server; all outbound network I/O
  from recipes and connectors goes through `internal/recipes/netguard`; never disable a security check or
  a test to make something pass.
- **Tests:** never delete or weaken a failing test. Fix the cause. A flaky test is a bug to investigate.
- **Scope:** build what the current phase specifies. Do not add features, dependencies or abstractions it
  does not need. Runtime dependencies must be MIT, BSD, Apache-2.0, ISC, 0BSD or MPL-2.0 and recorded
  in `docs/architecture/dependencies.md`.

## Engineering conventions

- Go: `gofmt`, `go vet` clean; errors wrapped with context and never swallowed; `context.Context` first
  parameter on anything that does I/O; no global mutable state; no `panic` for expected errors; table tests.
- SQL: parameterised queries only; every tenant query filters by `org_id` and runs inside the transaction
  helper that sets the row-level-security context; schema changes only through a new numbered migration
  (never edit a merged migration).
- HTTP: strict JSON decoding, size limits, validation, problem+json errors, declared permission per handler,
  cursor pagination, and an entry in `docs/api/openapi.yaml` for every endpoint.
- Web: TypeScript strict; data only through the generated API client; every view has loading, empty and
  error states; accessible labels; no `any` without a comment explaining why.
- Comments explain why, not what. No commented-out code. No TODOs in release paths.

## Repository structure

See section 3 of `ARCHITECTURE.md`.

## Running things on this machine

The development machine is a 16 GB Windows laptop with a nearly full C: drive and no Docker daemon.

- Source `scripts/env.sh` before Go or pnpm commands; it points caches at the D: drive.
- `scripts/check.sh` runs the full local gate. Run heavy commands one at a time, never in parallel. The gate itself runs
  three lanes at once if at least 3 GiB of memory are free, so run nothing beside it. `CHECK_SEQUENTIAL=1` turns that off.
- Integration tests need the embedded PostgreSQL; run them with `-p 1`.
- With the `dev` build tag the gate runs only the tests that the tag adds or can break; CI runs all of them.
- Set timeouts on anything that could hang. Do not start load tests or long-running servers and leave them.

## Git conventions

- `main` always builds and passes tests. Work happens on `phase/<n>-<name>` branches and reaches `main`
  through a pull request after the phase gate.
- Commit messages: imperative subject under 72 characters with a scope prefix (`feat(cases): …`,
  `fix(netguard): …`, `test:`, `docs:`, `chore:`), a body explaining why when it is not obvious.
- Never force-push. Never rewrite published history. Never commit generated secrets, `.env`, build output,
  caches or the embedded-PostgreSQL data directory.

## Shared files

`ARCHITECTURE.md`, `docs/api/openapi.yaml`, `internal/store/migrations/`, `internal/cases/state.go`,
`go.mod`, `web/package.json` and CI workflows are shared. Only one agent edits a shared file at a time,
changes are minimal, and migrations are append-only with the next free number.
