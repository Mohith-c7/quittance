# Threat model

Owner: Application Security Auditor. Status: living document; revised at every phase gate.
Scope: Quittance v1 as described in `ARCHITECTURE.md`. Method: assets, trust boundaries, then threats per
boundary with the control that answers each and the test that proves the control.

A control without a named test is a claim, not a control. The "Test" column is filled in as phases land;
"planned" means the phase that must deliver it.

## 1. What we protect

| Asset | Why it matters |
|---|---|
| Tenant data (cases, findings, assets, observations) | It is a map of an organisation's weaknesses |
| Ledger integrity and the organisation ledger key | The product's value is that its record can be trusted |
| Master key, connector secrets, vantage credentials, session tokens, API keys | Compromise gives control of the above |
| The right to probe and to act | The platform sends traffic to real hosts and can trigger remediation; misuse harms third parties |
| The hosting environment's internal network | The platform makes outbound connections chosen by its users |

## 2. Actors

- **Anonymous internet user** reaching the API or web app.
- **Authenticated user** of one organisation, at each role, trying to exceed that role or reach another organisation.
- **Holder of an API key.**
- **Vantage point**, honest or compromised (it runs on other machines and holds its own key).
- **Target host**: content it returns is attacker-controlled input to recipes and to the UI.
- **Finding source**: uploaded files and API payloads are attacker-controlled input.
- **Operator / database administrator** of a self-hosted install, who is often also the audited party.
- **Recipient of an evidence pack**, who must not be deceived by a forged, truncated or misleading pack.

## 3. Trust boundaries

1. Internet ↔ HTTP API and web app
2. Server ↔ PostgreSQL
3. Server ↔ vantage points
4. Vantage points and connectors ↔ arbitrary network hosts
5. Platform ↔ evidence-pack recipient (offline)
6. Organisation ↔ organisation inside one install

## 4. Threats and controls

### Boundary 1 — API and web app

| # | Threat | Control | Test |
|---|---|---|---|
| A1 | First visitor to a fresh install becomes admin | One-time setup token from the server log; setup disabled once an organisation exists | planned: phase 1 |
| A2 | Password guessing, credential stuffing | Argon2id; rate limits per IP and per account; client IP only from trusted proxies | planned: phase 1 |
| A3 | Session theft or fixation | 256-bit tokens stored hashed; `__Host-` cookie, HttpOnly, Secure, SameSite=Lax; new token at sign-in; idle and absolute expiry; revoke on password or role change | planned: phase 1 |
| A4 | CSRF | Per-session secret in `X-CSRF-Token`, constant-time compare, same-origin check; API keys never mixed with cookies | planned: phase 1 |
| A5 | Privilege escalation by role | One declared permission per handler; central role table; matrix test over every endpoint, role, organisation and credential type | planned: phase 1, extended each phase |
| A6 | Injection (SQL, header, log) | Parameterised queries only; strict JSON decoding; structured logging | planned: each phase |
| A7 | XSS through target-controlled or finding-controlled strings (titles, headers, hostnames) | React escaping only, no raw HTML rendering; strict Content-Security-Policy with no inline script; pack downloads as attachments with `nosniff` | Phase 0 (CSP, headers): `TestWebAppPolicyForbidsInlineAndForeignCode`, `TestEmbeddedWebApp`, `TestSecurityHeaders`; then each phase |
| A8 | Oversized or malformed input exhausting the server | Body size limits, upload byte and line caps, bounded pagination, quotas | Phase 0 (limits): `TestLimitBody`, `TestOversizedBodyIsRejectedByTheServer`, `TestOversizedBodyIsNotParsedAsAnotherRequest`, `TestReadyzRunsOneSetOfChecksAtATime`; phase 4A (reading uploads): `TestUploadLimits`, `TestLineLimitBoundary`, `TestReadNucleiStopsAtTheLimit`, `TestReadNucleiStopsWithTheContext`, `TestReadNucleiHostileLines`, `TestLongPathsAreCut`, `TestLimitHostnames`, `TestLongNamesAreNotEncoded`; planned: phase 4 (upload endpoint and stored quotas) |
| A9 | Error messages leaking internals | problem+json with stable codes; no stack traces, SQL, or paths in responses | `TestPanicBecomesOpaque500`, `TestUnencodableResponseBecomes500`, `TestReadyz`, `TestErrorsDoNotRevealTheDatabaseURL`, `TestDatabaseURLErrorsDoNotLeakTheValue` |

### Boundary 2 — database

| # | Threat | Control | Test |
|---|---|---|---|
| D1 | A missing `WHERE org_id` leaks another tenant's rows | Forced row-level security under a non-privileged runtime role, in addition to application filtering | Phase 0 (mechanism): `TestRowLevelSecurityFiltersWithoutAnOrgFilter`, `TestNoOrganisationMeansNoRows`, `TestTenantDeleteAndMoveStayInsideTheOrganisation`; planned: phase 1 (all tenant tables) |
| D2 | RLS silently bypassed because the server connects as owner or superuser | Separate owner and runtime roles; server refuses to start with a privileged role; tests run as the runtime role | `TestCheckRuntimeRole`, `TestCheckRuntimeRoleFindsIndirectPrivileges`, `TestCheckRuntimeRoleIgnoresStartUpDisguises`, `TestServerRefusesPrivilegedRoles`, `TestPrivilegeCheckCannotBeDisabledInProductionBinaries`, `TestHarnessConnectsAsTheRuntimeRole` |
| D3 | Tenant context leaking across pooled connections | Transaction-local `set_config` in every transaction, with or without an organisation; no database connection opened outside `store` (build-failing test) | `TestTenantTxSetsContextForTheTransactionOnly`, `TestReusedConnectionSeesNothingOfThePreviousOrganisation`, `TestStaleSessionContextIsIgnored`, `TestConcurrentTenantsNeverSeeEachOther`, `TestRowsDoNotRevealTheConnection`, `TestModuleBoundaries`, `TestBoundaryRulesDetectViolations` |
| D4 | Ledger or audit rows altered or removed through the application's connection | INSERT and SELECT only for the runtime role; row triggers; truncate trigger; gapless `seq` | planned: phase 2 |
| D5 | Database compromise reveals secrets | Ledger private keys and connector secrets encrypted under a master key held outside the database, with row-bound associated data; credentials stored as hashes | Phase 2 (encryption): `TestEncryptDecrypt`, `TestDecryptRejectsEveryChangedByteAndLength`, `TestDecryptBindsTheLocation`, `TestDecryptWithAnotherKey`, `TestNoncesAreUnique`, `TestMasterKeyIsNotPrinted`; planned: phase 2, phase 6 |
| D6 | An edited migration diverges environments | Forward-only runner with checksums and an advisory lock | `TestMigrateAndCheckMigrations`, `TestFailedMigrationLeavesTheLastCompleteVersion`, `TestMigrateWaitsForTheLockAndHonoursTheContext` |
| D7 | Credentials and tenant data read or changed between the server and a database on another machine | `sslmode=verify-full` documented; a warning in the log in production if the connection can be unencrypted or the certificate is not verified. The operator decides, so this is not enforced | `TestTransportWarning`, `TestProductionWarnsAboutUnprotectedDatabaseConnections` |
| D8 | A second installation on the same PostgreSQL cluster reads the first one's data through the shared group role | None in the program: `docs/deployment/database.md` requires one cluster per installation | none; operator's responsibility |

### Boundary 3 — vantage points

| # | Threat | Control | Test |
|---|---|---|---|
| V1 | An outsider enrols a rogue vantage | Operator-created, hashed, single-use, one-hour enrolment tokens; proof of possession of the vantage key | planned: phase 3 |
| V2 | A vantage submits results for jobs it was not given, or alters the job | Result accepted only with the vantage's credential, its enrolled key's signature, and a predicate that repeats job id, recipe, version, parameters and target exactly; one result per job | planned: phase 3 |
| V3 | Replay of an old observation | Job ids are single-use and bound into the signed predicate | planned: phase 3 |
| V4 | A compromised vantage lies about an outcome | Quorum with `2M > N`; M never lowered; `not_exposed` needs zero dissent; evidence records each vantage and its operator class. A single compromised vantage cannot close a case when N ≥ 3. With N = 1 there is no protection, and evidence says so | planned: phase 3 |
| V5 | Knocking vantages offline to weaken quorum | Too few vantages gives `inconclusive`, never a lower threshold | planned: phase 3 |
| V6 | A malicious server directs vantages at victims | Vantages apply netguard themselves and only run built-in recipes with validated parameters; they never execute server-supplied code | planned: phase 3 |

### Boundary 4 — outbound network

| # | Threat | Control | Test |
|---|---|---|---|
| N1 | SSRF into the hosting network or cloud metadata, via literal, DNS, IPv4-mapped IPv6, NAT64/6to4/Teredo, alternate encodings, rebinding or redirects | netguard: resolve, normalise, check against an explicit non-global prefix table, dial the validated literal; no automatic redirects; all HTTP clients built in netguard with no proxy; build-failing lint | `TestDenyTableRefusesFirstMiddleAndLastAddress`, `TestEveryRegistryPrefixIsDenied`, `TestDenyTableMatchesTheSpecification`, `TestAddressesThatNoRegistryLists`, `TestMappedAddressesAreJudgedAsIPv4`, `TestInvalidAddressesAreRefused`, `TestResolveHostForms`, `TestResolveSeparatesAllowedFromDenied`, `TestDialTCPValidatesAgain`, `TestRebinding`, `TestHTTPClientReturnsRedirects`, `TestHTTPClientIsPinned`, `TestProxyEnvironmentIsIgnored`, `TestEveryClientHasTheRequiredSettings`, `TestSourceWalk`, `TestSourceWalkFindsForbiddenCalls`, `TestSourceWalkRules` |
| N2 | Probing hosts the organisation does not own | Jobs only for hostnames under a DNS-proven domain, re-checked at lease time; recipes never contact a host other than the target; redirects recorded, not followed | Phase 3A (only the target is contacted, redirects are recorded): `TestHTTPRedirectFacts`, `TestRecipeDoesNotFollowARebindingName`, `TestHTTPClientIsPinned`; planned: phase 3B (jobs only under a proven domain, re-check at lease time) |
| N3 | Ownership proof obtained without real control | DNS-TXT at a fixed label with an organisation-bound random value; installation vantages only; quorum; 90-day cap; daily re-verification; failure after consecutive misses | planned: phase 3 |
| N4 | Platform used to flood a target | Per-organisation quotas, per-hostname spacing, non-intrusive recipes, bounded retries | planned: phase 3 |
| N5 | Target returns huge, slow or hostile responses | Timeouts, response and decompressed-size caps, no parsing beyond what the recipe needs | `TestResponseSizeLimits`, `TestResponseTimeouts`, `TestHTTPBodyLimit`, `TestHTTPConnectionOutcomes`, `TestSlowLorisServers`, `TestExpensiveRegexRespectsTheJobTimeout`, `TestExpensiveRegexOnSixteenAddressesRespectsTheJobTimeout`, `TestErrorsAndLogsDoNotQuoteTheResponse` |
| N6 | The platform becomes a store of the customer's leaked secrets | Observations hold bounded facts and a body digest only; response bodies never stored; ingestion allow-lists fields; canary test across observation, ledger, pack, logs and webhook payload | Phase 3A and 5A (results of the recipes and their logs): `TestSecretHygiene`, `TestErrorsAndLogsDoNotQuoteTheResponse`, `TestCertificateSecretHygiene`, `TestDanglingSecretHygiene`; phase 4A (what is kept from a finding, and logs): `TestCanaryDoesNotSurvive`, `TestPathParametersAreRemoved`, `TestDeceptiveTargets`; planned: phase 4 (database, ledger and pack), phase 6 (webhook payload) |
| N7 | Webhook connector abused to reach internal services or leak data | Same dialer; operator-set allow-list for private receivers; HTTPS only; HMAC with a per-connector secret; no redirects; payload carries identifiers, not evidence bodies | planned: phase 6 |

### Boundary 5 — evidence recipient

| # | Threat | Control | Test |
|---|---|---|---|
| E1 | A wholly fabricated pack verifies | Verifier requires the ledger-key fingerprint from a trusted channel; all other keys derived from signed key events | `TestForeignKey`, `TestVerifyWithoutTrustedKey`, `TestSelfConsistentCheckStillFindsForgedEntries`, `TestCommand` |
| E2 | Entries dropped, reordered or spliced with hashes recomputed | Chain position inside each signed statement | `TestStructuralMutations`, `TestEveryEntryAndObservationIsNeeded`, `TestFlippedBytesInEveryEnvelope` |
| E3 | Tail truncated to hide a regression | Signed head checkpoint in every pack; optional earlier external checkpoint | `TestStructuralMutations`, `TestEveryFlippedByteOfTheLastEntryAndTheCheckpoint`, `TestEarlierCheckpoint` |
| E4 | A conclusion not supported by its evidence (closure citing exposed observations, one vantage counted twice, wrong target), or old observations reused as new evidence | Verifier recomputes verdicts and closures with the same pure rule functions the server uses. Reuse: runs and observations are identified by what the vantage signed (`runId`, `jobId`), each is used once in a ledger, and every observation starts no earlier than the entry it answers | Phase 2: `TestUnsupportedConclusions`, `TestOwnershipMutations`, `TestEvaluateClosure`; reuse: `TestRewrappedRunCountsOnce`, `TestRunConcludedByTwoEntries`, `TestObservationsMustFollowTheEventTheyAreAbout`, `TestClosureMustNotReuseObservationsFromBeforeTheFixClaim`, `TestAuditRecheckNeedsItsOwnRun`, `TestAuditOwnershipRenewalNeedsItsOwnRun`; planned: completed in phase 4 |
| E5 | Policy lowered to close cases and then restored | Effective policy recorded in each verdict and closure; policy changes are ledger entries | planned: phase 3 |
| E6 | A vantage key used to forge ledger entries, or a retired key used later | Role separation; key validity by `seq` range; a checkpoint after a rotation is signed by the incoming key | `TestKeyMutations`, `TestCheckpointAtARotationIsSignedByTheIncomingKey`, `TestReturningVantagePointWithANewKey` |
| E7 | A misleading human-readable summary | The verifier ignores embedded summaries and prints its own, which says what was not established | `TestEmbeddedSummariesAreIgnored`, `TestGapBeforeTheClosureIsNotExplainedAway`, `TestLaterEntriesOfACaseMayBeUndisclosed`, `TestRelaxedObservationsAreReported` |

### Boundary 6 — approvals

| # | Threat | Control | Test |
|---|---|---|---|
| P1 | Self-approval through an API key or a second identity | Approval, risk acceptance and attestation are session-only; keys record their creator; four-eyes compares users | planned: phases 5, 6 |
| P2 | Approve one thing, execute another | Immutable actions; intent digest covered by the approval; connector config version; expiry | planned: phase 6 |
| P3 | Double execution | Compare-and-swap to `executing`; idempotency key | planned: phase 6 |
| P4 | Silencing a real exposure by acceptance | Approver or admin only; justification and expiry mandatory; recorded on the ledger | planned: phase 5 |

## 5. Accepted risks (not mitigated in v1)

1. **The key holder can rewrite the ledger.** An operator with the master key and database access can
   regenerate history. External checkpoints limit this from the moment they are shared.
2. **Timestamps are self-asserted.**
3. **No user-level non-repudiation.** People's statements are attested by the server.
4. **An admin can defeat four-eyes** by creating a second user; this is visible on the ledger.
5. **Self-operated vantage points are not independent** of the audited organisation.
6. **Rate limits are per process.**
7. **Availability:** no protection against a flood from the internet beyond body limits and rate limits;
   a reverse proxy is expected in production.
8. **Anonymous clients can read build information.** `GET /api/v1/meta` returns the version, the Go version and,
   if the build recorded them, the commit, its time and whether the source was modified. This helps an attacker
   match an installation to known vulnerabilities. It is accepted in phase 0, where the status page is the only
   page and there is no sign-in to put it behind. Phase 1 adds authentication and must decide again whether
   anonymous clients get more than `version`.

## 6. Out of scope

Physical security, host hardening, the security of PostgreSQL itself, supply-chain attacks on the Go and
npm ecosystems beyond pinned dependencies and vulnerability scanning, and denial of service at the network layer.
