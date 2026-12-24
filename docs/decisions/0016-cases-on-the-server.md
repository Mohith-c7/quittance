# ADR 0016 - Cases, findings and the scheduler on the server

- Status: Accepted (CTO, phase 4 gate, 2026-12-25)
- Date: 2026-12-24
- Author: Backend Engineer
- Input: ADR 0008, 0011, 0012, 0013 and 0015; `ARCHITECTURE.md` section 4; the implementation of `internal/cases`

## 1. Tables

- **`cases` has the facts of ADR 0015 as columns.** Whatever depends on the time, on the proof or on who asks is worked out for each
  question and not stored. `reproduce_status`, which `ARCHITECTURE.md` listed as a column, is therefore computed: a lost proof
  would otherwise change thousands of rows, and the column could be wrong until then.
- **`case_entries` is a new table.** It says which entries of the ledger are about which case, and into which state an entry moved
  it. The ledger has no column for the case, and the timeline and the attempts need it. The content stays on the ledger only.
- **`runs.case_id` has no foreign key.** The tests of `internal/checks` make runs of cases that do not exist. Cases are never deleted, so
  nothing can dangle. **To be decided** when the review of phase 3B has ended.
- **A run is identified by `cases.running_run_id`.** It is cleared when the run is concluded or the case leaves its state, so it also says
  for which stay in the state the run was made (ADR 0015, section 1).
- **The runs on which a closure rests are read from the signed observations** when a verdict arrives, with their signatures, and not from
  columns.

## 2. Writing

- **One time for a transaction.** The decisions get the time of the next entry before it is written. `ledger.Writer.Hold` makes the clock of the
  transaction stand still, so both are the same to the microsecond.
- **`ledger.Writer.Together` stores many entries in one statement.** A file of 20,000 findings took 13.5 seconds under the lock of the ledger
  and then took 8 to 11, nearly all of it for signing. With section 7 only a file of new cases takes that long. Others who write to the ledger of this organisation wait that long. Typical files are far smaller.
- **An upload is stored as a whole or not at all.** The file is read and mapped before the transaction. The domains and the room for host
  names are looked at again in it, because they can have changed.
- **Uploads at a time:** one for each organisation and three for the server; then `429` `rate_limited`. A caller has 20 at once and one more every 15
  seconds. The body may have 10 MiB on this route only and has to arrive within a minute.

## 3. When the scheduler looks at a case

- `next_at` is worked out whenever a case changes. A change of a proof sets it to now for the cases of the domain, in the transaction of the change; the
  entries about the cases follow within seconds, a hundred cases in each round. One lost proof does not hold up everybody.
- Every case that waits for a time is looked at once after a change of the policy, on whose spacing, quotas and intervals the time depends.
- Vantage points that begin to report and quotas that become free tell nobody, so cases that wait for them are looked at every minute.
- Cases for which people wait come before re-checks. Among cases with the same time the one that was not checked for the longest comes first.

## 4. Domains

- `internal/assets` defines the interface `Cases`, which `internal/cases` implements: proofs that begin or cease to hold, removals, host names that are
  added, and the numbers that the lists of domains and host names show.
- **A domain that is added again** gets back the host names of its cases, as far as the quota allows. A case whose host name does not fit keeps
  the ownership `removed` until there is a finding about it or somebody adds the name.
- Host names that a finding adds have an audit event. Those of a file are only counted in the event of the file, and those that come back with their domain
  in `restoredHostnames` of `domain.added`.

## 5. Contract

The 13 operations moved to `openapi.yaml` without a change, and the draft is deleted. An empty file is accepted, although `required: true` can be
read otherwise. The list accepts its cursor only with the same sort order and filters. `state` sorts in the order of the enumeration.

## 6. Measurements

`BenchmarkCases` in `internal/cases`, 10,000 cases, 40,162 runs, 108,549 observations and 63,432 entries, Core i5-1235U, Windows 11, PostgreSQL 16 on the same
machine, other work running. Mean of 20 calls, with the encoding of the answer, without HTTP:

| | |
|---|---|
| List, 50 cases, by next step | 97 ms |
| List, 200 cases | 152 ms |
| List by title, a later page | 22 ms |
| List by last run | 61 ms |
| List with a search | 55 ms |
| Counts | 38 ms |
| Detail of the case with the most attempts | 24 ms |
| Looking whether a case is due | 1.5 ms |

An earlier measurement with 80,037 observations, when less else was running, gave about half of these times. The list and the counts go through all cases of the organisation (27 ms in the database), because the
groups depend on the time and on who asks. An index cannot help with that, so there is none for sorting. The time grows with
the number of cases.

## 7. How fast findings can fill the ledger

- **The problem.** Every finding had an entry of its own. A pack needs room for the digest of every entry since the first, so after about a million entries an
  organisation has no pack any more, and entries cannot be removed. One key could get there in minutes with one file, sent again and again, and a daily
  scan with 10,000 results in about 100 days.
- **Findings that tell nothing new share an entry** once findings have brought 1,000 entries within 24 hours. `Repeats` in `effect.go` says which these are: the source
  and a severity at least as high are recorded for the case, and the finding neither moves the case nor asks for a check that is not wanted already. The finding
  itself is always stored, with its number within the case. What is new always has an entry: a case, a source, a higher severity, a return to `new`, a wanted re-check.
  The daily scan above now takes about 1,000 entries a day and gets to a million in years.
- **30,000 findings of an organisation within 24 hours,** by hand and by file, then `429` `rate_limited`. Findings cannot be removed either. This leaves room for one
  file of the largest size and half of another. One caller can use it up for the whole organisation, which then adds none until the oldest are a day old.
- **Findings by hand are limited for each caller** like files: 200 at once and one more every 2 seconds.
- **What people and keys do to cases** (start and withdraw work, claim a fix) has an entry each time, and going back and forth has no end. One key made 46 entries in a second, which
  would have reached a million in 6 hours. So each caller can act 200 times at once and once more every 10 seconds, and an organisation 10,000 times within 24 hours,
  then `429` `rate_limited`. `case_entries.acted_at` says which entries count. One caller alone reaches at most 8,840 in a day, so it cannot use up the limit
  of the organisation. Two that never stop can, and then others get a turn only now and then until the keys are revoked.
- Not chosen: recognising a file by its digest. A daily scan never has the same bytes, and the same file can be news for a case that was closed since. Also not chosen:
  one entry with a count, which would change the evidence format.
- **Left open:** verdicts of runs count for the million as well (`ARCHITECTURE.md`, section 11). A pack format for longer ledgers needs a decision of its own. The runbook
  says how to see how far a ledger is.
- The quota of open cases counts closed cases that a finding opens again, by hand and by file. The preview does not speak of this quota at all, as before.

## 8. Waiting for the ledger

- **The problem.** All organisations share the connections to the database. A writer took one and then waited in PostgreSQL for the lock of its ledger. While a large file was
  stored, a dozen requests of the same organisation left no connection for the others.
- **`ledger.Write` lets the writers of an organisation wait in the process before they take a connection.** So an organisation has one connection for writing in each server.
  Besides the one that writes 32 can wait, for 20 seconds; the others get `503` `busy` with `Retry-After`. All writers of the product use it, except the
  first-run setup.
- **`lock_timeout` is 30 seconds** in these transactions, for writers in another server. It has the same answer.
- **The pool has 20 connections,** unless the URL of the database says `pool_max_conns`. Before, it had as many as the machine has processors, and at least 4.
- A run is examined in a transaction of its own before anybody waits for the ledger to conclude it, and again under the lock.

## 9. Where SQL is

All SQL of a package is in its `store.go`, as `ARCHITECTURE.md` says and `TestModuleBoundaries` checks. During this phase it had been spread over files by topic; that was taken back
when the phase was combined with `main`.
