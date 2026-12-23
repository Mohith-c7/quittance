# ADR 0002 — Outcome of the independent design review

- Status: Accepted
- Date: 2026-12-24
- Deciders: CTO, Principal Architect
- Input: three independent reviewers (security architecture; evidence design checked against the in-toto
  and DSSE specifications; buildability and scope). All three returned "approve with changes".
  54 findings: 5 P0, 20 P1, 24 P2, 5 P3. Full text: `0002-design-review-findings.json`.

## What changed in the design

| Theme | Problem found | Decision |
|---|---|---|
| Verifier trust (P0, found by all three) | The pack carried its own keys, so a fabricated pack would verify | The verifier requires a ledger-key fingerprint obtained out of band; keys are derived from signed key events on the ledger; role separation enforced; without a trusted key the result is "self-consistent only" with a distinct exit code |
| Chain integrity (P0) | `seq` and `prev_hash` were outside the signature; entries could be dropped and hashes recomputed | Chain position is inside every signed ledger statement; `entry_hash` is domain-separated, bound to the organisation, and computed over the envelope digest |
| Completeness (P1) | Nothing signed the head of the ledger; tails could be truncated | Signed `ledger-checkpoint` statements, embedded in every pack and downloadable at any time |
| Conclusions vs evidence (P1/P2) | The verifier checked cryptography, not that observations support the verdict | Quorum, closure and transition rules are pure functions shared with the verifier, which recomputes every verdict and closure; effective policy is recorded in entries; policy changes are ledger entries |
| Secrets in evidence (P0) | Observations would have stored response bodies (for example a leaked `.env`) in signed, undeletable, exported records | Observations carry bounded structured facts only; response bodies are never stored anywhere; ingestion keeps an allow-list of fields; a canary test proves it end to end |
| Envelope bytes (P1) | Hashes were defined over bytes that a JSON pack or `jsonb` column would not preserve | Exact signer-emitted bytes are stored as `bytea` and exported base64-encoded; never re-serialised |
| Row-level security (P1) | The server would have connected as the table owner, which bypasses RLS; tests would have passed anyway | Separate owner and runtime roles; FORCE RLS; transaction-local organisation setting; defined system paths; the server refuses to start with a privileged role; tests run as the runtime role and probe the database layer directly |
| Append-only (P2) | Row triggers do not stop TRUNCATE or the owner | Runtime role has INSERT and SELECT only on append-only tables; truncate trigger; gapless `seq` constraint |
| Ownership proof (P1) | An HTTP-file proof on one site would have authorised checks on every subdomain; tenant-enrolled vantages could fake a proof | v1 ships DNS-TXT proof only; ownership runs use installation vantages only; vantage points are operator-enrolled, not tenant-enrolled; proofs capped at 90 days, re-verified daily and at lease time |
| Quorum (P1) | M could silently fall to 1 of 1; ties gave two verdicts; a dissenting vantage did not block closure | `2M > N`; M is never lowered; `not_exposed` requires zero exposed observations; any exposed observation resets the closure streak |
| Outcome semantics (P1) | "Network errors are inconclusive" made a firewalled port impossible to close, or made an outage look like a fix | Closed per-recipe outcome tables; definitive negatives are `not_exposed`; a timeout counts only with a successful control step and is labelled `filtered` |
| State machine (P1/P2) | No exit from `verifying`; no path for inconclusive reproduction, failed actions, or recurrence after attestation | Transitions added (`verification_stalled`, action failure, recurrence); `reproduce_status`; stale verdicts ignored |
| Approvals (P1) | Four-eyes was bypassable with an API key; approvals were not bound to what executes | Approval, risk acceptance and attestation are session-only; keys record their creator; actions are immutable with an intent digest, approval expiry and single-shot execution |
| SSRF (P2) | Category list incomplete; proxy environment and default HTTP clients could bypass the dialer; one global bypass flag | Explicit prefix table from the IANA special-purpose registries; all HTTP clients built in `netguard`; build-failing lint test; injected allow-list for tests; separate connector allow-list |
| Unauthenticated surface (P2) | First-run setup open to whoever arrives first; client IP spoofable behind proxies | Setup token; trusted-proxy list; session and CSRF details specified |
| Master key (P2) | No key id or associated data on ciphertexts | Versioned ciphertext format with key id and row-bound associated data |
| Delivery (P1) | Horizontal phases; stopping early would leave no working loop | Walking skeleton with a cut line after phase 4; threat model moved to phase 0; specs are entry conditions for their phases |
| Build environment (P2/P3) | Line endings would break signed fixtures; a fresh clone would not build; no DNS resolver discovery on Windows; router and validator traps | `.gitattributes`; committed web placeholder; explicit `QUITTANCE_DNS_RESOLVERS`; injected clock; documented router rules; OpenAPI 3.0.3 fallback |
| Module boundaries (P2) | Tables without a single owner; no import direction | `checks` and `policy` packages; stated import order with a test |
| Honesty of claims (P2) | "Anyone can verify offline", "replayable", "deterministic" overstated what is delivered | Reworded in ADR 0001, requirements and README; limits listed in ARCHITECTURE §11 |
| Predicate namespace (P2) | URIs under a domain nobody controls | Namespace moved under the project's GitHub repository URL |

## Declined or deferred, with reasons

| Suggestion | Decision | Reason |
|---|---|---|
| Separate encrypted, deletable store for raw transcripts | Declined | v1 stores no raw responses at all; simpler and safer than a second store with its own retention and access rules |
| HTTP-file ownership proof limited to the exact hostname | Deferred | DNS-TXT covers the use case; one method keeps the proof model simple |
| Dispute workflow with review-by dates | Deferred | A reproduced exposure on an owned asset is handled by risk acceptance; an unverifiable false claim by closure attestation |
| `dns.email_auth` recipe | Deferred | It reports a policy judgement, not an observed exposure, and cannot define a clean closure |
| Re-checking risk-accepted cases while accepted | Deferred | On expiry the case returns to `new` and is reproduced again; continuous watch is backlog |
| Selective-disclosure packs (withheld entries by digest) | Deferred | The new `entry_hash` construction makes it possible later without a format break; v1 packs are contiguous and say so |
| Master-key rotation command | Deferred | The ciphertext format carries a key id so rotation can be added without migration |
| Per-user signatures for statements and approvals | Declined for v1 | Needs client-side key management; the limit (server-attested statements) is stated plainly |
| External anchoring of the ledger | Deferred | Checkpoints that can be handed to a third party bound the risk; the limit is stated |
| DNS-provider (Cloudflare) connector, dry-run, manual connector | Deferred | Cannot be verified against the live service from the build environment; the webhook connector proves the approval and execution model |
| Per-vantage egress IP in every verdict entry | Deferred | Operator class and vantage id are recorded; egress IP discovery needs an external service |

## Consequence

The product claim is narrower and truer than before the review: evidence is verifiable offline **by anyone
who holds the organisation's key fingerprint from a trusted channel**, and it proves what vantage points
attested and that the recorded rules were followed — not that history could never have been rewritten by
the key holder.
