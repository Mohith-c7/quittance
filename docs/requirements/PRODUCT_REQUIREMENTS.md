# Quittance — product requirements (v1)

Owner: Product Manager. Product decision: `docs/decisions/0001-product-idea.md`.
Revision 2 (2026-12-24), after the design review in `docs/decisions/0002-design-review.md`.
Verified facts cite `docs/research/`; everything marked **Assumption** is not verified.

## 1. Problem

Security teams already know about most of the exposures that later hurt them. What fails is the path from
"found" to "provably gone": findings are noisy and often not reproducible, nobody owns them, fixes are not
independently verified, and the result cannot be shown to an auditor, regulator, insurer or customer as
evidence (ADR 0001, Context). External attack-surface and digital-risk tools such as ShadowMap and CloudSEK
stop at a finding or a ticket.

## 2. Product in one sentence

Quittance takes exposure findings from any source, proves the asset is yours, reproduces the finding from
independent vantage points, drives it to an owner and an approved action, verifies from outside that it is
gone and stays gone, and records every step as signed evidence that can be verified offline by anyone who
holds the organisation's key fingerprint.

## 3. Users

| Persona | Needs |
|---|---|
| Exposure / vulnerability management lead (primary) | One queue of exposures that are real, owned, and tracked to verified closure |
| Security analyst | Evidence for each finding; no time wasted on non-reproducible claims |
| Asset / service owner | A clear, minimal ask with proof, and confirmation when the fix worked. In v1 an owner is a team label on a case; statements are made by signed-in users |
| Approver (security or change manager) | A gate before any action or risk acceptance, with full context and a record |
| Auditor / GRC / CISO | An evidence pack that can be checked independently, given the organisation's key fingerprint through a trusted channel |
| Operator | Self-hosted deployment, organisations, vantage points |
| Organisation admin | Users, roles, keys, policy |

**Assumption:** first buyers are regulated mid-size enterprises and MSSPs that need audit-ready closure
evidence and may require self-hosting. The research found pricing and SME evidence thin.

## 4. Principles (non-negotiable product rules)

1. **No proof, no verified status.** A finding is a claim until a versioned check recipe reproduces it.
   The UI and API never present an unreproduced claim as confirmed or an unverified fix as verified.
2. **No active check without ownership proof.** Checks run only against hostnames under a domain whose
   control has been proven by DNS and whose proof is currently valid, and never against any other host.
3. **No action and no risk acceptance without approval** by an authorised, signed-in person.
4. **Every lifecycle transition is recorded** on the signed, append-only ledger in the same database
   transaction as the state change.
5. **Honest evidence.** Evidence states how many vantage points observed what, who operates them, and
   what the verifier could not prove. Nothing is rounded up.
6. **Non-intrusive checks only.** Checks observe (DNS query, TCP connect, TLS handshake, HTTP GET of a
   named path). They never exploit, authenticate, or modify the target.
7. **Evidence never stores what it found.** Response bodies and secrets are never stored, logged or exported.

## 5. Scope

### In scope for v1

| Epic | Summary |
|---|---|
| E1 Identity and tenancy | Setup, organisations, users, roles, sessions, API keys, audit events, database-enforced tenant isolation |
| E2 Evidence core | Signed statements, per-organisation hash-chained ledger with signed chain position, key events, checkpoints, offline verifier with a trust anchor and rule checks, written spec |
| E3 Assets and ownership proof | Domains, hostnames, DNS-TXT control challenge, automatic re-verification and expiry |
| E4 Check engine and vantage points | Fixed-method recipes, operator-enrolled vantage points, job leasing, signed observations, quorum |
| E5 Exposure cases | Ingestion (manual, nuclei JSONL, generic API), dedupe, reproduction, state machine, teams, owner rules, unowned queue, SLA due dates, risk acceptance, closure attestation |
| E6 Actions and approvals | Webhook connector, propose/approve/execute bound to an intent digest, optional four-eyes |
| E7 Verification and regression watch | Fix verification by quorum over consecutive runs, scheduled re-checks, automatic reopen |
| E8 Evidence packs and metrics | Export for a period, offline verification, exposure-duration and verified-closure metrics |
| E9 Web application | All of the above usable end to end in the browser |

### Out of scope for v1 (must not be faked or implied)

Dark-web / stealer-log data; brand and phishing takedown; vendor ratings; seedless discovery and
internet-wide scanning; exploit execution; LLM-driven investigation; SSO/SAML/SCIM; billing; HTTP-file
ownership proof; a dispute workflow; email-authentication checks; DNS-provider remediation connectors;
selective-disclosure packs; external anchoring of the ledger; storage of raw responses; a vantage network
operated by us; regulator acceptance of the record format.

## 6. Functional requirements and acceptance criteria

### E1 Identity and tenancy

- E1.1 First-run setup requires the one-time setup token from the server log (or `QUITTANCE_SETUP_TOKEN`),
  creates the first organisation and an operator-admin exactly once, and is disabled for good afterwards.
- E1.2 Sign-in with email and password; Argon2id; server-side sessions with idle and absolute expiry,
  revocation and a new token at sign-in; CSRF token plus same-origin check on state-changing cookie requests.
  A password change or reset, and locking a person out of the installation (`users.disabled_at`), end all sessions
  of the person. A change of role, or disabling a membership, ends only the sessions whose active organisation is
  the organisation in which the admin acted; sessions active in another organisation continue. Role and membership
  are read anew on every request.
- E1.3 Roles `admin`, `approver`, `analyst`, `viewer`, plus the `operator` flag. A documented permission
  table is enforced server-side on every endpoint and tested (endpoint × role × organisation × credential type).
  `action.approve`, `case.accept_risk`, `case.attest_closure` belong to approver and admin and are session-only.
- E1.4 API keys: admin-created, shown once, stored hashed, one organisation and one role, record their
  creator, revocable, carry last-used time, and can never hold a session-only permission.
- E1.5 Tenant isolation is enforced twice: in every query and by forced row-level security under a
  non-privileged runtime role. Tests prove it at the database layer (ARCHITECTURE §9, Tenancy).
- E1.6 Authentication and administration events are in an append-only audit log; sign-in is rate-limited
  per IP (honouring only trusted proxies) and per account.

### E2 Evidence core

- E2.1 Every evidence object is an in-toto Statement v1 in a DSSE envelope signed with Ed25519, parseable
  by standard in-toto/DSSE tooling.
- E2.2 Per-organisation append-only ledger: chain position is inside the signed statement; the runtime
  role can only insert and select; update, delete and truncate are rejected; `seq` is gapless.
- E2.3 `quittance verify` requires a trusted ledger-key fingerprint, derives all keys from signed key
  events, checks signatures, roles, hashes, signed chain positions, verdict and closure rules, legal
  transitions and checkpoints, prints what was and was not proven, and exits non-zero with a precise
  reason on any failure. Without a trusted key it reports self-consistency only with a distinct exit code.
  It needs no network and no database.
- E2.4 Any change to signed or chained content, any dropped, reordered or spliced entry (even with all
  unsigned hashes recomputed), any truncated tail relative to the embedded checkpoint, any foreign key and
  any conclusion not supported by its observations is detected (mutation tests).
- E2.5 The predicate types, chain construction, pack format and verifier algorithm are specified in
  `docs/architecture/evidence-spec.md` before any statement is signed.
- E2.6 The organisation's ledger-key fingerprint is shown in the UI and printed by `quittance key`; a
  signed checkpoint can be downloaded at any time.

### E3 Assets and ownership proof

- E3.1 A user adds a domain; the system issues a random challenge value bound to the organisation and
  domain and shows the exact TXT record to create at `_quittance-challenge.<domain>`.
- E3.2 Verification runs only through installation vantage points and succeeds only when the quorum
  observes the exact value.
- E3.3 A proof is valid for at most 90 days, is re-verified automatically at least daily, fails after
  consecutive misses, and is checked again when a job is leased. An invalid proof stops checks for that
  domain; affected cases show why.
- E3.4 Hostnames exist only under a domain of the same organisation and inherit its DNS proof. Names are
  normalised (case, trailing dot, IDNA A-label); suffix-only and invalid names are rejected.
- E3.5 Proof issuance, success, failure, renewal and expiry are ledger entries.

### E4 Check engine and vantage points

- E4.1 Recipes, each versioned, with a published closed outcome table: `ownership.dns_txt`,
  `tcp.port_open`, `http.path_exposed`, `tls.certificate`, `dns.dangling_cname`.
- E4.2 A run yields `exposed`, `not_exposed` or `inconclusive` with an outcome reason and bounded
  structured facts. A failure that prevents a determination is `inconclusive`; definitive negatives are
  `not_exposed`; a timeout is `not_exposed` (reason `filtered`) only when the job's control step succeeded.
- E4.3 Vantage points are enrolled by an operator with a single-use, one-hour token, prove possession of
  their key, lease jobs, and return observations signed with that key; the server rejects any observation
  that does not match the leased job exactly or is not signed by that vantage's key.
- E4.4 No recipe or connector can reach a non-global address (ARCHITECTURE §6, netguard), including after
  DNS resolution and through redirects, proxies or alternate address encodings. No recipe contacts a host
  other than its target.
- E4.5 Quorum policy satisfies `1 <= M <= N` and (`N = 1` or `2M > N`). M is never lowered; too few
  vantage points gives `inconclusive`. Verdict rules are exactly those in ARCHITECTURE §6. Single-vantage
  operation is possible only when the organisation sets N = 1 and is labelled everywhere evidence is shown.
- E4.6 Jobs have leases, bounded retries and timeouts; a vanished vantage does not stall a run.
- E4.7 Per-organisation quotas and per-hostname spacing bound the traffic an organisation can cause.

### E5 Exposure cases

- E5.1 Findings arrive by manual entry, nuclei JSONL upload, or the generic JSON API. Only an allow-list
  of fields is stored. Uploads are size- and line-capped and return accepted and rejected counts with reasons.
- E5.2 Targets are normalised (scheme, port, case, trailing dot, IDNA). A finding under a domain of the
  organisation creates the hostname if needed; one outside every organisation domain, or with an IP-only
  target, is rejected with a reason. Findings are deduplicated into cases by fingerprint.
- E5.3 A finding that maps to a recipe (`docs/architecture/finding-mapping.md`, a versioned table) is
  reproduced automatically once its domain proof is valid; proof success enqueues reproduction for waiting
  cases. Unmapped findings are `unverifiable` and can reach only `closed_attested`.
- E5.4 Case states and transitions are exactly those in ARCHITECTURE §4, enforced server-side; each
  transition is a ledger entry; an illegal transition returns 409.
- E5.5 Teams and owner rules assign a team by hostname pattern and recipe; unmatched cases are in an unowned queue.
- E5.6 SLA policy maps severity to days; each confirmed case has a due date; overdue cases are queryable.
- E5.7 Risk acceptance (justification and expiry) and closure attestation require approver or admin in a
  signed-in session, obey the four-eyes setting, and are recorded as server-attested ledger entries naming
  the user. An expired or revoked acceptance returns the case to `new`.
- E5.8 Case lists support filtering, sorting and cursor pagination.

### E6 Actions and approvals

- E6.1 Connector secrets are encrypted at rest and never returned by the API, logged, or placed in evidence.
- E6.2 An action is immutable once proposed and carries an intent digest over the connector, its config
  version, the parameters and the target. Approval covers that digest, expires (default 24 hours), is
  session-only, and with four-eyes on must come from a different user than the proposer (for key-proposed
  actions, than the key's creator). Editing a connector voids pending approvals. Policy and four-eyes
  changes are ledger entries and apply only to actions proposed afterwards.
- E6.3 Execution is single-shot (compare-and-swap), re-validates the ownership proof and case state, and
  for the webhook connector sends an HTTPS POST with an idempotency key, timestamp and HMAC-SHA256 under a
  per-connector secret, with a timeout, bounded retries and no redirects.
- E6.4 A successful action never closes a case; it moves it to `verifying`.

### E7 Verification and regression watch

- E7.1 `closed_verified` requires K runs with verdict `not_exposed`, with disjoint observations, spanning
  the minimum interval, using the recipe, version and parameters that reproduced the case, under the
  policy snapshot taken when verification started. The closure entry records M, N, K, the interval and
  every observation digest.
- E7.2 Any exposed observation resets the clean streak; a verdict of `exposed` returns the case to `confirmed`.
- E7.3 Closed-verified cases are re-checked on a schedule; a verdict of `exposed` reopens the case and
  records a regression.
- E7.4 Inconclusive runs neither count nor reset. A verification window that elapses without closure
  returns the case to `confirmed` with reason `verification_stalled`.

### E8 Evidence packs and metrics

- E8.1 A user with admin or approver role exports a pack for a period; it is a contiguous ledger range
  with its observations, key events and a head checkpoint, and it verifies offline with the trusted key.
- E8.2 Metrics are computed from stored data only: open cases by state and severity, exposure duration,
  time to verified closure, share closed with verification, regression count, SLA compliance.
- E8.3 An empty system shows empty states, not sample data.

### E9 Web application

- E9.1 Every delivered feature is reachable and usable in the browser; no dead controls or placeholders.
- E9.2 Loading, empty and error states exist for every data view; forms validate and show server errors.
- E9.3 Usable at 375 px, 768 px and desktop widths; keyboard-operable; labelled controls.
- E9.4 The UI enforces nothing on its own; the server is the authority.

## 7. Non-functional requirements

- Security: threat model written before the evidence and vantage code; OWASP Top 10 reviewed per phase.
- Reliability: transactional state changes; idempotent job completion; safe restart at any point.
- Performance (**Assumption** for sizing): 10,000 cases and 100,000 observations remain responsive on a
  single node. Measured before release at whatever scale the build machine allows, and reported as measured.
- Deployability: one Go binary with embedded web assets plus PostgreSQL 16; container image and compose
  file provided; no Docker needed for local development or tests.
- Licensing: runtime dependencies only under MIT, BSD, Apache-2.0, ISC, 0BSD or MPL-2.0 (unmodified).

## 8. Out-of-band dependencies

- Multi-region vantage deployment needs infrastructure the build environment lacks; multiple vantage
  processes are tested on one machine.
- The container image is built and tested in CI, not on the build machine (no Docker daemon there).
