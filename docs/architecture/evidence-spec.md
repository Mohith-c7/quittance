# Evidence specification — Exposure Closure Record, version 0.1

Status: binding for implementation (entry condition for Phase 2). Changes require an ADR.
This document specifies the statements Quittance signs, how they are chained, how they are exported, and
exactly what the offline verifier checks. ADR 0005 records what the implementation settled. It builds on two
external specifications, which take precedence where this document is silent:

- in-toto Attestation Framework, Statement v1 (`https://github.com/in-toto/attestation`, `spec/v1`)
- DSSE, Dead Simple Signing Envelope v1 (`https://github.com/secure-systems-lab/dsse`)

The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

## 1. Conventions

- **Bytes to text:** hashes and key fingerprints are lowercase hexadecimal. Binary fields inside JSON are
  base64 (standard alphabet, with padding) when emitted; verifiers MUST also accept the URL-safe alphabet
  and missing padding.
- **Hash:** SHA-256 everywhere.
- **Signatures:** Ed25519 (RFC 8032), 32-byte public keys, 64-byte signatures.
- **Key fingerprint:** hex SHA-256 of the 32-byte raw public key. Shown to people as `ed25519:<hex>`.
- **Time:** RFC 3339 in UTC with a `Z` suffix. All times are asserted by the signer (see §9).
- **Identifiers:** UUIDs in canonical lowercase text form.
- **Names:** a hostname or domain is written in A-label (Punycode) form, ASCII lowercase, with no trailing dot.
- **JSON:** UTF-8. Signers SHOULD emit compact single-line JSON. Verifiers MUST ignore unknown members
  of envelopes and Statements. Unknown members inside a predicate defined here are ignored unless the
  predicate section says otherwise; unknown values of an enumerated member are a verification failure. So
  are a missing member that is not described as optional, a member name that occurs twice in one object, and
  invalid UTF-8. Member names are case-sensitive.
- **Limits:** an envelope has at most 1 MiB and 16 signatures; a pack at most 256 MiB, 1,048,576 ledger
  entries and 1,048,576 observations; JSON at most 32 levels, 1,024 members in an object and (outside the
  lists of a pack) 4,096 elements in an array. A document over a limit is rejected.
- **Verification time** is not limited by the format. About 3 to 5 seconds were measured for a valid pack of 5,000
  entries and 8,568 observations (27 MiB) on a busy laptop (ADR 0005, section 7). In all shapes of pack that were
  measured, hostile ones included, the time grew no faster than the size. By that measure a pack near the size limit,
  which was not measured, takes most of a minute, and several minutes if its maker adds useless signatures, up to 16
  for each envelope. Many entries can refer to one large observation, and reuse is found only in step 8 (§9). A
  verifier therefore SHOULD work out what it needs from the parameters of an observation or a case once, not for
  every entry, and SHOULD limit the search for the signer of an envelope whose signature is not by the required key.
  Whoever verifies packs from strangers, or as a service, SHOULD set a time limit of their own.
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
- `payloadType` MUST be exactly `application/vnd.in-toto+json`.
- `keyid` is an optional hint for selecting a key; an unset `keyid` means the same as an empty one. It
  MUST NOT be used for any trust decision. A verifier tries the keys that hold the required
  role (§6) and accepts the envelope when the required signatures verify. Where two signatures are required
  they MUST be by two different keys. Signatures that do not verify under a candidate key are skipped.
- A verifier decodes an envelope once and parses exactly the payload bytes whose signature it checks.
- **Envelope bytes** are the exact bytes the signer emitted. They are stored and exported unchanged and
  are never parsed and re-serialised. **Envelope digest** = SHA-256 of the envelope bytes.
- The bytes around the payload (whitespace, `keyid`, unknown members, base64 form, further signatures) are not
  signed. Anybody can change them and get another digest with a valid signature. An envelope digest therefore
  locates an envelope but MUST NOT be used to tell whether two observations are different (§4.2).

## 3. Statement

```json
{"_type":"https://in-toto.io/Statement/v1","subject":[{"name":"<name>","digest":{"sha256":"<hex>"}}],"predicateType":"<uri>","predicate":{}}
```

Exactly one subject. Unless a predicate says otherwise, `digest.sha256` is the SHA-256 of the UTF-8 bytes
of `name`. It identifies the name; it is not a hash of any content served by that name. In in-toto terms the
resource is the name itself, and those bytes are its content.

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
- `control` also has `endpointReachable` and `endpointFamilies` if the control endpoint was needed (`recipes.md`, §1.2).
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

- `policy` is M and N of the policy the run was made under. A shortage of vantage points does not change it;
  it shows in `eligibleVantages`. For `verification_run` it MUST equal the `policySnapshot`; elsewhere it MUST
  be the quorum of a policy-event with a lower `seq`.
- `purpose` MUST fit the entry: `ownership` in an ownership-proof, `reproduce` in `reproduction_verdict`,
  `verify_fix` in `verification_run`, `regression` in `recheck_clean` and `regression`.
- Every referenced observation MUST have the ledger's `orgId`, the block's `runId`, the stated vantage,
  operator class (as enrolled) and outcome, and the hostname or domain of the entry as its `target`. All
  observations of a block MUST have the same recipe, version and parameters.
- `eligibleVantages` MUST NOT exceed the number of vantage points that have an enrolled and not revoked key at
  the `seq` of the entry. The server MUST compute the number when it writes the entry, while it holds the append
  lock, from the vantage keys that are enrolled and not revoked at that point; not when it creates the run. A run
  whose vantage point was revoked in the meantime is concluded with that number, and without the observation of
  the revoked key (§6).
- **Single use.** A run is identified by its `runId` and an observation by its `jobId`; both are under the
  signature of the vantage point. A `runId` MUST occur in the verdict block of at most one ledger entry, and a
  `jobId` in at most one observation referenced from the ledger, once. The server enforces both.
- **Freshness.** Every observation MUST have a `startedAt` that is not earlier than the `recordedAt` of the entry
  the run has to follow:

  | Entry with the verdict | Observations start no earlier than |
  |---|---|
  | `reproduction_verdict` | the entry that last moved the case to `new` from another state (or created it) |
  | `verification_run` | the `fix_claimed` of the verification |
  | `recheck_clean`, `regression` | the `closed_verified`, or the latest `recheck_clean` after it |
  | `verified`, `failed`, `renewed` | the previous `issued`, `verified`, `failed` or `renewed` entry of the domain |

  There is no tolerance for clock skew, here or for `finishedAt` (§9 step 8). The server MUST NOT record a verdict
  with an observation that breaks either bound, and so has to refuse such a result when a vantage point posts it.
  It makes at most one re-check of a case, and one ownership run of a domain, at a time.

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
- `vantageId` and `operatorClass` are present for vantage keys only.
- A vantage point has at most one key that is enrolled and not revoked. To replace a key, revoke it first. An
  observation is thus checked against one key, and not against any number that the ledger-key holder enrols.
  An observation made with the old key that no entry refers to before the revocation can no longer be used (§6).
  ADR 0005, section 8, gives the reason and the cost.
- A key is introduced once. A key that was used in either role, revoked and retired keys included, MUST NOT be
  introduced again. A revocation MUST name a key that is enrolled and not yet revoked.

### 4.4 `policy-event`

`{"event":"policy_set","policy":{"quorumM":…,"quorumN":…,"closureK":…,"closureMinIntervalSeconds":…,"verificationWindowSeconds":…,"recheckIntervalSeconds":…,"proofValiditySeconds":…,"fourEyes":…,"slaDays":{"critical":…,"high":…,"medium":…,"low":…}}}`

A policy is valid only if `1 <= quorumM <= quorumN` and (`quorumN = 1` or `2*quorumM > quorumN`),
`closureK >= 1`, and `proofValiditySeconds <= 7776000` (90 days). The first policy-event
follows genesis and precedes every entry that depends on a policy.

### 4.5 `ownership-proof`

`{"event":"issued | verified | failed | renewed | expired | suspended","domain":"…","method":"dns_txt","challengeDigest":"<hex>","verdict":{…},"validUntil":"…"}`

`verdict` is present for `verified`, `failed` and `renewed`, and only for them. All its observations MUST use
recipe `ownership.dns_txt` and come from vantages of operator class `built_in` or `operator`. Their `target`
is the domain, their parameter `domain` equals `domain`, and `challengeDigest` is the SHA-256 of the UTF-8
bytes of their parameter `expected`. The verdict is `exposed` for `verified` and `renewed`, and is not for
`failed`. `validUntil` is required for `verified` and `renewed`, where it MUST be after `recordedAt` and at
most 90 days after it; otherwise it is optional.

### 4.6 `case-event`

Common members: `caseId`, `fingerprint`, `event`, and where the state changes, `from` and `to`. `created` has
no `from`. An event MUST NOT carry a member that this section defines only for other events. The hostname
(subject) and `fingerprint` of a case never change. `severity` is `critical`, `high`, `medium`, `low` or `info`.

| `event` | Additional members | Rule the verifier checks |
|---|---|---|
| `created` | `source`, `severity`, `to` (`new` or `unverifiable`); `recipe` and `params` if and only if `to` is `new` | first event of a case |
| `finding_added` | `source`; optionally `severity`, that of the finding | none |
| `reproduction_verdict` | `verdict`, `from`, `to` | verdict recomputes (§7.1); `to` follows §7.3 |
| `state_changed` | `from`, `to`, `reason` | legal transition (§7.3) |
| `fix_claimed` | `from`, `to` = `verifying`, `policySnapshot` {m, n, k, minIntervalSeconds, windowSeconds} | legal transition |
| `verification_run` | `verdict`, `cleanStreak` | the case is `verifying`; verdict recomputes; streak follows §7.2 |
| `closed_verified` | `closure` (below), `nextRecheckDueAt` | closure rule (§7.2) |
| `recheck_clean` | `verdict`, `nextRecheckDueAt` | the case is `closed_verified`; verdict recomputes and is `not_exposed` |
| `regression` | `verdict`, `to` = `confirmed` | verdict recomputes and is `exposed` |
| `risk_accepted` | `justification`, `expiresAt`, `to` | actor is a user with a session |
| `risk_acceptance_ended` | `reason` (`expired` or `revoked`), `to` = `new` | legal transition |
| `closure_attested` | `justification`, `to` = `closed_attested` | actor is a user with a session; `from` is `unverifiable`, or `new` under the condition below |
| `recurrence` | `to` = the `from` of the latest `closure_attested`, so `unverifiable` or `new` | `from` is `closed_attested`; `to` is that state |
| `owner_assigned` | `teamId` or null | none |
| `watch_suspended`, `watch_resumed` | `reason` | none |

- `policySnapshot` MUST equal the policy in force, which is the latest policy-event with a lower `seq`.
- After a `verification_run` with verdict `exposed`, the case MUST return to `confirmed` (`state_changed`)
  before another `verification_run` or a closure. A run whose verdict is ignored because the case has left
  the state it was made for has no ledger entry.
- **Runs.** The events with a `verdict` are the runs of a case: `reproduction_verdict`, `verification_run`, `recheck_clean`
  and `regression`. Every observation of a run MUST have the recipe id, version and parameters of the case's `created` event,
  and the hostname of the case as its target. The `created` entry is always disclosed with a run (§8).
- **A case without a recipe is never checked.** If the `created` event has no `recipe`, the case MUST NOT have a run
  (`run-without-recipe`), because nothing says what the run would have to check. The case can therefore never be in a state
  that only a run leads to: `confirmed`, `not_reproduced`, `remediating`, `verifying` or `closed_verified`. Its closure can
  be attested only from `unverifiable`, and a `recurrence` returns it only there. The verifier applies the conditions on states
  also when the runs themselves are not disclosed.
- `nextRecheckDueAt` and `expiresAt` MUST be after `recordedAt`.
- **Attestation of a case that is `new`.** This is the way out for a case that automatic reproduction cannot decide.
  Since the entry that last moved the case to `new` from another state (or created it), the case MUST have at least one
  `reproduction_verdict` with the verdict `inconclusive` and none with `exposed`. One with `not_exposed` breaks the rule
  too, since it would have moved the case. The server MUST also refuse the attestation unless the retries are exhausted
  (`reproduce_status` in ARCHITECTURE.md, section 4). The ledger shows the attempts but not that condition (§10).
- **A case with a recipe is never `unverifiable`.** That state says that Quittance cannot check the case. Whether a case has a
  recipe is decided by its `created` event and never changes, so no event may move a case with one into or out of
  `unverifiable`. Otherwise `state_changed` to `unverifiable` would be a way to attest its closure without an attempt. The
  verifier applies this rule and the previous one whenever the `created` entry is disclosed. A run, a verified closure and an
  attestation need that entry (§8). For a case with other events only, the verifier reports that it could not tell (§9, step 9; §10).
- **Recurrence.** The event names in `to` the state in which the closure was attested. A case attested from `new` has a
  check and goes back to `new` to be reproduced again. It never becomes `unverifiable`, which would say that it cannot
  be checked. A case attested from `unverifiable` goes back there. After a recurrence to `new`, an attestation needs new attempts.
- An attested closure is a statement by a person. `closed_attested` MUST NOT be shown or counted as verified anywhere,
  whichever state it was attested from.
- **Severity.** The severity of a case is the highest in its `created` and `finding_added` events so far. It never falls. A
  `finding_added` without the member leaves it unchanged. The number of these events is not the number of findings: a signer may
  leave out findings that repeat the source and do not exceed the severity of the case. Signers SHOULD write the member; entries from before it existed
  do not have it.

**Closure block:**

```json
{"policy":{"m":2,"n":3,"k":3,"minIntervalSeconds":3600},
 "reproducedBy":{"seq":17},
 "runs":[{"seq":31},{"seq":33},{"seq":36}],
 "firstCleanAt":"…","lastCleanAt":"…"}
```

`reproducedBy.seq` is the `reproduction_verdict` (or `regression`) entry that most recently put the case
in `confirmed`. `runs` are all `verification_run` entries counted toward closure (§7.2), which can be more
than `k`. The time of a run is the latest `finishedAt` of its observations; `firstCleanAt` and `lastCleanAt`
are the times of the first and last entry in `runs`.

`justification` is free text supplied by a person, limited to 2,000 characters.

### 4.7 `action-event`

`{"actionId":"…","caseId":"…","event":"proposed | approved | rejected | expired | voided | executing | succeeded | failed","intentDigest":"<hex>","connector":{"id":"…","type":"…","configVersion":…},"approvalExpiresAt":"…","resultCode":"…"}`

`intentDigest` is fixed at `proposed` and MUST be identical in every later event of the same action.
An action is proposed once. `caseId`, the hostname and `connector` are also identical in all events of an action.
The case MUST exist, and the hostname MUST be that of the case. A `created` event of a case that an earlier disclosed
action names is therefore a failure, also in a pack that does not start at entry 1. `approvalExpiresAt` and
`resultCode` are optional.

The first event is `proposed`. After `proposed` comes `approved`, `rejected`, `expired` or `voided`; after `approved`
comes `executing`, `expired` or `voided`; after `executing` comes `succeeded` or `failed`. Nothing follows any other
event. `executing` MUST be recorded before the `approvalExpiresAt` of the `approved` event, when it has one.
Earlier events of an action are not disclosed when they lie before the range of a pack. The verifier then checks
the events it has and reports an execution whose approval it has not seen.
`approved` MUST have a user actor with a session. No connector configuration or secret appears here.

### 4.8 `ledger-checkpoint` (not a ledger entry)

Subject `ledger:<orgId>` with `digest.sha256` = the head entry hash. Predicate `{"orgId":"…","seq":<head seq>,"issuedAt":"…"}`.
Signed by the ledger key that would sign the next entry: the key active at head `seq` + 1 (§6). When the head is a
`ledger_key_rotated` entry this is the incoming key; for every other head it is also the key that signed the head.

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
- **Roles:** a ledger entry MUST be signed by the ledger key active at its `seq`. A checkpoint MUST be signed by
  the ledger key active at its `seq` + 1. A rotation takes effect at the next `seq`, so a checkpoint for a rotation
  entry is signed by the incoming key, and a retired key, which may have leaked, is neither needed nor accepted
  for anything after its rotation entry. Observations MUST be signed by a vantage key that is enrolled and not
  revoked at the `seq` of every entry that references them. A key of one role is never accepted for the other.
- **Trust anchor:** the verifier is given one ledger-key fingerprint obtained out of band. It MUST be a
  member of the lineage. Trust extends forward from it through rotations (each signed by the outgoing key)
  and backward through the hash chain (every entry signed by a lineage key commits to all earlier entries).
- Any key list present in a pack outside signed key events is a lookup aid only and is never trusted.

## 7. Rules (implemented once, as pure functions, and used by both server and verifier)

### 7.1 Quorum verdict

Inputs: policy `m`, `n`; the observations of one run, at most one per vantage, at most `n`.
Let `e` = observations with outcome `exposed`, `c` = with `not_exposed`.

More observations than `n` or than eligible vantages are a verification failure.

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
3. the counted runs are different runs with pairwise disjoint observations, identified by `runId` and `jobId` (§4.2),
   and were observed after the `fix_claimed` (§4.2, freshness);
4. every observation in the counted runs has the recipe id, version, parameters and target of the
   observations in `reproducedBy`;
5. `lastCleanAt - firstCleanAt >= minIntervalSeconds` (§4.6: measured on the observations, not on when they
   were recorded);
6. `policy` in the closure block equals the `policySnapshot`.

Inconclusive runs neither count nor reset. `cleanStreak` in each `verification_run` is the streak after that run.

### 7.3 Legal transitions

Exactly the table in `ARCHITECTURE.md` §4. The event is part of the rule: a transition that has an event of its
own MUST be recorded with that event and not with `state_changed`, which is legal only for `new` to
`unverifiable`, `not_reproduced` to `new`, `confirmed` to `remediating`, and `remediating` or `verifying` to
`confirmed`. A `reproduction_verdict` moves `new` to `confirmed` on
`exposed`, to `not_reproduced` on `not_exposed`, and leaves it `new` on `inconclusive`.

`closure_attested` moves `unverifiable` or `new` to `closed_attested`, the latter only under the condition in §4.6.
`recurrence` moves the case back to the state from which it was attested, and to no other.

`new` to `unverifiable`, like every other move into or out of `unverifiable`, is legal only for a case without a recipe
(§4.6). Such a case is `new` only after a risk acceptance ended. Of the transitions in the table, a case without a recipe can
make only these: creation as `unverifiable`, `closure_attested` from there and `recurrence` back, `risk_accepted` from there,
`risk_acceptance_ended`, and `new` to `unverifiable`.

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
  the range (so keys and policies can be derived), plus, for each case with a `closed_verified`,
  `verification_run`, `recheck_clean` or `regression` entry in the range, every earlier entry of that case
  from the `reproducedBy` entry of that verification on (this includes its `fix_claimed` and all its runs), plus, for
  each case with a `closure_attested` entry from `new` in the range, every earlier entry of that case from the one that
  last moved it to `new` on, plus the `created` entry of each case with a run (§4.6), a `closed_verified` or a
  `closure_attested` entry in the range, so that a pack which discloses any of these for a case shows whether the case has a
  recipe, and which.
  No other entry outside the range is allowed, and the verifier rejects a pack that has one. Entries are in ascending order and are disclosed whole.
- The `created` entry of a case adds the `source` of the finding to what the other entries of the case reveal. It also has
  the `severity` at creation, the time and the actor, and, if no disclosed run has an observation, the recipe and its
  parameters. An organisation that shares a pack discloses these too.
- `observations` MUST contain every observation referenced by a disclosed entry, once, and no other.
- `info` is informational and untrusted.
- A pack discloses every ledger entry of the organisation within its range.

## 9. Verifier

`quittance verify <pack> --trusted-key <fingerprint | file> [--checkpoint <file>] [--as-of <time>]`

A key file contains one fingerprint, with or without the `ed25519:` prefix. The verifier uses no network and no
database. It performs, in order, and stops at the first failure with a message naming the entry and the rule:

1. Parse the pack; check the format string and that `chain` has exactly `head.seq` digests.
2. Recompute `entry_hash` for every `seq` from `chain` (§5).
3. For every disclosed entry: its envelope digest equals `chain[seq-1]`; the Statement parses; the signed
   `ledger` members equal the organisation id, the `seq` and the recomputed previous hash. DSSE verifies a
   signature before it parses the payload. Here the keys are in signed payloads, so parsing comes first;
   what was parsed is provisional, and nothing of it is reported, until the signature over the same bytes has
   been verified in step 4 or 5.
4. Build the ledger lineage and the vantage key table from the disclosed key events, checking the genesis
   and rotation signature rules (§4.3). If `--trusted-key` is absent, stop here after steps 5–6 with the
   result **SELF-CONSISTENT ONLY — signer not authenticated** and exit code 3. If present, it MUST be in the lineage.
5. Verify the signature of every disclosed entry with the ledger key active at its `seq`.
6. Verify the checkpoint: signed by the ledger key active at `head.seq` + 1; its subject digest equals the
   recomputed head entry hash; its `seq` equals `head.seq`. With `--checkpoint`, also verify that earlier
   checkpoint: signed by the ledger key active at its own `seq` + 1, and its digest equals the recomputed entry
   hash at its `seq`.
7. Verify every observation envelope against the vantage key table at the `seq` of each referencing
   entry, and that each referenced digest is present.
8. Recompute every verdict block (§7.1), every closure (§7.2) and every transition (§7.3); check the
   event-specific rules in §4, including single use and freshness of observations (§4.2). A `recheck_clean` or
   `regression` in the range whose `closed_verified` entry is not disclosed, or a `verification_run` without its
   `fix_claimed` or confirming entry, or a `closure_attested` from `new` without the entry that last moved the case to
   `new`, or any run, `closed_verified` or `closure_attested` without the `created` entry of its case, is a failure. Check that `recordedAt` never decreases along the chain and that each
   observation's `finishedAt` is not later than the `recordedAt` of the entry that first references it.
   Where undisclosed entries lie between two events of a case, the state and clean streak in between are not
   known: the verifier takes over the signed `from` and `cleanStreak`, and reports the gap for a closure. A gap
   after the last disclosed run is not covered by any signed `cleanStreak`, and the report says that a run which
   saw the exposure may lie in it. For a `closure_attested` from `new`, the report says likewise that a run which decided
   may lie in a gap since the case became `new`. If the entry that last moved the case to `new` is withheld and the disclosed
   `created` entry made it `new` as well, the pack looks like one with such a gap and is reported as one. A `recurrence` whose `closure_attested` is not disclosed is
   taken over as signed.
9. Print a summary computed only from verified content: organisation, lineage and the trusted key's
   place in it, range verified, number of entries that exist after the range, cases with their final state
   within the range and their severity (§4.6), marked as a lower bound if undisclosed entries may state a higher
   one, closures with their policy and vantage operator classes, any observation marked
   `netguard: relaxed`, whether every observer was operated by the installation that keeps the ledger (which,
   for a self-hosted installation, is the subject organisation; neither operator class of this version stands
   for an independent party), and — with `--as-of` — closures still in effect, of the cases with events in the range
   and including closures recorded before it, whose latest
   `nextRecheckDueAt` is earlier than that time with no later re-check in the pack. When entries after the last
   disclosed event of a case are undisclosed, the summary MUST say for that case that later events may exist and
   that the state shown is the last disclosed state, not necessarily the current one. A closure of such a case that
   no disclosed event ended, with or without `--as-of`, MUST carry the caveat that it may no longer be in effect.
   For each case with events in the range whose `created` entry is not disclosed, the summary MUST say that it is not
   established whether the case has a recipe.

Exit codes: 0 verified with a trusted key; 1 verification failed, which includes a pack or checkpoint that
cannot be parsed; 2 usage or input error, such as an unreadable file; 3 self-consistent only.

## 10. What a successful verification does and does not establish

It establishes that the holder of the trusted ledger key lineage signed this chain, that nothing in the
disclosed range was altered, dropped, reordered or cut off before the checkpoint, that each observation
was signed by a vantage key enrolled at the time, and that every verdict, closure and transition follows
the recorded rules.

It does not establish that the entries outside the disclosed range are what the pack's producer says: a
withheld key or policy event, for example the revocation of a vantage key, cannot be detected from its digest.
Nor that every observation made was recorded and referenced, or that an undisclosed entry did not already use an
observation that a disclosed one refers to. For an ownership proof whose previous entry is not disclosed, the
verifier cannot tell that the observations are newer than that entry.

For a closure attested from `new`, it does not establish that the retries were exhausted, or that the attempts had a fair
chance: an `inconclusive` verdict can come from a run in which no vantage point answered. It shows only that there was at
least one attempt and that none of those disclosed decided.

For a case of which the pack has neither a run nor a verified or attested closure, it does not establish whether the case has a
recipe unless the `created` entry is in the range. The case may then be in a state that the rules of §4.6 exclude, for example
`unverifiable` although it has a recipe. A pack with any of those entries of the case contains `created` and shows this.

It does not establish that the ledger-key holder never rewrote history before sharing the checkpoint,
that any timestamp is true, that vantages reported honestly or were independent of the organisation, that
a named person really performed an attributed act, or that an exposure absent from the ledger did not exist.
