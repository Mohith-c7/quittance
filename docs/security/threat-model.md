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
| A1 | First visitor to a fresh install becomes admin | One-time setup token from the server log; setup disabled once an organisation exists; attempts limited per IP | `TestSetup`, `TestConcurrentSetupCreatesOneOrganization`, `TestServerPrintsTheSetupTokenOnlyUntilSetup`, `TestChosenSetupTokenIsUsedAndNotLogged`, `TestSignInIsRateLimited` |
| A2 | Password guessing, credential stuffing | Argon2id; rate limits per IP and per account; client IP only from trusted proxies; the answer does not reveal whether an account exists | `TestHashAndVerify`, `TestProductionHashParamsMeetTheMinimum`, `TestVerifyWithoutAnAccountCostsTheSame`, `TestSignInFailuresLookAlike`, `TestSignInIsRateLimited`, `TestLimiter`, `TestLimiterMemoryIsBounded`, `TestClientIP` |
| A3 | Session theft or fixation | 256-bit tokens stored hashed; `__Host-` cookie, HttpOnly, Secure, SameSite=Lax; new token at sign-in; idle and absolute expiry; a password change ends all sessions, a change of role or disabling a member those in that organisation; the role is read anew for every request | `TestTokens`, `TestSessionCookieAttributes`, `TestSignInReplacesTheSession`, `TestSessionExpiry`, `TestChangePassword`, `TestMembers`, `TestMembershipChangeEndsOnlySessionsOfThatOrganisation`, `TestPasswordAndLockEndSessionsInEveryOrganisation`, `TestSwitchDuringMembershipChange`, `TestPasswordChangeDuringMembershipChange`, `TestLockUserDetectsAChangedPassword` |
| A4 | CSRF | Per-session secret in `X-CSRF-Token`, constant-time compare, same-origin check; API keys never mixed with cookies | `TestCrossSiteRequestsAreRejected`, `TestAPIKeys` |
| A5 | Privilege escalation by role | One declared permission per handler; central role table; matrix test over every endpoint, role, organisation and credential type | `TestAuthorizationMatrix` (extended each phase), `TestEveryRouteDeclaresItsAccess`, `TestRoutesRejectMissingDeclarations`, `TestPermissionTable`, `TestAPIKeyNeverHoldsASessionOnlyPermission`, `TestPermissionsDocumentIsCurrent`, `TestTemporaryPasswordMustBeReplaced`, `TestLastAdminCannotBeRemoved`, `TestAdminsCannotRemoveEachOtherAtTheSameTime` |
| A6 | Injection (SQL, header, log) | Parameterised queries only; strict JSON decoding; structured logging; no secrets in logs or audit events | Phase 1: `TestDecodeJSON`, `TestValidatorText`, `TestValidEmail`, `TestNoSecretsInAuditEventsOrLogs`; then each phase |
| A7 | XSS through target-controlled or finding-controlled strings (titles, headers, hostnames) | React escaping only, no raw HTML rendering; strict Content-Security-Policy with no inline script; pack downloads as attachments with `nosniff` | Phase 0 (CSP, headers): `TestWebAppPolicyForbidsInlineAndForeignCode`, `TestEmbeddedWebApp`, `TestSecurityHeaders`; then each phase |
| A8 | Oversized or malformed input exhausting the server | Body size limits, upload byte and line caps, bounded pagination, quotas | Phase 0 (limits): `TestLimitBody`, `TestOversizedBodyIsRejectedByTheServer`, `TestOversizedBodyIsNotParsedAsAnotherRequest`, `TestReadyzRunsOneSetOfChecksAtATime`; phase 4A (reading uploads): `TestUploadLimits`, `TestLineLimitBoundary`, `TestReadNucleiStopsAtTheLimit`, `TestReadNucleiStopsWithTheContext`, `TestReadNucleiHostileLines`, `TestLongPathsAreCut`, `TestLimitHostnames`, `TestLongNamesAreNotEncoded`; phase 4B (packs, see A13); phase 4C (upload endpoint, quotas): `TestUploads`, `TestUploadsAreLimited`, `TestFindingsAreLimited`, `TestActionsOnCasesAreLimited`, `TestQuotasOfFindings`; phase 4C (one organisation cannot hold up the scheduled work of the others): `TestATaskThatHangsIsCutOff`, `TestShortRoundsReachEveryOrganisation`, `TestASweepIsBounded`, `TestABrokenCaseHoldsUpNobody`; phase 4C (writers of one organisation cannot use up the connections to the database): `TestAuditAnUploadDoesNotStopOtherOrganisations`, `TestAnUploadOfNewCasesDoesNotStopOtherOrganisations`, `TestWritersWaitWithoutAConnection`, `TestQueue` |
| A9 | Error messages leaking internals | problem+json with stable codes; no stack traces, SQL, or paths in responses | `TestPanicBecomesOpaque500`, `TestUnencodableResponseBecomes500`, `TestReadyz`, `TestErrorsDoNotRevealTheDatabaseURL`, `TestDatabaseURLErrorsDoNotLeakTheValue` |
| A10 | An admin of one organisation makes or uses the account of a person in another, to get into that organisation or to disturb the person (boundary 6) | Adding an existing account needs an operator; the origin of an account that somebody else made must be confirmed; none with a temporary password; no password reset in the API; an admin ends only sessions in their own organisation | `TestAuditAccountMadeInOneOrganisationDoesNotOpenAnother`, `TestAuditAdminCannotEndSessionsInAnotherOrganisation`, `TestMembershipChangeEndsOnlySessionsOfThatOrganisation`, `TestAddingAnExistingAccount`, `TestAddressCanBeFreed`, `TestResetPasswordCommand`, `TestAuthorizationMatrix` |
| A11 | Someone whose access has ended goes on with an API key they created | Locking a person out of the installation stops their keys; the admin who disables or demotes a member sees how many remain (accepted risk 12) | `TestKeysOfPeopleWhoLeave` |
| A12 | Guessing passwords or the setup token goes unnoticed | Every admitted failure is an audit event, and the first refusal after each admitted attempt | `TestRefusedAttemptsAreInTheAuditLog`, `TestLimiterAnnouncesRefusalsOnce`, `TestWrongCurrentPasswordIsInTheAuditLog` |
| A13 | One organisation uses evidence packs to exhaust the memory or the disk of the server, or to keep the others from their packs (boundary 6) | One pack at a time, of at most 64 MiB; organisations take turns, however many requests each has; a file is sent in parts from the database, to clients that keep reading; a quota of stored packs per organisation and day (accepted risk 17) | `TestPacksAreMadeOneAtATime`, `TestOrganisationsTakeTurns`, `TestAuditOneOrganisationCannotKeepOthersFromTheirPacks`, `TestABusyServerSaysSo`, `TestAuditStalledDownloadsDoNotPileUpInMemory`, `TestQASlowDownloadsDoNotPileUpInMemory`, `TestPacksThatAreRefused`, `TestQuotaOfStoredPacks` |
| A14 | Findings, sent again and again, fill the ledger of an organisation until it can export no pack any more, for good | Findings that tell nothing new share an entry after 1,000 entries a day; 30,000 findings a day; 10,000 changes of cases by people and keys a day; rate limits per caller (ADR 0016, section 7; accepted risk 21) | `TestAuditRepeatedUploadsDoNotUseUpTheLedger`, `TestRepeatedFindingsDoNotFillTheLedger`, `TestFindingsAreLimited`, `TestActionsOnCasesAreLimited` |

### Boundary 2 — database

| # | Threat | Control | Test |
|---|---|---|---|
| D1 | A missing `WHERE org_id` leaks another tenant's rows | Forced row-level security under a non-privileged runtime role, in addition to application filtering | Phase 0 (mechanism): `TestRowLevelSecurityFiltersWithoutAnOrgFilter`, `TestNoOrganisationMeansNoRows`, `TestTenantDeleteAndMoveStayInsideTheOrganisation`. Phase 1 (every tenant table; a new one without coverage fails): `TestEveryTableIsGlobalOrIsolated`, `TestTenantTablesReturnNoForeignRowsWithoutAFilter`, `TestTenantTablesReturnNoRowsWithoutAnOrganization`, `TestTenantTablesHideRowsFromTheNextUserOfAConnection`, `TestLookupFunctionsAreNarrow`, `TestRuntimeRoleHasOnlyTheNeededPrivileges` |
| D2 | RLS silently bypassed because the server connects as owner or superuser | Separate owner and runtime roles; server refuses to start with a privileged role; tests run as the runtime role | `TestCheckRuntimeRole`, `TestCheckRuntimeRoleFindsIndirectPrivileges`, `TestCheckRuntimeRoleIgnoresStartUpDisguises`, `TestServerRefusesPrivilegedRoles`, `TestPrivilegeCheckCannotBeDisabledInProductionBinaries`, `TestHarnessConnectsAsTheRuntimeRole` |
| D3 | Tenant context leaking across pooled connections | Transaction-local `set_config` in every transaction, with or without an organisation; no database connection opened outside `store` (build-failing test) | `TestTenantTxSetsContextForTheTransactionOnly`, `TestReusedConnectionSeesNothingOfThePreviousOrganisation`, `TestStaleSessionContextIsIgnored`, `TestConcurrentTenantsNeverSeeEachOther`, `TestRowsDoNotRevealTheConnection`, `TestModuleBoundaries`, `TestBoundaryRulesDetectViolations` |
| D4 | Ledger or audit rows altered or removed through the application's connection | INSERT and SELECT only for the runtime role; row triggers; truncate trigger; a trigger that recomputes the hash chain and requires gapless `seq` | Phase 1 (audit events): `TestAuditEventsAreAppendOnly`. Phase 2 (ledger): `TestLedgerTablesAreAppendOnly`, `TestLedgerEntriesContinueTheChain`, `TestTamperingWithTheRuntimeRole`, `TestConcurrentWritersKeepOneChainPerOrganisation`, `TestFailedTransactionLeavesNothing`, `TestLockOrder`, `TestWritersDoNotDeadlock`, `TestChangedRowsAreNotPassedOn` |
| D5 | Database compromise reveals secrets | Ledger private keys and connector secrets encrypted under a master key held outside the database, with row-bound associated data; credentials stored as hashes | Phase 2 (encryption): `TestEncryptDecrypt`, `TestDecryptRejectsEveryChangedByteAndLength`, `TestDecryptBindsTheLocation`, `TestDecryptWithAnotherKey`, `TestNoncesAreUnique`, `TestMasterKeyIsNotPrinted`, `TestAuditMasterKeyInTheFileVariableIsNotPrinted`. Phase 2 (ledger keys): `TestMasterKey`, `TestMasterKeyAtStart`, `TestWrongMasterKeyWritesNothing`, `TestWrongMasterKeyIsFoundAfterALateMigration`, `TestKeysThatCannotBeUsed`, `TestRotationErasesTheOutgoingKey`, `TestLedgerConstraints`, `TestNoKeyMaterialLeavesTheServer`; planned: phase 6 (connector secrets) |
| D6 | An edited migration diverges environments | Forward-only runner with checksums and an advisory lock | `TestMigrateAndCheckMigrations`, `TestFailedMigrationLeavesTheLastCompleteVersion`, `TestMigrateWaitsForTheLockAndHonoursTheContext` |
| D7 | Credentials and tenant data read or changed between the server and a database on another machine | `sslmode=verify-full` documented; a warning in the log in production if the connection can be unencrypted or the certificate is not verified. The operator decides, so this is not enforced | `TestTransportWarning`, `TestProductionWarnsAboutUnprotectedDatabaseConnections` |
| D8 | A second installation on the same PostgreSQL cluster reads the first one's data through the shared group role | None in the program: `docs/deployment/database.md` requires one cluster per installation | none; operator's responsibility |

### Boundary 3 — vantage points

| # | Threat | Control | Test |
|---|---|---|---|
| V1 | An outsider enrols a rogue vantage | Operator-created, hashed, single-use, one-hour enrolment tokens, which stop working when their operator is locked out or demoted; proof of possession of the vantage key over a challenge; attempts limited per IP; the operator's permission is session-only; every enrolment is on every ledger | `TestEnrolment`, `TestEnrolmentIsRefused`, `TestATokenEnrolsOnlyOne`, `TestEnrolmentIsRateLimited`, `TestNamesAreGivenOnce`, `TestOperatorManagesVantagePoints`, `TestLedgersCatchUp`, `TestRulesForKeysOfVantagePoints`, `TestAuthorizationMatrix`, `TestStateFileThatOthersCanRead`, `TestTokenFollowsItsOperator`, `TestAuditTokenOfALockedOutOperatorDoesNotEnrol` |
| V2 | A vantage submits results for jobs it was not given, or alters the job | Result accepted only with the vantage's credential, its enrolled key's signature, and a predicate that repeats job id, recipe, version, parameters and target exactly; one result per job; nothing in it that recipes do not record: the resolver is an address, and reasons are those of the recipe | Phase 3B: `TestAcceptRefusesWhatIsNotTheResultOfTheJob`, `TestQAValuesThatNoRecipeRecords`, `TestAJobAcceptsOneResult`, `TestClockAndIdentityOfVantagePoints`, `TestRevocationBeforeTheVerdict`; over HTTP: `TestForgedResultsOverHTTP`, `TestOnlyCredentialsOfVantagePointsAreAccepted`, `TestRevocation` |
| V3 | Replay of an old observation | Job ids are single-use and bound into the signed predicate; an observation that started before the entry that its run answers is refused | Phase 3B: `TestAJobAcceptsOneResult`, `TestAcceptRefusesWhatIsNotTheResultOfTheJob`, `TestLeasesExpireAndAreBounded`, `TestTimesOfClockDependentRecipes`, `TestForgedResultsOverHTTP`; replay of an enrolment: `TestEnrolmentIsRefused` |
| V4 | A compromised vantage lies about an outcome | Quorum with `2M > N`; M never lowered; `not_exposed` needs zero dissent; evidence records each vantage and its operator class. A single compromised vantage cannot close a case when N ≥ 3. With N = 1 there is no protection, and evidence says so | Phase 3B: `TestVerdictsFollowTheQuorum`, `TestThreeAgentsRunEveryRecipe`, `TestVantageProcesses`; phase 4C (closure): `TestTheClosureLoop`, `TestTheClosureLoopBetweenProcesses` (vantage points that disagree), `TestSoak` (wrong observations) |
| V5 | Knocking vantages offline to weaken quorum | Too few vantages gives `inconclusive`, never a lower threshold | Phase 3B: `TestSilentVantagePointsDoNotStallARun`, `TestWrongClockDoesNotHoldUpARun`, `TestDeadlineEndsARun`, `TestRevocationBeforeTheVerdict`, `TestReturnedLeases`; with processes that are killed, stopped and revoked: `TestVantageProcesses`; phase 4C (while a fix is verified): `TestTheClosureLoopBetweenProcesses`, `TestSoak` |
| V6 | A malicious server directs vantages at victims | Vantages apply netguard themselves and only run built-in recipes with validated parameters; they never execute server-supplied code; they sign only their own observations; the credential goes only to the configured server, over TLS. The server can still choose which public hosts are checked with these recipes | `TestAgentDoesNotTrustTheServer`, `TestRemoteAnswers`, `TestThreeAgentsRunEveryRecipe` |

### Boundary 4 — outbound network

| # | Threat | Control | Test |
|---|---|---|---|
| N1 | SSRF into the hosting network or cloud metadata, via literal, DNS, IPv4-mapped IPv6, NAT64/6to4/Teredo, alternate encodings, rebinding or redirects | netguard: resolve, normalise, check against an explicit non-global prefix table, dial the validated literal; no automatic redirects; all HTTP clients built in netguard with no proxy; build-failing lint | `TestDenyTableRefusesFirstMiddleAndLastAddress`, `TestEveryRegistryPrefixIsDenied`, `TestDenyTableMatchesTheSpecification`, `TestAddressesThatNoRegistryLists`, `TestMappedAddressesAreJudgedAsIPv4`, `TestInvalidAddressesAreRefused`, `TestResolveHostForms`, `TestResolveSeparatesAllowedFromDenied`, `TestDialTCPValidatesAgain`, `TestRebinding`, `TestHTTPClientReturnsRedirects`, `TestHTTPClientIsPinned`, `TestProxyEnvironmentIsIgnored`, `TestEveryClientHasTheRequiredSettings`, `TestSourceWalk`, `TestSourceWalkFindsForbiddenCalls`, `TestSourceWalkRules`; phase 4C (the lab of `quittance dev`, which permits loopback, is not in production binaries and is marked): `TestGuardReachesThisMachineOnly`, `TestModuleBoundaries` |
| N2 | Probing hosts the organisation does not own | Jobs only for hostnames under a DNS-proven domain, re-checked at lease time, and only within 48 hours after a check has seen the record, which no policy can change; recipes never contact a host other than the target; redirects recorded, not followed | Phase 3A (only the target is contacted, redirects are recorded): `TestHTTPRedirectFacts`, `TestRecipeDoesNotFollowARebindingName`, `TestHTTPClientIsPinned`. Phase 3B (jobs only under a proven domain, re-check at lease time): `TestOnlyProvenHostsAreChecked`, `TestHostsAreCheckedOnlyWhileTheRecordIsSeen`, `TestAuditALostDomainCannotBeKeptWithThePolicy`, `TestTargetIsAuthorisedAgainAtTheLease`, `TestAgentDoesNotTrustTheServer`; phase 4C (no check of a case without a proof, over months): `TestTheClosureLoopBetweenProcesses`, `TestSoak` |
| N3 | Ownership proof obtained without real control | DNS-TXT at a fixed label with an organisation-bound random value; installation vantages only; quorum; 90-day cap; daily re-verification, which neither the quotas nor the spacing of the organisation can hold up; failure after consecutive misses | Phase 3B: `TestADomainIsProven`, `TestVantageProcesses`, `TestLifeOfAProof`, `TestExpiry`, `TestDailyRenewal`, `TestDueChecksUnderAQuota`, `TestQAProofFailsInTimeWithTheLongestSpacing`, `TestValidityFollowsThePolicy`, `TestTwoOrganisationsClaimOneDomain`, `TestRemovingADomain` |
| N4 | Platform used to flood a target | Per-organisation quotas, per-hostname spacing, a fixed number of domains, no endless checks of domains that are never proven, non-intrusive recipes, bounded retries | Phase 3B: `TestNumberOfDomainsIsLimited`, `TestDomainThatIsNeverProven`, `TestLimitsOfRuns`, `TestLimitsHoldUnderConcurrency`, `TestLeasesExpireAndAreBounded`, `TestReturnedLeases`, `TestCheckingNow`; phase 4C: `TestRunsWaitForVantagePointsAndQuotas` |
| N5 | Target returns huge, slow or hostile responses | Timeouts, response and decompressed-size caps, no parsing beyond what the recipe needs | `TestResponseSizeLimits`, `TestResponseTimeouts`, `TestHTTPBodyLimit`, `TestHTTPConnectionOutcomes`, `TestSlowLorisServers`, `TestExpensiveRegexRespectsTheJobTimeout`, `TestExpensiveRegexOnSixteenAddressesRespectsTheJobTimeout`, `TestErrorsAndLogsDoNotQuoteTheResponse` |
| N6 | The platform becomes a store of the customer's leaked secrets | Observations hold bounded facts and a body digest only; response bodies never stored; ingestion allow-lists fields; canary test across observation, ledger, pack, logs and webhook payload | Phase 3A and 5A (results of the recipes and their logs): `TestSecretHygiene`, `TestErrorsAndLogsDoNotQuoteTheResponse`, `TestCertificateSecretHygiene`, `TestDanglingSecretHygiene`; phase 4A (what is kept from a finding, and logs): `TestCanaryDoesNotSurvive`, `TestPathParametersAreRemoved`, `TestDeceptiveTargets`; phase 3B (observation, database, log): `TestSecretsOfTheTargetAreNotKept`, `TestAcceptRefusesWhatIsNotTheResultOfTheJob`, `TestThreeAgentsRunEveryRecipe`, `TestVantageProcesses` (also ledger and API answers); phase 4C (database, ledger, pack, answers and log): `TestCanaryThroughTheClosureLoop`; planned: phase 6 (webhook payload) |
| N7 | Webhook connector abused to reach internal services or leak data | Same dialer; operator-set allow-list for private receivers; HTTPS only; HMAC with a per-connector secret; no redirects; payload carries identifiers, not evidence bodies | planned: phase 6 |

### Boundary 5 — evidence recipient

| # | Threat | Control | Test |
|---|---|---|---|
| E1 | A wholly fabricated pack verifies | Verifier requires the ledger-key fingerprint from a trusted channel; all other keys derived from signed key events. `quittance key` and the API show only keys that follow from the signed key events, whatever the table of keys says | `TestForeignKey`, `TestVerifyWithoutTrustedKey`, `TestSelfConsistentCheckStillFindsForgedEntries`, `TestCommand`; with a ledger from the database and the fingerprint from `quittance key`: `TestLedgerFromTheAPIVerifiesOffline`; what is shown: `TestAuditForeignLedgerKeyIsNotShownAsCurrent`, `TestKeysMustFollowFromTheLedger`, `TestRotationWithoutBothSignaturesIsRefused` |
| E2 | Entries dropped, reordered or spliced with hashes recomputed | Chain position inside each signed statement | `TestStructuralMutations`, `TestEveryEntryAndObservationIsNeeded`, `TestFlippedBytesInEveryEnvelope`; the server signs the position under the lock and keeps the exact bytes: `TestAppendDecidesPositionAndKeys`, `TestEnvelopeBytesSurviveTheRoundTrip` |
| E3 | Tail truncated to hide a regression | Signed head checkpoint in every pack; optional earlier external checkpoint, which every member can get from the API. The server gives out only checkpoints that the ledger key has signed | `TestStructuralMutations`, `TestEveryFlippedByteOfTheLastEntryAndTheCheckpoint`, `TestEarlierCheckpoint`, `TestCheckpoints`, `TestCheckpointIsGivenOutAgainForAMinute`, `TestQAUnsignedCheckpointIsNotHandedOut`, `TestForgedCheckpointsAreSkipped`, `TestLedgerFromTheAPIVerifiesOffline` |
| E4 | A conclusion not supported by its evidence (closure citing exposed observations, one vantage counted twice, wrong target), or old observations reused as new evidence | Verifier recomputes verdicts and closures with the same pure rule functions the server uses. Reuse: runs and observations are identified by what the vantage signed (`runId`, `jobId`), each is used once in a ledger, and every observation starts no earlier than the entry it answers | Phase 2: `TestUnsupportedConclusions`, `TestOwnershipMutations`, `TestEvaluateClosure`; reuse: `TestRewrappedRunCountsOnce`, `TestRunConcludedByTwoEntries`, `TestObservationsMustFollowTheEventTheyAreAbout`, `TestClosureMustNotReuseObservationsFromBeforeTheFixClaim`, `TestAuditRecheckNeedsItsOwnRun`, `TestAuditOwnershipRenewalNeedsItsOwnRun`; phase 4C (on the server): `TestTheClosureLoop`, `TestALateVerdictIsIgnored`, `TestCasesAndEntriesAreWrittenTogether`; over random months, with an audit that shares no code with the rules: `TestSoak` |
| E5 | Policy lowered to close cases and then restored | Effective policy recorded in each verdict and closure; policy changes are ledger entries, by an admin in a session | Phase 2 (changes): `TestChangingThePolicy`, `TestPoliciesThatAreRefused`, `TestQuorumRule`, `TestNothingHappensWithoutItsAuditEvent`; phase 3B (verdicts): `TestRunFromCreationToVerdict`, `TestVantageProcesses` (the quorum is changed between runs); phase 4C (closures): `TestAnAttemptStalls` (a change does not touch an attempt), `TestSoak` (policies change at random) |
| E6 | A vantage key used to forge ledger entries, or a retired key used later | Role separation; key validity by `seq` range; a checkpoint after a rotation is signed by the incoming key; the private part of a retired key is erased (accepted risk 15) | `TestKeyMutations`, `TestCheckpointAtARotationIsSignedByTheIncomingKey`, `TestReturningVantagePointWithANewKey`, `TestRotationErasesTheOutgoingKey`, `TestRotationThatFailsInTheMiddle`, `TestRotatingTheLedgerKey` |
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
4. **An admin can defeat four-eyes** by creating a second user. This is visible in the append-only audit log, which
   the server's database role cannot change. It is not on the signed ledger, so an operator who controls the
   database can hide it, and an evidence pack does not show it.
5. **Self-operated vantage points are not independent** of the audited organisation.
6. **Rate limits are per process.**
7. **Availability:** no protection against a flood from the internet beyond body limits and rate limits;
   a reverse proxy is expected in production.
8. **Anonymous clients can read build information.** `GET /api/v1/meta` returns the version, the Go version and,
   if the build recorded them, the commit, its time and whether the source was modified. This helps an attacker
   match an installation to known vulnerabilities. Phase 1 decided again and kept it (ADR 0004): the version alone
   identifies the release, and with it the source and the Go version.
9. **Someone can keep an account from signing in** by using up its rate limit with wrong passwords (ten attempts,
   then one every 30 seconds). Sessions that exist continue to work.
10. **An admin can learn whether an email address has an account** in the installation by trying to create one, but not in
    which organisations. An operator also learns who created it, when and in which organisation.
11. **Disabling a member does not end their sessions in other organisations.** Those sessions get nothing from the
    organisation in which the admin acted, but if the account itself is no longer trusted, somebody else may still use
    them. A password reset or locking the person out of the installation (`docs/deployment/database.md`) ends them all.
12. **An API key outlives the membership of its creator** until an admin revokes it.
13. **An admin can take the address of someone who has no account yet** by creating one for it. The operator sees who
    did it, and can free the address in the database.
14. **The confirmation of an account relies on the operator's judgement.** An operator who confirms without asking the
    person gives the role to whoever controls the account.
15. **A retired ledger key survives outside the table**, encrypted under the master key: in old row versions until PostgreSQL
    vacuums them, in write-ahead logs and in backups. Whoever has one of these and the master key can make another ledger that
    branches off before the rotation and verifies with the fingerprint of that key or an earlier one. It does not verify with
    the fingerprint of the new key, or against a checkpoint made after the branch.
16. **Whoever can write to the database can stop a ledger** by retiring its key, with or without a key of their own in its
    place, or by appending a key event that nobody valid signed. The trigger demands an entry, which does not verify, so this
    is visible: `quittance key`, the list of keys and the next start fail. As the server refuses to start with a damaged
    ledger, this stops the whole installation, and only a backup brings the ledger back.
17. **Whoever can write to the database can add vantage points of their own**, by storing the hash of a token that they know or a row with their key, and enough of them decide a
    quorum. The server records them on every ledger, as it does for any other, so this is visible there and in the list, but nothing prevents it.
18. **The key of the vantage point inside the server is as safe as the master key.** Whoever has both the master key and the database can sign its observations, and the ledger
    entries as well (risk 1).
19. **Stored packs grow without an end.** Nobody can remove them through the application. The quota limits an organisation to
    512 MiB a day and one pack more, so an unattended or stolen API key of an approver fills a disk slowly and not at once. While
    the quota is used up, nobody in that organisation can make a pack. The operator has to watch the disk; the runbook has the
    statements that find and remove old packs.
20. **Many organisations that make the largest packs at the same time delay each other.** A request that has waited for two minutes
    is refused with `packs_busy`.
21. **A ledger with more than about a million entries has no pack any more.** Findings that tell nothing new cannot fill it quickly, and what people and keys do
    to cases is limited to 10,000 times in 24 hours (100 days). Two keys that never stop can use that up, and then keep others in their organisation from changing cases until the keys are revoked. Verdicts of runs count too: at the default quota of 600 runs an hour, used without a break, that takes about 70 days, and by
    calculation about three weeks if somebody with an analyst's rights reopens cases on purpose. The runbook says how to see how far a ledger is.
22. **An unused enrolment token cannot be withdrawn through the API.** For up to an hour a token that has leaked enrols one vantage point, unless its operator is locked out. The enrolment is on every ledger and in the
    list, and the vantage point can be revoked. The runbook has a statement for the database that withdraws the token.
23. **Whoever may add and remove domains can make the ledger grow** by doing so again and again. An API key can only add, up to 1,000 domains; removing needs a session of an admin.
    The same holds for changing the policy and for new signing keys, which have no limit of their own and need a session of an admin.

## 6. Out of scope

Physical security, host hardening, the security of PostgreSQL itself, supply-chain attacks on the Go and
npm ecosystems beyond pinned dependencies and vulnerability scanning, and denial of service at the network layer.
