# Evidence specification — Exposure Closure Record, version 0.1

Status: binding for implementation (entry condition for Phase 2). Changes require an ADR.
This document specifies the statements Quittance signs, how they are chained, how they are exported, and
exactly what the offline verifier checks. It builds on two external specifications, which take precedence
where this document is silent:

- in-toto Attestation Framework, Statement v1 (`https://github.com/in-toto/attestation`, `spec/v1`)
- DSSE, Dead Simple Signing Envelope v1 (`https://github.com/secure-systems-lab/dsse`)

The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

## 1. Conventions

- **Bytes to text:** hashes and key fingerprints are lowercase hexadecimal. Binary fields inside JSON are
  base64 (standard alphabet, with padding) when emitted; verifiers MUST also accept the URL-safe alphabet.
- **Hash:** SHA-256 everywhere.
- **Signatures:** Ed25519 (RFC 8032), 32-byte public keys, 64-byte signatures.
- **Key fingerprint:** hex SHA-256 of the 32-byte raw public key. Shown to people as `ed25519:<hex>`.
- **Time:** RFC 3339 in UTC with a `Z` suffix. All times are asserted by the signer (see §9).
- **Identifiers:** UUIDs in canonical lowercase text form.
- **Names:** a hostname or domain is written in A-label (Punycode) form, ASCII lowercase, with no trailing dot.
- **JSON:** UTF-8. Signers SHOULD emit compact single-line JSON. Verifiers MUST ignore unknown members
  of envelopes and Statements. Unknown members inside a predicate defined here are ignored unless the
  predicate section says otherwise; unknown values of an enumerated member are a verification failure.
- **Predicate type URIs** are identifiers and need not resolve:
  `https://github.com/Mohith-c7/quittance/attestation/<name>/v0.1`.

## 2. Envelope

Every signed object is a DSSE envelope:

```json
{"payloadType":"application/vnd.in-toto+json","payload":"<base64 of the Statement bytes>","signatures":[{"keyid":"<fingerprint>","sig":"<base64 signature>"}]}
```

- The signature is over `PAE(payloadType, payload_bytes)` where
  `PAE(t, b) = "DSSEv1" SP LEN(t) SP t SP LEN(b) SP b`, `SP` is one space (0x20), and `LEN` is the byte
  length in ASCII decimal with no leading zeros.
- `keyid` is a hint for selecting a key. It MUST NOT be used for any trust decision. A verifier tries the
  keys that hold the required role (§6) and accepts the envelope when the required signatures verify.
- **Envelope bytes** are the exact bytes the signer emitted. They are stored and exported unchanged and
  are never parsed and re-serialised. **Envelope digest** = SHA-256 of the envelope bytes.

## 3. Statement

```json
{"_type":"https://in-toto.io/Statement/v1","subject":[{"name":"<name>","digest":{"sha256":"<hex>"}}],"predicateType":"<uri>","predicate":{}}
```

Exactly one subject. Unless a predicate says otherwise, `digest.sha256` is the SHA-256 of the UTF-8 bytes
of `name`. It identifies the name; it is not a hash of any content served by that name.

| Predicate | Subject name | Signed by |
|---|---|---|
| `observation` | target hostname | the vantage that made it |
| `ownership-proof` | the domain | ledger key |
| `case-event` | the case's hostname | ledger key |
| `action-event` | the case's hostname | ledger key |
| `key-event` | `org:<orgId>` | ledger key (rotation: outgoing and incoming keys) |
| `policy-event` | `org:<orgId>` | ledger key |
| `ledger-checkpoint` | `ledger:<orgId>`; digest is the head entry hash (§5) | ledger key |

## 4. Predicates

### 4.1 `observation` (not a ledger entry; referenced from ledger entries by envelope digest)

```json
{
  "orgId": "…", "runId": "…", "jobId": "…", "vantageId": "…",
  "recipe": {"id": "tcp.port_open", "version": 1},
  "params": {"port": 5432},
  "target": "db.example.com",
  "startedAt": "…", "finishedAt": "…",
  "outcome": "exposed | not_exposed | inconclusive",
  "outcomeReason": "<code from the recipe's outcome table>",
  "control": {"resolver": "1.1.1.1:53", "resolved": true},
  "facts": {},
  "netguard": "enforced | relaxed",
  "agentVersion": "…"
}
```

- `recipe`, `params` and `target` MUST equal those of the leased job. The server rejects any difference.
- `facts` holds only the bounded, structured members listed for that recipe in `recipes.md`: for example
  resolved addresses, status code, allow-listed response headers, body length, body SHA-256, matched rule
  id, certificate fingerprint and validity dates. It MUST NOT contain response bodies, excerpts of bodies,
  cookies, authorisation headers or URL query strings.
- `netguard: relaxed` marks an observation made with address-range checks loosened for development.

### 4.2 Members common to every ledger entry

```json
"ledger": {"orgId": "…", "seq": 42, "prevEntryHash": "<hex>"},
"recordedAt": "…",
"actor": {"type": "system | user | api_key | vantage", "id": "…", "authMethod": "session | api_key | none"}
```

`ledger` is built while holding the organisation's append lock and is covered by the signature, so chain
position cannot be changed without the ledger key. Statements attributed to a person are attested by the
server: `actor` names the authenticated user; the user signs nothing.

**Verdict block** (used by ownership-proof and case-event):

```json
{"runId":"…","purpose":"ownership | reproduce | verify_fix | regression",
 "policy":{"m":2,"n":3},"eligibleVantages":3,
 "observations":[{"envelopeDigest":"<hex>","vantageId":"…","operatorClass":"built_in | operator","outcome":"…"}],
 "verdict":"exposed | not_exposed | inconclusive","reason":"<quorum reason, §7.1>"}
```

### 4.3 `key-event`

```json
{"event":"genesis | ledger_key_rotated | vantage_enrolled | vantage_revoked",
 "key":{"fingerprint":"<hex>","publicKey":"<base64>","role":"ledger | vantage","vantageId":"…","operatorClass":"…"}}
```

- `genesis` MUST be the entry with `seq` 1 and is signed by the key it names (role `ledger`).
- `ledger_key_rotated` names the incoming key and MUST carry two signatures: the outgoing ledger key and
  the incoming key. The incoming key is the active ledger key from the next `seq`.
- `vantage_enrolled` makes a vantage key valid for observations referenced by entries with a higher `seq`,
  until a `vantage_revoked` for the same key.
- Key validity is defined by `seq`, never by time.

### 4.4 `policy-event`

`{"event":"policy_set","policy":{"quorumM":…,"quorumN":…,"closureK":…,"closureMinIntervalSeconds":…,"verificationWindowSeconds":…,"recheckIntervalSeconds":…,"proofValiditySeconds":…,"fourEyes":…,"slaDays":{"critical":…,"high":…,"medium":…,"low":…}}}`

A policy is valid only if `1 <= quorumM <= quorumN` and (`quorumN = 1` or `2*quorumM > quorumN`),
`closureK >= 1`, and `proofValiditySeconds <= 7776000` (90 days). The first policy-event follows genesis.

### 4.5 `ownership-proof`

`{"event":"issued | verified | failed | renewed | expired | suspended","domain":"…","method":"dns_txt","challengeDigest":"<hex>","verdict":{…},"validUntil":"…"}`

`verdict` is present for `verified`, `failed` and `renewed`. All its observations MUST use recipe
`ownership.dns_txt` and come from vantages of operator class `built_in` or `operator`.

### 4.6 `case-event`

Common members: `caseId`, `fingerprint`, `event`, and where the state changes, `from` and `to`.

| `event` | Additional members | Rule the verifier checks |
|---|---|---|
| `created` | `source`, `recipe` and `params` if mapped, `severity`, `to` (`new` or `unverifiable`) | first event of a case |
| `finding_added` | `source` | none |
| `reproduction_verdict` | `verdict`, `from`, `to` | verdict recomputes (§7.1); `to` follows §7.3 |
| `state_changed` | `from`, `to`, `reason` | legal transition (§7.3) |
| `fix_claimed` | `from`, `to` = `verifying`, `policySnapshot` {m, n, k, minIntervalSeconds, windowSeconds} | legal transition |
| `verification_run` | `verdict`, `cleanStreak` | verdict recomputes; streak follows §7.2 |
| `closed_verified` | `closure` (below), `nextRecheckDueAt` | closure rule (§7.2) |
| `recheck_clean` | `verdict`, `nextRecheckDueAt` | verdict recomputes and is `not_exposed` |
| `regression` | `verdict`, `to` = `confirmed` | verdict recomputes and is `exposed` |
| `risk_accepted` | `justification`, `expiresAt`, `to` | actor is a user with a session |
| `risk_acceptance_ended` | `reason` (`expired` or `revoked`), `to` = `new` | legal transition |
| `closure_attested` | `justification`, `to` = `closed_attested` | actor is a user with a session; `from` is `unverifiable` |
| `recurrence` | `to` = `unverifiable` | `from` is `closed_attested` |
| `owner_assigned` | `teamId` or null | none |
| `watch_suspended`, `watch_resumed` | `reason` | none |

**Closure block:**

```json
{"policy":{"m":2,"n":3,"k":3,"minIntervalSeconds":3600},
 "reproducedBy":{"seq":17},
 "runs":[{"seq":31},{"seq":33},{"seq":36}],
 "firstCleanAt":"…","lastCleanAt":"…"}
```

`reproducedBy.seq` is the `reproduction_verdict` (or `regression`) entry that most recently put the case
in `confirmed`. `runs` are the `verification_run` entries counted toward closure.

`justification` is free text supplied by a person, limited to 2,000 characters.

### 4.7 `action-event`

`{"actionId":"…","caseId":"…","event":"proposed | approved | rejected | expired | voided | executing | succeeded | failed","intentDigest":"<hex>","connector":{"id":"…","type":"…","configVersion":…},"approvalExpiresAt":"…","resultCode":"…"}`

`intentDigest` is fixed at `proposed` and MUST be identical in every later event of the same action.
`approved` MUST have a user actor with a session. No connector configuration or secret appears here.

### 4.8 `ledger-checkpoint` (not a ledger entry)

Subject `ledger:<orgId>` with `digest.sha256` = the head entry hash. Predicate `{"orgId":"…","seq":<head seq>,"issuedAt":"…"}`.
Signed by the ledger key active at the head.

## 5. Ledger chain

For each organisation, entries are numbered `seq` = 1, 2, 3, … with no gaps.

```
entry_hash(seq) = SHA-256( "quittance-ledger-entry-v1" || 0x00
                           || org_id            (16 raw bytes of the UUID)
                           || seq               (8 bytes, unsigned, big-endian)
                           || prev_hash         (32 bytes; 32 zero bytes when seq = 1)
                           || SHA-256(envelope_bytes) )          (32 bytes)
```

The statement inside entry `seq` MUST carry `ledger.orgId`, `ledger.seq = seq` and
`ledger.prevEntryHash = hex(prev_hash)`. Because the hash covers the envelope digest rather than the
envelope, the whole chain can be recomputed from a list of envelope digests.

## 6. Keys, roles and trust

- **Ledger lineage:** the genesis key, then each key introduced by a `ledger_key_rotated` entry. The key
  active at `seq` s is the last one introduced at a `seq` lower than s (genesis counts as introduced at 0,
  so it signs entry 1).
- **Roles:** ledger entries and checkpoints MUST be signed by the ledger key active at their `seq`
  (the checkpoint: at the head). Observations MUST be signed by a vantage key that is enrolled and not
  revoked at the `seq` of every entry that references them. A key of one role is never accepted for the other.
- **Trust anchor:** the verifier is given one ledger-key fingerprint obtained out of band. It MUST be a
  member of the lineage. Trust extends forward from it through rotations (each signed by the outgoing key)
  and backward through the hash chain (every entry signed by a lineage key commits to all earlier entries).
- Any key list present in a pack outside signed key events is a lookup aid only and is never trusted.

## 7. Rules (implemented once, as pure functions, and used by both server and verifier)

### 7.1 Quorum verdict

Inputs: policy `m`, `n`; the observations of one run, at most one per vantage, at most `n`.
Let `e` = observations with outcome `exposed`, `c` = with `not_exposed`.

1. If the number of distinct eligible vantages is below `m`: `inconclusive`, reason `insufficient_vantages`.
2. Else if `e >= m`: `exposed`, reason `quorum`.
3. Else if `c >= m` and `e = 0`: `not_exposed`, reason `quorum`.
4. Else if `e > 0`: `inconclusive`, reason `split`.
5. Else: `inconclusive`, reason `insufficient_results`.

`m` is never reduced. Two observations from the same vantage in one run are a verification failure.

### 7.2 Closure

A case may become `closed_verified` only when, under the `policySnapshot` recorded at `fix_claimed`:

1. there are at least `k` `verification_run` entries after that `fix_claimed`, each with verdict `not_exposed`;
2. no run after that `fix_claimed` contains an `exposed` observation at or after the first counted run
   (any exposed observation resets the streak; counted runs are those after the last reset);
3. the counted runs reference pairwise disjoint observations;
4. every observation in the counted runs has the recipe id, version, parameters and target of the
   observations in `reproducedBy`;
5. `lastCleanAt - firstCleanAt >= minIntervalSeconds` (times of the last and first counted runs);
6. `policy` in the closure block equals the `policySnapshot`.

Inconclusive runs neither count nor reset. `cleanStreak` in each `verification_run` is the streak after that run.

### 7.3 Legal transitions

Exactly the table in `ARCHITECTURE.md` §4. A `reproduction_verdict` moves `new` to `confirmed` on
`exposed`, to `not_reproduced` on `not_exposed`, and leaves it `new` on `inconclusive`.

## 8. Evidence pack, format `quittance-pack/v1`

One JSON document:

```json
{
  "format": "quittance-pack/v1",
  "orgId": "…",
  "range": {"fromSeq": 120, "toSeq": 310},
  "head": {"seq": 342},
  "chain": ["<hex envelope digest of seq 1>", "… one per entry up to head.seq …"],
  "entries": [{"seq": 1, "envelope": "<base64 envelope bytes>"}],
  "observations": ["<base64 envelope bytes>"],
  "checkpoint": "<base64 envelope bytes>",
  "info": {"generatedAt": "…", "generator": "…"}
}
```

- `chain` lists the envelope digest of every entry from 1 to `head.seq`.
- `entries` MUST contain every entry in `range`, plus every `key-event` and `policy-event` entry outside
  the range (so keys and policies can be derived), plus, for each case with a disclosed
  `closed_verified`, `verification_run`, `recheck_clean` or `regression` entry, the entries that those
  reference by `seq`. Entries are disclosed whole.
- `observations` MUST contain every observation referenced by a disclosed entry.
- `info` is informational and untrusted.
- A pack discloses every ledger entry of the organisation within its range.

## 9. Verifier

`quittance verify <pack> --trusted-key <fingerprint | file> [--checkpoint <file>] [--as-of <time>]`

The verifier uses no network and no database. It performs, in order, and stops at the first failure with
a message naming the entry and the rule:

1. Parse the pack; check the format string and that `chain` has exactly `head.seq` digests.
2. Recompute `entry_hash` for every `seq` from `chain` (§5).
3. For every disclosed entry: its envelope digest equals `chain[seq-1]`; the Statement parses; the signed
   `ledger` members equal the organisation id, the `seq` and the recomputed previous hash.
4. Build the ledger lineage and the vantage key table from the disclosed key events, checking the genesis
   and rotation signature rules (§4.3). If `--trusted-key` is absent, stop here after steps 5–6 with the
   result **SELF-CONSISTENT ONLY — signer not authenticated** and exit code 3. If present, it MUST be in the lineage.
5. Verify the signature of every disclosed entry with the ledger key active at its `seq`.
6. Verify the checkpoint: signed by the ledger key active at `head.seq`; its subject digest equals the
   recomputed head entry hash; its `seq` equals `head.seq`. With `--checkpoint`, also verify that earlier
   checkpoint's signature and that its digest equals the recomputed entry hash at its `seq`.
7. Verify every observation envelope against the vantage key table at the `seq` of each referencing
   entry, and that each referenced digest is present.
8. Recompute every verdict block (§7.1), every closure (§7.2) and every transition (§7.3); check the
   event-specific rules in §4. Check that `recordedAt` never decreases along the chain and that each
   observation's `finishedAt` is not later than the `recordedAt` of the entry that first references it.
9. Print a summary computed only from verified content: organisation, lineage and the trusted key's
   place in it, range verified, number of entries that exist after the range, cases and their final state
   within the range, closures with their policy and vantage operator classes, any observation marked
   `netguard: relaxed`, whether every observer was operated by the subject organisation, and — with
   `--as-of` — closures whose `nextRecheckDueAt` is earlier than that time with no later re-check in the pack.

Exit codes: 0 verified with a trusted key; 1 verification failed; 2 usage or input error;
3 self-consistent only.

## 10. What a successful verification does and does not establish

It establishes that the holder of the trusted ledger key lineage signed this chain, that nothing in the
disclosed range was altered, dropped, reordered or cut off before the checkpoint, that each observation
was signed by a vantage key enrolled at the time, and that every verdict, closure and transition follows
the recorded rules.

It does not establish that the ledger-key holder never rewrote history before sharing the checkpoint,
that any timestamp is true, that vantages reported honestly or were independent of the organisation, that
a named person really performed an attributed act, or that an exposure absent from the ledger did not exist.
