# ADR 0008 — Database-backed ledger, ledger keys and policy

- Status: Accepted (CTO, phase 2B gate, 2026-12-24), including the default policy, checkpoints for every role and the start of ledgers for older organisations
- Date: 2026-12-24
- Deciders: CTO, Backend Engineer
- Input: the implementation of phase 2, part B; ADR 0004 and 0005

`ARCHITECTURE.md` may change only with an ADR. This one records what the implementation settled in sections 1, 3, 4, 5,
7, 10 and 11. `docs/architecture/evidence-spec.md` was not changed.

## 1. The lock of the ledger comes first (section 4)

A transaction that appends takes the advisory lock of the organisation's ledger **before it changes or locks any row**.
`ledger.Lock` refuses anything else with `ErrLockOrder`. It asks PostgreSQL whether the transaction already has an id,
which it gets with its first change or row lock. A package that breaks the rule therefore fails in its first test and
not in a rare deadlock. The rules are in the documentation of `internal/ledger`.

- The alternative, to take the lock last, holds it for a shorter time. It allows deadlocks between transactions that
  append twice, and the state on which an entry rests would be read before the lock.
- Cost: all writers of one organisation act one after the other. They must be short: no network I/O, no password hash,
  no second transaction while the lock is held.
- The lock key has two halves of 32 bits: a constant and the end of the organisation's id. Two organisations with the same
  end wait for each other, which does no harm. Such keys never meet those of the migrations and the setup.
- `Lock` returns a writer. It is the only way to append, so that nobody can append without the lock.
- What is read after the lock must be what its previous holder committed, which only READ COMMITTED gives. `internal/store`
  therefore sets this level for every transaction and does not rely on the default of the database.

## 2. The database checks the chain itself (section 4)

The architecture asks for gapless numbers. The trigger on `ledger_entries` also recomputes the entry hash from the bytes of
the envelope and rejects a time before that of the previous entry. PostgreSQL has SHA-256 built in, so this costs one
look-up. A server that has been taken over can then only add to the chain, and what it adds without the key does not
verify.

`signing_keys` is not in the architecture's list of append-only tables, because a key is retired. A trigger allows this one change, by
the last entry of the ledger and together with the removal of the private key.

## 3. Time

`recordedAt` is the time of the clock in whole microseconds, which is what the database keeps, or the time of the previous
entry if the clock is behind it. The server then logs a warning.

Consequence: if the clock was far ahead when an entry was written, all later entries carry that time until the clock has caught
up, and observations made in the meantime are older than the entry that they answer, so they are refused. The rule
of the specification leaves no other choice. The runbook asks for a synchronised clock.

## 4. Ledger keys (sections 4 and 5)

- `active_from_seq` and `retired_at_seq` are the first and the last entry that a key signs, as the verifier prints them.
- A new organisation gets its key, its genesis entry and its first policy-event in the transaction that creates it. In the
  setup nobody is signed in, so the actor is `system`; otherwise it is the operator.
- An organisation that was created before this version gets the same when the server starts, with a warning in the log. If it
  has keys but no entries, or the reverse, the server does not start: that is damage.
- A rotation names the key that it replaces. A repeated request, or a second admin, gets `409` and does not rotate again.
- `signing_keys` is not what vouches for a key. Whoever can write as the runtime role can put a key of their own there, and
  people take the fingerprint that they trust from `quittance key` and the API. Both therefore follow the keys through the
  signed entries, as the verifier does, and fail if the table says something else. So does the check at the start. It costs
  the check of two signatures for each rotation.
- The private part of the outgoing key is set to null in the transaction of the rotation. **This does not remove every copy.**
  PostgreSQL keeps the old version of the row until it is vacuumed, and write-ahead logs and backups keep it longer. All of
  these are encrypted under the master key. Rotating the ledger key is no answer to a leaked master key.
- A key that has leaked can still sign a ledger that branches off before its rotation. The format cannot prevent this. It
  is exposed by the new fingerprint or by a checkpoint, so the runbook says to hand out both after a leak.

## 5. Master key (sections 5 and 10)

- `quittance server` needs exactly one of `QUITTANCE_MASTER_KEY` and `QUITTANCE_MASTER_KEY_FILE`, in development too.
  `quittance dev` makes a key once in its data directory and ignores both variables, as it ignores those of the database.
- At start the server opens the ledger key of every organisation. One that cannot be opened stops it, and the message names
  the organisation. This takes a few statements for each organisation; the limit is two minutes, apart from the other steps.
- Missing ledgers are started only after the keys of all organisations have been checked. A ledger that was started under a
  wrong key could not be removed, and then no key would open them all. For the same reason a server that finds that another
  one was faster checks the key which that one stored.
- A server may start before the migrations have been applied. It then does all this when it is first asked for `/readyz` or
  the API after them. Until it has succeeded, `/readyz` reports `migrations` as failed and the API answers `503`
  (`not_ready`). If the key is wrong or a ledger is damaged, the server stops.
- `quittance key` and `quittance reset-password` do not read the master key. Fingerprints are public, and
  whoever has lost the key must still be able to use both.
- Changing the master key is not possible in this version (backlog).

## 6. Checkpoints

Every member may issue one, also with an API key. A checkpoint protects against whoever can rewrite the ledger, which
includes the admins of a self-hosted installation, so an auditor with the role viewer should not have to ask them.

While the ledger does not grow, a request within a minute returns the last checkpoint. Checkpoints and their audit events
cannot be deleted, and this bounds how many a member can make. A stored checkpoint is given out only if the ledger key has
signed it and it says the same as its row and the ledger; otherwise the server logs an error and issues a new one.

## 7. Policy (section 4)

The version of a policy is the number of the policy-event that put it in force. A change names the version it is based on and
gets `409` if that is no longer in force. A change that changes nothing gives no entry. Changes of quotas give an entry too, although
the signed policy has no quotas (the specification defines its members); the audit event has the old and the new value of
everything that changed.

The server validates with `evidence.Policy.Validate`, as the verifier does, and adds narrower limits, listed in
`internal/policy` and in `openapi.yaml`. The window must be longer than the minimum interval, and than the time that the clean runs
take with the least spacing for a hostname between them, or no fix could ever be verified.

### Defaults

These are judgements, not measurements, and follow no standard.

| Setting | Default | Reason |
|---|---|---|
| Quorum | 2 of 3 | The smallest quorum with which one vantage point can fail, and one can lie, without deciding a verdict. With fewer than two vantage points every verdict is `inconclusive`: an organisation that has only one must choose 1 of 1 itself (E4.5) |
| Clean runs | 3 over at least 1 hour | One run can meet a restart or one server of several. An hour outlasts common DNS lifetimes and a rolling deployment. What comes back later is found by the re-checks |
| Verification window | 7 days | Leaves time for retries over a weekend, and a fix that does not hold is back in the queue within a week |
| Re-check interval | 1 day | A regression is known within a day |
| Proof validity | 30 days | Proofs are renewed daily, so this matters only while renewal gives no verdict. The limit of 90 days would let checks go on for a quarter of a year without one |
| Four eyes | on | The safe choice. An organisation of one person has to switch it off, which its ledger then shows |
| Days to close | 7, 14, 30, 90 | For critical, high, medium and low |
| Hostnames | 500 | Enough for a mid-size organisation to begin with |
| Open cases | 10,000 | The size the requirements assume for one installation |
| Pending runs | 1,000 | Bounds the queue that one organisation can put before the others |
| Runs per hour | 600 | Daily re-checks of 10,000 cases need about 420 |
| Spacing for a hostname | 60 s | Barely noticeable for the target, and short against the hour that the clean runs must span |

An admin sets the quotas of their own organisation, so the fixed upper limits are what protects others:
10,000 hostnames, 100,000 open cases, 10,000 pending runs, 6,000 runs per hour, 10 s spacing.

### What a change applies to

The API returns these rules with the policy, and the later packages must follow them:

- A verification that has started keeps the quorum, the number of clean runs, the minimum interval and the window of the fix claim.
- A run that has been created keeps its quorum.
- A closed case keeps the time of its next re-check, an ownership proof its end, and a case its due date.
- An action that has been proposed keeps its four-eyes setting.
- Quotas apply at once to whatever is added or started. Nothing that exists is removed or stopped.

## 8. API and permissions (section 7)

- `ledger.read`, `ledger.issue_checkpoint` and `policy.read` belong to every role. `ledger.rotate_key` and `policy.manage` belong
  to admins and are session-only: a leaked key must not lower the quorum or switch four eyes off.
- Lists of entries and keys are ordered by number, and so is their cursor.
- An entry shows the id of the actor and not the address, because only admins may list the members.
- `summary` is made from the signed bytes for each request and is not stored, so it cannot say something else. The server also compares
  the columns of a row, also of a checkpoint, with the signed statement and answers with an error if they differ.

## 9. For the packages that follow

- Read the policy with `policy.Get` after `ledger.Lock`; it is then the policy in force for the new entry.
- `Append` accepts key events of vantage points but does not check that a vantage point has only one active key, or that a key
  is new (evidence specification, section 4.3). Phase 3B enrols vantage points and has to do that.
- `ReadRange`, `ReadHead` and `Writer.Checkpoint` give `evidence.BuildPack` what it needs. The end-to-end test shows how.
