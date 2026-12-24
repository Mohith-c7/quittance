# Implementation plan

Owner: Engineering Project Manager. Requirements: `docs/requirements/PRODUCT_REQUIREMENTS.md`.
Architecture: `ARCHITECTURE.md`. Live status: `PROJECT_STATUS.md`.
Revision 2 (2026-12-24): restructured as a walking skeleton with a cut line after the design review.

## How every phase runs (the gate)

1. Branch `phase/<n>-<name>` from `main`.
2. **Implement** against this plan and the architecture: backend first, then the web screens for the same slice.
3. **Independent review** by agents that did not write the code: code review, QA (writes and runs
   additional tests, including failure cases), security review.
4. **Fix** every reproducible finding; P0/P1 block the phase. Re-run the failing test and the regression suite.
5. **Verify** (orchestrator, not the implementer): `scripts/check.sh` passes locally, and each acceptance
   criterion of the phase is checked one by one, including E9.1, E9.2 and E9.4 for that phase's screens.
6. Pull request, CI green, merge to `main`, update `PROJECT_STATUS.md` and `CHANGELOG.md`.

Rules: never a broken `main`, no force-push, no skipped or weakened tests, no fake functionality.
All build agents run on Opus; research on Fable (owner's instruction). Independent tracks run in parallel,
each in its own Git worktree, within the machine's memory; only one track at a time runs database or
browser tests. Agents do not commit; the orchestrator commits after the gate.

## Cut line

**Phases 0–4 are the release.** They deliver a complete loop: prove a domain, ingest a finding, reproduce
it from vantage points, claim a fix, verify closure, catch a regression, export a pack and verify it
offline. Phases 5 and 6 ship only if their gates pass; phase 7 (hardening and release) always runs last on
whatever has merged. If time or usage limits run out, the order of sacrifice is: phase 6, then phase 5.

## Interface track (runs beside phases 1 to 6)

Entry condition: `docs/design/DESIGN.md` accepted (ADR 0007).
Scope: the foundation that all screens share: tokens for the light and the dark theme, components on the elements of the
browser, navigation, command palette, keys, all conditions of a view (DESIGN.md sections 2 to 6), and the component gallery.
Then the screens of each phase as DESIGN.md section 7 describes them: 7.1 with phase 1, 7.2 with phase 2, 7.3 with
phase 3, 7.4 with phase 4, 7.5 with phase 5 and 7.6 with phase 6. A screen shows only what the API delivers. The server
computes the next step, times and counts of a case, and the browser never guesses them (ADR 0007).
Acceptance, for the screens of each phase before its gate passes:
- An independent reviewer has applied DESIGN.md section 10 to the built product, served by the Go binary with fixture data, with
  screenshots at 1440 by 900, 768 by 1024 and 375 by 812 px in both themes. Every line that concerns these screens is a
  pass. Lines about screens of a later phase are named as not applicable, with the phase that brings them.
- Every screen has all conditions of section 6.13, a page title and one `h1`.
- In the browser tests, every route works under the Content-Security-Policy of the server without a violation or an error in the
  console, axe reports nothing in either theme, and nothing scrolls sideways from 320 px.
- The token contrast test passes, and the production build contains nothing of the gallery or the tests.
- What the server cannot deliver yet is left out of the screen, and named here with the phase that brings it.

## Phases

### Phase 0 — Foundation
Scope: Go module and binary skeleton (`server`, `migrate`, `version`; `dev` behind the `dev` build tag);
`config`, `clock`, `httpx` (problem+json, request id, recovery, security headers, body limits, 404/405
handling, router start-up test), `store` (pool, `TenantTx`, `SystemTx`, migration runner, owner and app
roles, start-up privilege check); embedded-PostgreSQL harness that creates both roles and runs tests as
`quittance_app`; `/healthz`, `/readyz`; web scaffold (Vite, React, TypeScript, Tailwind) embedded with a
committed placeholder so a fresh clone builds; `.gitattributes`; `scripts/check.sh`; GitHub Actions CI
with a `postgres:16` service; `.env.example`; import-direction test; `docs/security/threat-model.md`;
`docs/architecture/dependencies.md`.
Acceptance: `go build ./...`, `go vet ./...`, `go test ./...` pass; the server refuses to start as a
privileged database role; `quittance dev` (dev build) starts, migrates and serves the web shell and health
endpoints; the built web app is embedded and served; CI green; secret scan clean.

### Phase 1 — Identity and tenancy (E1)
Scope: organisations, users (operator flag), memberships, sessions, CSRF, API keys, permission table,
audit events, rate limiting, trusted proxies, setup token, row-level security policies and the tenancy
tests; OpenAPI for these endpoints; web: setup, sign-in, sign-out, application shell with role-aware
navigation, users, API keys, audit log.
Acceptance: E1.1–E1.6; authorisation matrix covers every endpoint; the three database-layer tenancy tests pass.

### Phase 2 — Evidence core (E2)
Entry condition: `docs/architecture/evidence-spec.md` written and reviewed.
Scope: `evidence` (statements, predicates, DSSE, hashing, pack format), `evidence/rules` (quorum, closure,
transitions as pure functions), `secrets`, `ledger` (append under advisory lock with signed chain
position, genesis and rotation key events, checkpoints, append-only grants and triggers), `pkg/verifier`,
`quittance verify`, `quittance key`; web: ledger browser, key fingerprint, checkpoint download.
Acceptance: E2.1–E2.6; the full mutation suite fails the verifier as required; concurrent appends keep a
valid gapless chain; the envelope round-trip test passes.

### Phase 3 — Assets, checks and vantage points (E3, E4)
Entry condition: `recipes.md` (outcome tables for `ownership.dns_txt`, `tcp.port_open`,
`http.path_exposed`) and `netguard.md` (prefix table) written and reviewed.
Scope: `policy`; domains, hostnames, DNS-TXT proofs with daily re-verification and expiry; `netguard`;
the three recipes; vantage enrolment (with key events on every ledger), leasing, signed results, built-in
vantage, remote vantage client; `checks` (runs, jobs, observations, quorum, quotas); fake targets in
`testutil`; web: domains with the proof wizard, hostnames, vantage points, policy.
Acceptance: E3.1–E3.5, E4.1–E4.7 for the three recipes; the SSRF suite passes; a three-vantage local run
yields a quorum verdict with three signed observations; the secret-hygiene canary test passes for observations.

### Phase 4 — The closure loop (E5 core, E7, E8.1)
Entry condition: `docs/architecture/finding-mapping.md` written.
Scope: findings ingestion (manual and nuclei JSONL) with normalisation and rejection reasons, mapping,
dedupe, case state machine, reproduction, fix claim, verification with policy snapshot, regression watch,
stalled-verification and proof-suspension handling, scheduler; pack export with checkpoint; web: case
list and detail with evidence timeline, ingestion, fix claim, packs; the first Playwright journey:
setup → domain proof → ingest → reproduced → fix claimed → verified closure → regression reopen →
export pack → `quittance verify` succeeds.
Acceptance: E5.1–E5.4 (manual and nuclei paths), E5.8, E7.1–E7.4, E8.1; every transition has a test and a
ledger entry; illegal transitions return 409; the canary test passes for ledger, pack and logs.

--- cut line: everything above is the release ---

### Phase 5 — Breadth (rest of E4, E5, E8)
Scope: `tls.certificate` and `dns.dangling_cname` recipes with outcome tables; generic ingestion API;
teams, owner rules, unowned queue; SLA due dates; risk acceptance and closure attestation with four-eyes;
metrics queries and dashboard. Also the rest of DESIGN.md section 7.1, server first and then the screens: the list of a
person's own sessions, last sign-in and operator flag in the list of people, and removing a person from an organisation.
Acceptance: E4.1 for the two recipes, E5.1 (API path), E5.5–E5.7, E8.2, E8.3, and for the rest of section 7.1:
- "Your account" lists the person's sessions that have not ended, with start and last use, and marks the current one. "End session"
  ends exactly that session: its next request gets 401, the others continue, and the audit log has the event. Nobody can
  list or end a session of another person this way (404), and no answer contains a session token.
- The list of people has the time of the last sign-in, or says "Never", and whether the person is an operator. A sign-in to
  another organisation is not disclosed: a test with two organisations proves it.
- An admin can remove a person. The membership and the person's sessions in this organisation end; the account and other
  organisations stay. The last active admin cannot be removed (409 `last_admin`). The confirmation names the person and
  says how many of their API keys keep working. Earlier audit events and ledger entries stay unchanged and readable.
- Each new endpoint is in `docs/api/openapi.yaml`, the permission table, the authorisation matrix and the tenancy tests.

### Phase 6 — Actions and approvals (E6)
Scope: connectors with encrypted secrets and config versions; webhook connector; action lifecycle with
intent digest, approval expiry, four-eyes, single-shot execution; fake webhook receiver in `testutil`;
web: connectors, approvals queue, actions on a case.
Acceptance: E6.1–E6.4; the canary test passes for webhook payloads; approve-then-edit, stale approval,
double execution and self-approval are each proven impossible by a test.

### Phase 7 — Hardening and release (always last)
Scope: full security audit against the threat model; dependency audit (`govulncheck`, `pnpm audit`);
performance measurements; responsive and accessibility pass (E9.3); container image and compose file
(built in CI); deployment and operations documents; release notes; final engineering report with the
production-readiness checklist, each line with its evidence or its stated limitation.
Acceptance: section 12 of the master guidelines; requirements §7.

## Backlog after v1 (not started)

HTTP-file ownership proof (exact hostname only); dispute workflow; email-authentication recipe; DNS
provider connectors with dry-run; selective-disclosure packs; external anchoring (Rekor / SCITT);
re-checking risk-accepted cases; master-key rotation command; breach-chain precondition layer (ADR 0001
candidate D); leaked-secret validity recipes; LLM investigator that proposes but never executes; SSO;
submitting the predicates to the in-toto attestation repository; a registered domain for the predicate namespace.
