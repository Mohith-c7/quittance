# Quittance architecture

Owner: Principal Software Architect. Approved by: CTO. Requirements: `docs/requirements/PRODUCT_REQUIREMENTS.md`.
Revision 8 (2026-12-24): design review (`docs/decisions/0002-design-review.md`), phase 0 (`docs/decisions/0003-phase-0-architecture-changes.md`), phase 1 (`docs/decisions/0004-phase-1-architecture-changes.md`), evidence core (`docs/decisions/0005-evidence-core-notes.md`), netguard and the first recipes (`docs/decisions/0006-netguard-recipes-notes.md`), ledger and policy (`docs/decisions/0008-ledger-and-policy.md`), certificate and alias recipes (`docs/decisions/0009-tls-and-dangling-cname.md`), domains and runs (`docs/decisions/0013-domains-and-runs.md`), vantage points (`docs/decisions/0010-vantage-and-checks.md`), intake of findings and attestation of cases that stay `new` (`docs/decisions/0011-findings-intake.md`), cases on the server (`docs/decisions/0016-cases-on-the-server.md`), the closure loop as a whole (`docs/decisions/0014-closure-loop.md`).
Changes to anything in this file require an ADR in `docs/decisions/`.

Detailed specifications that this file summarises and that are binding once written:
`docs/architecture/evidence-spec.md`, `docs/architecture/recipes.md`, `docs/architecture/netguard.md`,
`docs/architecture/finding-mapping.md`, `docs/security/threat-model.md`.

## 1. Shape of the system

A modular monolith. One Go binary, one PostgreSQL database, one web application embedded in the binary.
No microservices, no message broker, no cache server. Vantage points are the same binary run in a different
mode on other machines.

```
                +-------------------------- quittance server ---------------------------+
 browser  --->  | HTTP API (/api/v1)   web UI (embedded)   vantage API (/vantage/v1)    |
 API key  --->  |  auth . tenancy . assets . checks . cases . actions . ledger . packs  |
                |              scheduler . built-in vantage (in-process)                 |
                +-----------------------------+------------------------------------------+
                                              | pgx (runtime role, row-level security)
                                        PostgreSQL 16
 quittance vantage (remote, 0..n)  --lease jobs / post signed observations-->  vantage API
 quittance verify  (offline CLI)   --reads an evidence pack + a trusted key; no network, no database
```

Subcommands: `server`, `vantage`, `verify`, `migrate`, `key` (print the ledger-key fingerprints of an organisation), `reset-password`
(give a person a new temporary password), `version`.
A `dev` subcommand that starts an embedded PostgreSQL exists only in binaries built with the `dev` build
tag, so the production binary does not contain the embedded-database code.

## 2. Technology choices

| Concern | Choice | Reason |
|---|---|---|
| Language (backend, vantage, CLI) | Go 1.27 | Single static binary for self-hosting; strong stdlib for DNS/TCP/TLS/HTTP and Ed25519 |
| HTTP | `net/http` pattern router; small in-repo middleware | No framework dependency |
| Database | PostgreSQL 16 via `github.com/jackc/pgx/v5` (MIT) | Transactions, constraints, `SKIP LOCKED` leasing, row-level security |
| Migrations | In-repo forward-only runner over embedded `.sql` files under an advisory lock | Small; avoids a dependency whose licence GitHub reports as unclear |
| Local/test database | `github.com/fergusstrange/embedded-postgres` (MIT), test code and `dev` build tag only; PostgreSQL 16; random port; cache and data under `.cache/` from `QUITTANCE_PG_CACHE_DIR` | No Docker daemon and no PostgreSQL in the build environment. Exact module version is pinned when first added and recorded in `dependencies.md` |
| DNS | `github.com/miekg/dns` (BSD-3-Clause); resolvers from `QUITTANCE_DNS_RESOLVERS` (required; no OS discovery) | Full record access; identical behaviour on every OS |
| Public suffix | `golang.org/x/net/publicsuffix` (BSD-3-Clause) | Reject suffix-only names |
| Password hashing | Argon2id, `golang.org/x/crypto/argon2` (BSD-3-Clause) | Current OWASP recommendation |
| Signatures | Ed25519 (stdlib); DSSE and in-toto Statement implemented in-repo against the published specs | Tiny, stable formats |
| API contract | OpenAPI in `docs/api/openapi.yaml`, validated in tests with `github.com/getkin/kin-openapi` (MIT). Written as 3.1; if the validator's 3.1 support misbehaves, declare `3.0.3` (nothing here needs 3.1) | Contract-first |
| Web | React + TypeScript + Vite, TanStack Query, React Router, Tailwind CSS (all MIT except TypeScript, which is Apache-2.0); own components on `<dialog>`, `<details>` and popover | Mainstream, small runtime; no component library, because those add styles that the Content-Security-Policy blocks (ADR 0007) |
| Web API types | Generated from the OpenAPI file with `openapi-typescript` | One source of truth |
| Web tests | Vitest + Testing Library; Playwright for the end-to-end journey | |
| CI | GitHub Actions with a `postgres:16` service container | |

Dependency rule: runtime dependencies must be MIT, BSD, Apache-2.0, ISC, 0BSD (ISC without its only condition) or MPL-2.0
(unmodified), with the licence and pinned version recorded in `docs/architecture/dependencies.md`. Prefer the
standard library.

## 3. Repository layout and dependency direction

```
cmd/quittance/            main package; subcommand wiring only (dev.go behind the dev build tag)
internal/
  config/                 environment configuration and validation
  clock/                  injectable clock (all time-dependent logic takes a Clock)
  httpx/                  router helpers, middleware, problem+json, pagination, strict decoding
  store/                  pgx pool, tenant/system transaction helpers, migration runner
  store/migrations/       NNNN_name.sql (forward-only, append-only)
  secrets/                master-key envelope encryption (AES-256-GCM)
  evidence/               statement and predicate types, DSSE, ledger hashing, pack format  (pure: no database, no network)
  evidence/rules/         pure rule functions shared with the verifier: quorum verdict, closure rule, legal transitions
  evidence/evidencetest/  builds ledgers and packs in memory for tests; only tests import it
  ledger/                 owns `signing_keys`, `ledger_entries`, `ledger_checkpoints`: append under the lock, read, rotate, checkpoints
  auth/                   users, sessions, CSRF, API keys, RBAC permission table, route guard, request-scoped caller and organisation
  tenancy/                organisations, memberships, first-run setup
  audit/                  authentication and administration audit events
  policy/                 per-organisation policy (owns `policies`); defaults, limits, what a change applies to
  recipes/                check recipes
  recipes/netguard/       the only place that dials the network or builds an HTTP client
  checks/                 owns `runs`, `jobs`, `observations`; job leasing, acceptance of results, quorum evaluation
  vantage/                vantage protocol server handlers and the vantage client loop
  assets/                 owns `domains`, `ownership_proofs`, `hostnames`; decides which targets may be checked
  cases/                  findings ingestion, dedupe, state machine, teams, owner rules, SLA, statements
  actions/                connectors, proposals, approvals, execution
  packs/                  evidence-pack export, metrics queries
  scheduler/              periodic work: reproduction, verification, regression watch, proof re-checks, expiries
  testutil/               embedded-PostgreSQL harness, fixtures, fake DNS/HTTP/TLS/TCP targets, fake webhook receiver
  testutil/fakevantage/   an installation with vantage points that sign real observations
  testutil/localpg/       runs the embedded PostgreSQL and creates the roles; used by the harness and `quittance dev` only
  testutil/devlab/        name server and relaxed guard with which `quittance dev` can check this machine; behind the `dev` build tag only
pkg/verifier/             offline verifier; imports only `internal/evidence` and `internal/evidence/rules`
web/                      React application; `web/embed.go` embeds `web/dist` (a committed placeholder keeps a fresh clone building)
docs/  scripts/  .github/workflows/
```

Allowed import direction (a package may import only packages to its left):

`config, clock, httpx, evidence, evidence/rules, secrets` → `store` → `ledger, audit, policy` → `auth, tenancy` →
`recipes, netguard` → `checks, vantage` → `assets` → `cases` → `actions` → `packs` → `scheduler` → `cmd`.

Cross-package events (a run completing must update a proof or a case) go through interfaces defined by the
lower package and implemented by the higher one, registered at start-up in `cmd`. A test enforces the
import direction. `testutil` is outside the order: only tests import it, and `cmd` imports `testutil/localpg`
and `testutil/devlab` behind the `dev` build tag. HTTP handlers live in each package's `http.go`; SQL in `store.go`.
Where that would hold too much, further files have the SQL of one topic, such as `due.go` and `list.go` in `cases`, and `cases.go` in `assets` and
`checks`, which has what `cases` asks of them. Handlers and `service.go` have none (ADR 0016, section 9).

## 4. Data and tenancy

### Roles and row-level security

- Two login roles and one group role. `quittance_owner` owns the schema and is used only by `quittance migrate`
  (`QUITTANCE_MIGRATE_DATABASE_URL`). `quittance_app` (NOSUPERUSER, NOBYPASSRLS, owns nothing) is used by
  the server (`QUITTANCE_DATABASE_URL`). Migrations grant privileges to the group role `quittance_runtime`
  (NOLOGIN), of which `quittance_app` is a member, so an operator may rename the login roles. Roles belong to
  the whole PostgreSQL cluster, so a cluster hosts one installation.
- The server refuses to start if its role, or one it can assume, is a superuser, has BYPASSRLS or
  REPLICATION, owns the application schema or a table in it, or is a predefined role that can access files
  or run programs on the database server; only the `dev` build may override this.
- Every tenant table has `org_id uuid not null`, ENABLE and FORCE ROW LEVEL SECURITY, and a policy
  `org_id = nullif(current_setting('app.org_id', true), '')::uuid` for both USING and WITH CHECK.
- `store.TenantTx(ctx, orgID, fn)` is the only way tenant data is touched: it opens a READ COMMITTED transaction and runs
  `select set_config('app.org_id', $1, true)` (transaction-local, so pooled connections cannot leak
  context). The application also filters by `org_id` in every query. A test fails the build if any
  package other than `store` calls the pool directly.
- Global (non-tenant, no RLS) tables: `organizations`, `users`, `sessions`, `vantages`,
  `vantage_enrolment_tokens`, `schema_migrations`. They are reached through `store.SystemTx`, which only
  `auth`, `tenancy`, `vantage`, `checks` (job leasing) and `scheduler` may use.
- Look-ups that happen before the organisation is known (API key by hash, membership list for a user, organisations with jobs for a vantage point)
  use narrowly scoped `SECURITY DEFINER` functions owned by `quittance_owner`. FORCE applies to the owner too, so
  the tables they read have a second policy that lets the owner select while such a function runs.
- The scheduler lists organisations through `SystemTx`, then does each organisation's work in its own `TenantTx`.
- Append-only tables (`ledger_entries`, `ledger_checkpoints`, `observations`, `audit_events`): the app
  role is granted only INSERT and SELECT; row triggers reject UPDATE and DELETE; a statement trigger
  rejects TRUNCATE. A trigger on `ledger_entries` requires that `seq` is exactly the previous `seq` + 1 per organisation,
  that `entry_hash` is the hash of the chain with this envelope, and that the time does not decrease. `signing_keys` allows
  one change of a row: retiring a key, which erases its private part.
- **Lock order.** A transaction that appends to a ledger calls `ledger.Lock` before it changes or locks any row, and reads
  the state it decides on after that. Product code does so with `ledger.Write`, which lets the writers of an organisation wait for each other before
  they take a connection of the pool, which all organisations share (ADR 0016, section 8). `Lock` refuses a transaction that comes too late. Only the advisory lock of the
  first-run setup may precede it. One transaction writes to one ledger. While it holds the lock it does no network I/O,
  hashes no password and opens no other transaction. A state change and its entry are in one transaction.
- The integration-test harness creates both roles and runs every test as `quittance_app`.

Primary keys are UUIDv7 generated in the application. Timestamps are `timestamptz` in UTC from the injected clock.

### Tables

| Table | Tenant | Purpose and key constraints |
|---|---|---|
| `organizations` | global | unique `slug` |
| `users` | global | unique lower(`email`); `is_operator` (may manage vantage points and create organisations); `must_change_password`; who created the account and in which organisation; `disabled_at` (whole installation; also stops the API keys the person created) |
| `sessions` | global | token stored as SHA-256; idle and absolute expiry; CSRF secret |
| `memberships` | yes | unique (`org_id`,`user_id`); role check; `disabled_at` (this organisation only) |
| `api_keys` | yes | secret stored as SHA-256; `created_by`; role; `revoked_at`; `last_used_at` |
| `audit_events` | yes (nullable org for pre-auth events) | append-only; rows without an organisation can be inserted, but not read, by the server |
| `signing_keys` | yes | organisation ledger keys: public key; private key encrypted, null once retired; `active_from_seq` and `retired_at_seq`, the first and last entry the key signs; one active key per org |
| `vantages` | global | name (unique among those not revoked), public key (unique for good), operator class (`built_in`, `operator`), credential hash, `revoked_at` and by whom; for the built-in one the private key, encrypted, null once revoked; from its last report: time, version, address families, clock offset |
| `vantage_enrolment_tokens` | global | hashed, single-use, one-hour expiry; name of the vantage point; the challenge to sign |
| `policies` | yes | one row per org: quorum M and N, closure K and minimum interval, verification window, re-check interval, proof validity (≤ 90 days), SLA days per severity, four-eyes flag, quotas; `ledger_seq` of the policy-event in force, which is also the version for optimistic concurrency; check constraints `1 <= M <= N` and `(N = 1 or 2*M > N)` |
| `domains` | yes | unique (`org_id`,`name`); at most 1,000 per organisation; two organisations may have the same domain; removed for good, with its proof and host names |
| `ownership_proofs` | yes | one per domain: challenge value (hashed at rest is not needed: it is public in DNS), state, `verified_at`, `expires_at`, consecutive misses, the entries it rests on, time of the next check if one is planned |
| `hostnames` | yes | unique (`org_id`,`name`); FK to domain |
| `teams`, `owner_rules` | yes | routing; unique rule priority per org |
| `findings` | yes | raw claim (allow-listed fields only), source, who sent it, digest of the file, number within its case, FK to case and to its entry, which repeated ones share (ADR 0016, section 7); insert only |
| `cases` | yes | unique (`org_id`,`fingerprint`); state check; version, which is the newest entry; the facts of the decisions, with the policy snapshot taken when verification starts; when the scheduler has to look at it. `reproduce_status` is computed |
| `case_entries` | yes | PK (`org_id`,`seq`); which ledger entry is about which case, and the state it moved the case to; insert only |
| `runs` | yes | purpose (`ownership`, `reproduce`, `verify_fix`, `regression`), target, recipe, canonical parameters, the state it was created for and the ledger entry it answers, M/N, deadline; verdict, reason, eligible vantages and entry, written once; one open run per domain and per case |
| `jobs` | yes | at most N per run, one per vantage; state and lease columns; unique (`run_id`,`vantage_id`) |
| `observations` | yes | PK `job_id`; exact envelope bytes (`bytea`, ≤ 256 KiB); envelope digest; append-only |
| `statements` | yes | risk acceptances and closure attestations; expiry |
| `connectors` | yes | type, config version, secret config encrypted |
| `actions` | yes | immutable after proposal; `intent_digest`; state check; approval expiry |
| `ledger_entries` | yes | PK (`org_id`,`seq`); exact envelope bytes (≤ 1 MiB); unique `entry_hash`; kind and time repeated from the envelope for filters; append-only |
| `ledger_checkpoints` | yes | signed head statements issued on request and at pack export |
| `packs` | yes | generated evidence packs (metadata, bytes, digest) |

### Case state machine (single source of truth: `internal/evidence/rules/transitions.go`)

States: `new`, `confirmed`, `not_reproduced`, `unverifiable`, `remediating`, `verifying`,
`closed_verified`, `closed_attested`, `risk_accepted`.

```
new            --reproduction verdict exposed-->                confirmed
new            --reproduction verdict not_exposed-->            not_reproduced
new            --no recipe mapping-->                           unverifiable   (only a case without a recipe, after a risk acceptance ended)
new            --reproduction inconclusive-->                   new   (reproduce_status: retrying | exhausted | blocked_no_ownership_proof | partially_observed)
new            --closure attestation by approver/admin-->       closed_attested   (only if reproduce_status is exhausted)
not_reproduced --a new finding with the same fingerprint-->     new
confirmed      --action proposed or owner starts work-->        remediating
remediating    --action rejected/failed, or work withdrawn-->   confirmed
confirmed|remediating --fix claimed, or action succeeded-->     verifying   (policy snapshot stored)
verifying      --K clean runs spanning the minimum interval-->  closed_verified
verifying      --run verdict exposed-->                         confirmed
verifying      --verification window elapsed without closure--> confirmed   (reason verification_stalled)
closed_verified --regression run verdict exposed-->             confirmed   (records a regression)
unverifiable   --closure attestation by approver/admin-->       closed_attested
closed_attested --a new finding with the same fingerprint-->    the state it was attested from (records a recurrence):
                                                                unverifiable, or new (reproduced again)
confirmed|remediating|unverifiable --risk acceptance by approver/admin--> risk_accepted
risk_accepted  --expiry or revocation-->                        new          (reproduced again)
```

Closure attestation has the same conditions in both states: approver or admin, a session, a justification, and the
four-eyes setting. From `new` the server also requires that automatic reproduction has ended without a result
(`reproduce_status` is `exhausted`), and the ledger that at least one attempt since the case last became `new` was undecided and none
saw the exposure (`docs/architecture/evidence-spec.md`, section 4.6). `closed_attested` never counts as verified, in
no list, metric or pack. A case that has a recipe never becomes `unverifiable`, so an attestation from there cannot stand in
for the attempts. A case that was created without one has no runs, so it never reaches `confirmed` or any state after it and can
never be `closed_verified`.

Rules: a verdict is applied only if the case is still in the state its run was created for; otherwise the
run is recorded and ignored. A transition not in the table is rejected with 409. Every transition and its
ledger entry are written in one transaction. Checks stop for a case whose domain proof is no longer valid
(`reproduce_status` or a `watch_suspended` flag records why, with a ledger entry).

## 5. Evidence (summary; `docs/architecture/evidence-spec.md` is binding)

- **Statement:** in-toto Statement v1. `subject[0].name` is the fully qualified name in A-label form,
  lowercase, no trailing dot; `digest.sha256` is the SHA-256 of exactly those bytes and is an identifier
  for the name, not a content hash (the spec says so, as in-toto's resource-descriptor guidance asks).
- **Predicate types** (`https://github.com/Mohith-c7/quittance/attestation/<type>/v0.1`, an identifier under
  an authority the project controls): `observation`, `ownership-proof`, `case-event`, `action-event`,
  `key-event`, `policy-event`, `ledger-checkpoint`.
- **Envelope:** DSSE v1, `payloadType: application/vnd.in-toto+json`, Ed25519 over the DSSE PAE.
  `keyid` is a hint only and is never used for a trust decision. **Envelope bytes** are the exact bytes
  the signer emitted; they are stored as `bytea`, exported base64-encoded, and never parsed and re-emitted.
  "Envelope digest" is the SHA-256 of those bytes. Verifiers accept standard and URL-safe base64 and ignore
  unknown envelope and Statement members.
- **Who signs what:** a vantage signs observations with its own key. The server signs every ledger entry
  and checkpoint with the organisation's ledger key. Role separation is enforced by the verifier.
- **Ledger:** per organisation. Every ledger statement's predicate carries
  `ledger: {orgId, seq, prevEntryHash}`, built and signed while holding the organisation's advisory lock,
  so chain position is under the signature. `recordedAt` is the time of the clock in whole microseconds, or that of the
  previous entry if the clock is behind it.
  `entry_hash = SHA-256("quittance-ledger-entry-v1" || 0x00 || org_id (16 bytes) || uint64be(seq) || prev_hash (32) || SHA-256(envelope_bytes))`;
  the first `prev_hash` is 32 zero bytes.
- **Keys are ledger facts.** Entry 1 is a genesis `key-event` signed by the first ledger key; it and the first
  `policy-event` are written in the transaction that creates the organisation. Rotation is
  a `key-event` naming the incoming key, signed by both the outgoing and the incoming key; the same transaction erases the
  private part of the outgoing key. Vantage enrolment
  and revocation are `key-event` entries appended to every organisation's ledger (and existing vantages are recorded when an
  organisation is created). The table `vantages` is ahead of the ledgers: each ledger is brought up to date in a transaction of its own, after the
  change and again by the scheduler, and only vantages on which both agree count. A vantage has one active key at a time (ADR 0005,
  section 8) and no key is introduced twice; `ledger.Append` enforces both. Key validity is a `seq` range, never a wall-clock window.
- **No secrets in evidence.** An observation carries only bounded structured facts: status code, an
  allow-list of response headers, body length, body SHA-256, the id of the matching rule, certificate
  fingerprints, resolved addresses, resolver used, outcome and outcome reason. Response bodies are never
  stored anywhere. Ingested findings keep an allow-list of fields; raw requests, responses, curl commands
  and extracted results are dropped at the door.
- **Rule conformance.** Verdict and closure entries record the effective M, N, K and minimum interval and
  reference the observations by envelope digest. Policy changes are `policy-event` entries.
- **Single use and freshness.** A run is identified by its `runId` and an observation by its `jobId`, both signed by
  the vantage, never by the envelope digest. Each supports at most one ledger entry. Every observation starts no
  earlier than the entry its run answers (fix claim, closure or last re-check, challenge) and finishes no later
  than its own entry is recorded, without any tolerance for clocks. The server refuses results outside these bounds.
- **Checkpoint:** a `ledger-checkpoint` statement (subject `ledger:<orgId>`, digest = head `entry_hash`,
  predicate `{orgId, seq, issuedAt}`) signed by the ledger key that would sign the next entry (after a rotation,
  the incoming key), kept outside the chain, available from the API so an operator can hand it to a third
  party at any time.
- **Pack:** one JSON document: format version; organisation id; a contiguous `seq` range of ledger
  entries (base64 envelope bytes) selected by period; the envelope digest of every entry from 1 to the head, from
  which the chain is recomputed; outside the range, every key-event and policy-event entry and the earlier
  entries of a case that a verification, a re-check or an attestation in the range rests on; every observation envelope those
  entries reference; and a head checkpoint issued at export.
- **Verifier** (`quittance verify <pack> --trusted-key <fingerprint|file> [--checkpoint <file>] [--as-of <time>]`):
  1. requires the organisation ledger-key fingerprint obtained out of band (shown in the UI and by
     `quittance key`); without it the result is `SELF-CONSISTENT ONLY — signer not authenticated` and a distinct non-zero exit code;
  2. derives the key set by walking key-events from the trusted key; ignores any unsigned key list;
  3. recomputes every hash, checks signed chain positions against recomputed ones, checks every signature and role;
  4. recomputes each verdict from the referenced observations under the recorded policy, checks each
     closure against the closure rule, and checks every transition is legal;
  5. checks the pack against its embedded checkpoint and, if given, an earlier external checkpoint;
  6. prints its own summary computed from verified entries, stating exactly what was proven (signed by
     key X, contiguous seq a..b, n entries exist after b) and what was not.

The private ledger key and connector secrets are encrypted with AES-256-GCM under a master key
(`QUITTANCE_MASTER_KEY` or `QUITTANCE_MASTER_KEY_FILE`, exactly one). At start the server opens the ledger key of every
organisation and refuses to run if it cannot; if the migrations are applied later, it does so before it becomes ready. Keys
are shown only if they follow from the signed key events. Ciphertext format:
`v1 | key_id | 96-bit random nonce | ciphertext`, with associated data `table | column | org_id | row_id`.

## 6. Checks and vantage points

- A **recipe** is Go code with a fixed method: fixed request, and a closed table mapping every observable
  to an outcome and an `outcomeReason` (`docs/architecture/recipes.md`). Outcomes: `exposed`,
  `not_exposed`, `inconclusive`. A failure that prevents the recipe from making its determination is
  `inconclusive`. A definitive negative (connection refused, authoritative NXDOMAIN, a response without
  the marker, a name that resolves only to non-public addresses) is `not_exposed`. A connect timeout is
  `not_exposed` with reason `filtered` only when a path control succeeds (another port on the same
  address answers, or the vantage's operator-configured control endpoint is reachable); otherwise
  `inconclusive`. Every resolved address is checked (bounded); the outcome is `exposed` if any address is.
  The exception is `dns.dangling_cname`, which sends at most one request, to one address (ADR 0009). The hosting
  service chooses the site by host name, so one address answers for all.
- Recipes in v1: `ownership.dns_txt`, `tcp.port_open`, `http.path_exposed`, then `tls.certificate` and
  `dns.dangling_cname`. A recipe never sends a request to a host other than the job's target: redirects
  are recorded as facts and not followed.
- **netguard** (`docs/architecture/netguard.md`): the only package allowed to dial or to construct an
  HTTP client (`Proxy: nil`, forced `DialContext`, no automatic redirects, timeouts, response and
  decompressed-size caps). It resolves, converts to `netip.Addr`, strips zones, unmaps IPv4-mapped IPv6,
  and rejects anything in an explicit prefix table derived from the IANA special-purpose registries
  (default-deny for non-global space, including NAT64, 6to4 and Teredo), then dials the validated literal.
  A test fails the build on `http.DefaultClient`, `http.Get`, `http.DefaultTransport` or bare `net.Dial`
  outside netguard. Tests reach fake targets through an injected allow-list of exact addresses, not a
  global bypass. Every vantage uses the strict policy, in development too (ADR 0010). An observation under a relaxed
  one would carry `netguard: relaxed`, which the verifier reports. Connectors use the same dialer with a
  separate operator-set `QUITTANCE_CONNECTOR_ALLOWED_CIDRS` (empty by default).
- **Vantage points are installation-level**, enrolled by an operator. Enrolment tokens are 256-bit,
  stored hashed, single-use, valid for one hour and only while the person who made them is an operator who is not locked out. Enrolment proves possession of the vantage key by
  signing a server nonce and returns a bearer credential (stored hashed). Jobs are leased with
  `FOR UPDATE SKIP LOCKED`, round-robin across organisations, with lease expiry and bounded retries.
  A result is accepted only if the bearer credential matches the vantage, the observation is signed by
  that vantage's enrolled key, and the predicate repeats the job id, recipe id and version, parameters
  and target exactly; a job accepts one result. Results with members or values that recipes do not record are refused, and
  so are those whose times do not fit the entry that the run answers, the receipt or, for recipes that depend on the clock,
  the lease. A vantage whose clock is off by more than 2 seconds gets no job (ADR 0013).
- **A run ends** when every job is answered or given up, at the latest 15 minutes after it could start. Jobs of a vantage that
  does not report, or whose clock is off, are given up after about a minute. Accepting the last result concludes the run; the scheduler concludes
  whatever is left, so no run depends on a process that survives.
- **The scheduler** keeps no plan: what is due follows from times in the database. It visits the organisations in turn. For each one a round does a bounded amount
  of work in a limited time, and a round that is cut short goes on with the organisation whose turn it was. Every step is one transaction and is decided under the
  lock of the ledger, so it can stop anywhere and run in several servers. What fails is put off and does not hold up the rest (ADR 0014).
- **Built-in vantage:** the server runs one vantage in-process (operator class `built_in`). Its private key is in the database, encrypted under the
  master key, so it stays the same over restarts and in several servers.
- **The program of a vantage** is one loop, for the built-in one and for `quittance vantage`. It runs only recipes that it has itself, with parameters that
  they accept, and signs only what it has observed. When it stops it gives its leases back. A remote one keeps its key in a file with mode 0600.
- **Quorum** (pure function in `evidence/rules`): with `e` exposed and `c` not-exposed observations,
  the verdict is `exposed` if `e >= M`; `not_exposed` if `c >= M` and `e = 0`; otherwise `inconclusive`
  with a reason (`split`, `insufficient_vantages`, `insufficient_results`). M is never lowered: if fewer
  than M eligible vantages exist the verdict is `inconclusive`. N is capped by availability.
- **Closure rule:** K runs with verdict `not_exposed`, with disjoint observations, spanning the minimum
  interval, with the recipe, version and parameters that reproduced the case, evaluated under the policy
  snapshot taken when verification started. Any exposed observation resets the streak; a verdict of
  `exposed` returns the case to `confirmed`; inconclusive runs neither count nor reset.
- **Target authorisation:** jobs are created only for hostnames under a domain whose DNS-TXT proof is
  valid, and proof validity is re-checked when the job is leased. Ownership runs use only installation
  vantages. Proofs are re-verified at least daily and fail after three consecutive checks that find the record missing.
  Whatever the policy says, hosts are checked only within 48 hours after a check has seen the record, and the quotas do not hold up the re-verification of a valid proof (ADR 0013).
- **Budgets:** per-organisation quotas (hostnames, open cases, pending runs, runs per hour) and
  per-hostname minimum spacing between checks are enforced when runs are created. The number of domains has a fixed limit. The quota of
  open cases counts those that a finding opens again. Findings of an organisation are limited to 30,000 within 24 hours (ADR 0016, section 7).

## 7. API conventions

- Base path `/api/v1`. JSON only. Errors are `application/problem+json` (RFC 9457) with a stable `code`.
  Unknown `/api/v1/` and `/vantage/v1/` paths return problem+json 404; 405 responses are problem+json and
  keep the `Allow` header. The web fallback is held by the router outside the pattern table. It
  serves GET and HEAD for paths that match no route and are not reserved (`/api/`, `/vantage/v1/`, and
  everything below `/healthz` and `/readyz`). As a pattern on `/` it would match every method and turn a 405
  into the web page.
- Sessions: 256-bit random tokens; cookie `__Host-quittance_session` (`HttpOnly`, `Secure`, `SameSite=Lax`,
  no `Domain`); new token at sign-in; idle and absolute timeouts. A password change or reset, and
  `users.disabled_at`, end all sessions of the person. A change of role, or disabling a membership, ends only the
  sessions whose active organisation is the one in which the admin acted; sessions active in another continue. Role and
  membership are read anew on every request. CSRF: per-session secret stored server-side, sent as `X-CSRF-Token`, compared in constant time,
  and state-changing requests must also be same-origin (`Origin` / `Sec-Fetch-Site`). In development the cookie
  is `quittance_session` without `Secure`, so that `http://localhost` works.
- API keys: 256-bit random, `Authorization: Bearer`, exempt from CSRF, never combined with cookies. The
  permissions `action.approve`, `case.accept_risk` and `case.attest_closure` are session-only and can
  never be held by an API key. Neither can managing members and keys, which would lead to them, replacing the
  ledger key, changing the policy, nor the operator's permissions.
- Accounts are shared by all organisations and nobody proves an address. Adding an existing account to an
  organisation therefore needs an admin who is also an operator, who must confirm an account that somebody
  else created. An account that still has a temporary password cannot be added.
- First-run setup requires a one-time setup token printed to the server log at first start (or supplied
  as `QUITTANCE_SETUP_TOKEN`) and is disabled permanently once an organisation exists.
- Authorisation: every route is registered through `auth.Routes` with exactly one access: public, signed in, or one
  permission, or the credential of a vantage point, which is good for `/vantage/v1` only. A central table maps roles to permissions (`docs/security/permissions.md` is generated from it).
- Validation: strict decoding (unknown fields rejected), size limits, explicit validation.
- Lists: cursor pagination (`limit` ≤ 200, opaque `cursor`), deterministic ordering.
- A change of the policy names the version it is based on, and a rotation the key it replaces. If either is no longer
  current the answer is 409 and nothing changes. The policy is returned with what a change applies to
  (`docs/decisions/0008-ledger-and-policy.md`, section 7).
- Every member may read the ledger and issue a checkpoint.
- Rate limiting: in-memory token buckets for sign-in (per IP and per account), enrolment of vantages (per IP) and ingestion (per caller: files, and findings by hand).
- A request that changes something and does not get its turn, because others of the organisation are writing, gets 503 `busy`.
  Client IP comes from `X-Forwarded-For` only for peers listed in `QUITTANCE_TRUSTED_PROXIES`.
- Security headers on all responses; strict Content-Security-Policy for the web app. Pack downloads are
  served as attachments with `nosniff` and are limited to admin and approver.

## 8. Web application

Single-page app served from the binary. Data access only through the typed client generated from the
OpenAPI file. No mock data in the shipped bundle. Every data view has loading, empty and error states.
The UI is a convenience layer: the server is the only authority.

## 9. Testing strategy

| Level | What |
|---|---|
| Unit | State transitions, quorum table (ties, M above available, mixed, all-inconclusive), closure rule, fingerprinting, DSSE, ledger hashing, netguard prefix table, validators |
| Integration | Each package against real PostgreSQL as the `quittance_app` role, run with `-p 1` |
| Tenancy | A query with its `org_id` filter removed returns no foreign rows; a transaction with no organisation set returns no rows; a pooled connection reused after another organisation's transaction sees nothing |
| Recipe | Each recipe against in-process fake DNS/HTTP/TLS/TCP targets, covering every row of its outcome table |
| SSRF | Every blocked range, IPv4-mapped IPv6, rebinding between resolution and dial, redirects, proxy environment variables |
| Contract | Every handler response validated against `openapi.yaml` |
| Authorisation matrix | Every endpoint × every role × two organisations × session vs API key |
| Verifier mutation | Flip, drop, reorder, splice and re-hash, truncate the tail, re-sign with a foreign key, unsigned rotation, verdict not supported by its observations; the verifier must fail each |
| Secret hygiene | A target serving a canary secret yields an observation, ledger, pack, log output and webhook payload in which the canary does not appear |
| Round-trip | An envelope with unusual member order, whitespace and URL-safe base64 keeps an identical digest through database and pack |
| Loop | The whole closure loop between real processes, with targets that change, a clock that the test moves, and processes that are killed; the pack is checked with `quittance verify` |
| Soak | Random months with two servers and failures on a fake clock; every ledger verifies and passes an audit that shares no code with the rules, and every case ends where it belongs. About a minute, longer on request (ADR 0014) |
| Web unit / end-to-end | Vitest; one Playwright journey that grows each phase |

Tests never weaken to pass. `.gitattributes` forces LF and marks `testdata` as binary so signed fixtures
have identical bytes on every platform.

## 10. Operations

Configuration by environment variables only (`.env.example` documents all). The master key may be in a file that a variable names. Structured JSON logs to stdout
with request ids; secrets, tokens, credentials and connector configuration are never logged. `/healthz`
(liveness) and `/readyz` (database reachable, migrations current and ledgers prepared, runtime role is not privileged).
Graceful shutdown drains HTTP and releases job leases.

## 11. Known limits (stated, not hidden)

- **The ledger is not tamper-evident against whoever holds the ledger key and the database.** Such a
  party can rewrite history. Checkpoints handed to a third party bound that risk from the moment they are
  handed over; there is no built-in external anchoring in v1.
- **All timestamps are asserted by the signer.** Nothing proves when an entry was really made. If the clock was ahead when
  an entry was made, later entries carry the same time until the clock has caught up.
- **Erasing a retired ledger key does not reach every copy.** Old row versions until the next vacuum, write-ahead logs and
  backups still have it, encrypted under the master key.
- **A lost master key cannot be recovered**, and then no ledger can continue. What is recorded stays verifiable.
- **Verification needs the organisation's key fingerprint from a trusted channel.** Without it a pack
  proves only internal consistency.
- **Statements by people are server-attested.** The ledger records which authenticated user acted; the
  user signs nothing, so user-level non-repudiation is not provided. An admin who can create users can
  defeat four-eyes approval. User and membership changes are in the append-only audit log, so this is visible
  to other admins, but the audit log is not signed, chained, or part of an evidence pack.
- **A self-hosted organisation usually operates its own vantage points.** Evidence records each vantage's
  operator class, and the verifier's summary says when every observer was run by the subject organisation.
- **Observations are attested, not reproducible.** The recorded recipe, version, parameters and target
  let an authorised party run the same check again and compare; they cannot re-create a past network state.
- **A pack discloses every ledger entry of the organisation in its range.** Selective disclosure is future work.
- Evidence proves the digest of what was observed, not its content.
- **A ledger with more than about a million entries has no pack any more,** because every pack carries the digest of each entry since the first
  (64 MiB for a pack, 67 bytes for a digest). Findings that tell nothing new bring about 1,000 entries a day, and what people and keys do to cases at most 10,000,
  but verdicts count too: the default quota of 600 runs an hour, used without a break, gets there in about 70 days, and in about three weeks by calculation if
  somebody with the right to add findings reopens cases on purpose. A format for longer ledgers is future work.
- Rate limits assume a single server process.
- The evidence format is new and is not recognised by any regulator or insurer.
