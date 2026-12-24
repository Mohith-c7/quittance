# ADR 0005 — Evidence core: conformance and settled details

- Status: Accepted (CTO, phase 2A gate, 2026-12-24)
- Date: 2026-12-24
- Deciders: CTO, Principal Architect
- Input: DSSE envelope and protocol documents (version 1.0.2), in-toto Statement v1 with its envelope,
  resource-descriptor and digest-set documents, all read from their repositories on 2026-12-24; the
  implementation of `internal/evidence`, `internal/evidence/rules` and `pkg/verifier`

`docs/architecture/evidence-spec.md` was changed with this ADR. No member was added or renamed.

## 1. Comparison with the external specifications

| Point | External specification | `evidence-spec.md` before | Resolution |
|---|---|---|---|
| Order of verification | DSSE: verify the signature, then parse the payload | Step 3 parses, step 5 verifies | A real difference that cannot be removed, because the keys are in the signed entries. The property that DSSE protects is kept: an envelope is decoded once, the bytes parsed are the bytes verified, and nothing is reported unless both succeed. Now stated in §9 |
| `keyid` | Optional; unset equals empty | Shown as always present | An envelope without it is accepted. We always write it |
| Two signatures | Counted by unique key | "Two signatures" for a rotation | The outgoing and the incoming key each have to sign; two signatures by one key fail |
| `payloadType` | in-toto also allows `application/vnd.in-toto.<predicate>+json` | One value shown | Only `application/vnd.in-toto+json` is written and accepted, which conforms |
| Subject digest | The digest of the resource's contents | The digest of the name | Not a contradiction: the resource is the name and its bytes are the content. Now stated in §3 |

An interoperability test verifies every kind of envelope with `go-securesystemslib` and validates every kind of
Statement with the in-toto attestation module.

## 2. Gaps that had to be settled

Each is now in the specification. The first four matter most to whoever writes entries.

1. **Which event records a transition is part of the rule.** Otherwise a `state_changed` entry to
   `closed_verified` would escape the closure rule.
2. **The time of a run is the latest `finishedAt` of its observations.** With `recordedAt`, three runs made within
   a minute and recorded hours apart would satisfy the minimum interval.
3. **`closure.runs` lists every counted run,** not a choice of `k`, so there is one correct block. The server
   gets it from `rules.EvaluateClosure`, and the verifier compares it with the same function.
4. **`verdict.policy` is the policy, not the policy reduced to the vantage points available.** A verification run has
   to use the quorum of the snapshot, and the snapshot has to be the policy in force. Without this, runs under
   1 of 1 could close a case whose snapshot asks for 2 of 3.
5. **`challengeDigest`** is the SHA-256 of the `expected` parameter, which ties the proof to its challenge.
6. **A pack that starts in the middle of a verification** has to carry the case's entries back to the one that
   confirmed the exposure. The references in a closure do not include `fix_claimed`, without which there is
   no policy to judge it by.
7. **A key is introduced only once,** in one role. A revoked vantage point that returns needs a new key.
8. **Exit code 1 or 2.** Content that does not verify, unparsable content included, is 1. A file that cannot be
   read and a wrong option are 2.

## 3. Limits found

- A pack for part of the ledger cannot prove that the entries it leaves out are not key or policy events. The
  verifier says so in every result where entries are undisclosed.
- The operator classes `built_in` and `operator` both mean the installation that keeps the ledger. The verifier
  can therefore not tell whether an observer was run by the subject organisation or by a hosting provider. It
  states what it knows: whether any observer was independent of the installation. In version 0.1 none can be.
- A checkpoint is signed by the ledger key that would sign the next entry (§4.8, §6; CTO decision). While a
  rotation is the head entry that is the incoming key. The first version asked for the outgoing key, which the
  server would have had to keep, and a leaked retired key could still have signed a checkpoint. Now the
  database-backed ledger can destroy a key as soon as its rotation entry is written. The rule is the same for
  the checkpoint in a pack and for an earlier one given with `--checkpoint`.

## 4. Encryption at rest

`ARCHITECTURE.md` section 5 gives the format `v1 | key_id | nonce | ciphertext` without sizes. `internal/secrets`
uses 2, 8 and 12 bytes. The key id is the start of SHA-256 over a fixed label and the key. The associated data is
the text `table|column|org_id|row_id`; names are restricted to `[a-z0-9_]`, so it is unambiguous.

## 5. `internal/evidence/evidencetest`

The test builder is outside `internal/testutil` because the verifier's tests use it. The import test treats it as
test-only code that may import only `evidence` and `evidence/rules`.

## 6. Changes after the independent review of phase 2a

The reviews showed that the holder of the ledger key could support new conclusions with old observations. The
specification had the same gaps as the code. These rules were added:

1. **Identity by signed content** (§2, §4.2, §7.2). An envelope digest is not an identity: the wrapper is unsigned.
   Runs are identified by `runId` and observations by `jobId`, and each is used once in a ledger.
2. **Freshness** (§4.2). A run starts no earlier than the entry it answers. Single use alone is not enough, because
   the entry that used an observation before may be undisclosed.
3. **No clock tolerance.** The rule for `finishedAt` already had none, and a tolerance would let an observation from
   just before the event count. Phase 3 has to refuse results outside the bounds when they are posted, and vantage
   points need synchronised clocks. A vantage point whose clock is wrong gives no result, not a false one.
   Accepted by the CTO: the verifier has no tolerance. These obligations of the server make the rule workable;
   phase 3B implements them:
   - It measures the offset of the clock of each vantage point when it leases a job, and refuses to lease to one
     whose clock is off by more than a small bound.
   - It starts a run a few seconds after the entry that the run answers, so that an offset within the bound does not
     put an observation before that entry.
   - It rejects a result whose times fall outside the bounds of §4.2 and §9 step 8 when the result is posted, not
     when the verdict is recorded.
4. **Order of action events** (§4.7), so that "no approval, no action" can be checked. Phase 6 writes these events
   and uses `rules.CheckActionStep`.
5. **Contents of a pack** (§8, §9). The verifier rejects case events that the range does not need, and re-checks
   without their closure. A closure from before the range counts for `--as-of`.
6. **`eligibleVantages` is computed when the entry is written** (§4.2). This is an obligation of the server: it
   counts the vantage points whose keys are enrolled and not revoked at that point, under the append lock. The number
   from the start of the run can be too high by then, and the verifier would reject the entry. A run whose
   vantage point was revoked in the meantime is concluded with the number at the time of writing.

No member was added or renamed, and the golden pack of the first build still verifies.

## 7. Changes at the phase 2A gate

1. **Checkpoint after a rotation:** section 3.
2. **Actions in partial packs** (§4.7). An action before the `created` event of its case was found only when every
   earlier entry is disclosed. The `created` event now fails when a disclosed action already named the case.
3. **State of a case with undisclosed later entries** (§9 step 9). The verifier reports for each case, in the result and
   in the text, that later events may exist, and for each closure in effect that it may have ended. `--as-of`
   showed such closures without a caveat.
4. **One key at a time for each vantage point** (§4.3). Accepted: see section 8.

**Verification time.** Measured on 2026-12-24 with `BenchmarkVerify` in `pkg/verifier` (Core i5-1235U, Windows 11,
Go 1.27, other work running on the machine; three runs of each, fastest and slowest):

| Valid pack | 1,250 entries | 2,500 entries | 5,000 entries |
|---|---|---|---|
| Closed cases, as an honest server writes them (5,000 entries: 8,568 observations, 27 MiB) | 1.0 to 1.1 s | 1.9 to 2.0 s | 3.2 to 5.1 s |
| Key of one vantage point replaced again and again | 0.55 to 0.60 s | 0.99 to 1.1 s | 1.9 to 2.7 s |
| The same before the fix (one run) | 27 s | 104 s | not measured |
| Many vantage points | 0.53 to 0.81 s | 1.0 to 1.3 s | 2.2 to 2.5 s |
| Many policies | 0.63 to 0.68 s | 0.85 to 1.3 s | 2.5 to 2.6 s |
| An undisclosed entry before every run of a verification | 0.57 to 0.62 s | 1.2 to 1.4 s | 2.3 to 2.4 s |

Small hostile packs, with one part of about 600 KB that many entries have to do with, were measured with
`BenchmarkVerifyLargeParts` (mean of three runs; one run before the fix):

| Pack | 300 entries, before the fix | 300 entries | 1,200 entries |
|---|---|---|---|
| Reproduction verdicts that all refer to one observation with large parameters | 30 s | 0.35 s | 0.57 s (4.9 MiB) |
| Ownership proofs that all refer to the same three observations with a large challenge | 3.6 s | 0.22 s | 0.47 s (6.4 MiB) |
| Runs of a case whose `created` entry has large parameters | 1.9 s | 0.28 s | 0.69 s (6.4 MiB) |
| Ledger-key rotations, and a checkpoint with 16 signatures by unknown keys | 14 s | 1.4 s | 2.6 s (3.3 MiB) |
| Enrolled vantage points, and the same checkpoint | 12 s | 1.6 s | 1.9 s (3.2 MiB) |
| Replaced keys of one vantage point, and an observation with 16 signatures by unknown keys | 14 s | 1.9 s | 2.2 s (5.3 MiB) |

The independent review measured 94.7 s for the first of these with 1,200 entries. The causes, all removed:

- The verifier tried every key that a vantage point ever had on each of its observations. It now checks an
  observation against the one key that is active at the entry that refers to it. This relies on the rule in item 4.
- It brought the parameters of an observation and of the case into canonical form again for every entry that refers
  to them, and read the challenge of an ownership check again. Reuse of an observation is reported only after the
  replay, so that a closure that counts a run twice is reported as such. Each is now worked out once.
- To explain a wrong signature it tried every key in the pack. This also worked without a trusted key. It now tries at
  most 64 ledger keys and 64 vantage keys, those introduced nearest to the entry. When none of them signed, the failure
  is reported as an invalid signature and not as a key that is not active or has the wrong role.
- Three look-ups in memory went through a list that grows with the pack: the runs that count, after every withheld
  entry; the quorums of all policies; the observers. Measured alone, 40,000 steps took 169 s, 8.4 s and 1.4 s, and
  twice as many steps took about four times as long. They no longer depend on the length of the list.

A test compares many keys of one vantage point with many vantage points, and another requires that the large part of
each pack in the second table is not copied again for every entry. A pack at the limit of 256 MiB was not measured. In
proportion to the first row it takes 30 to 50 seconds, and more with useless extra signatures. The specification states
this (§1).

The golden pack of the first build still verifies unchanged.

## 8. One key at a time for each vantage point (accepted)

**A vantage point has at most one key that is enrolled and not revoked** (§4.3). It was not among the decisions at the
start of the gate; it came from the measurement in section 7. The CTO accepted it at the phase 2A gate on 2026-12-24.

- Reason: without it the holder of the ledger key can enrol any number of keys for one vantage point at once, and every
  observation has to be checked against all of them.
- Cost, accepted: keys cannot overlap when one is replaced. The old key is revoked first, and an observation that it
  signed but that no entry refers to by then can no longer be used, so that run is concluded without it or repeated.
- The `vantages` table has one public key for each vantage point, so the planned server is not restricted by it.
- Not chosen: a small fixed number of keys at a time, which adds a state to explain and to verify for little gain.

A second limit is accepted too: when undisclosed entries lie between a closure and a later disclosed re-check, the
result says only in general that undisclosed entries exist, not for that closure. A flag for it is in the backlog.
