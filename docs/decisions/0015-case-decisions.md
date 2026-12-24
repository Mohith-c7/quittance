# ADR 0015 - Decisions about a case

- Status: Proposed, to be confirmed at the phase 4 gate
- Date: 2026-12-24
- Author: Backend Engineer
- Input: `ARCHITECTURE.md` sections 4 and 6; `evidence-spec.md` sections 4.6 and 7; requirements E5.4, E5.6, E5.8, E7.1 to E7.4;
  ADR 0007, 0008, 0009, 0011 and 0012

What happens to a case is decided by pure functions in `internal/cases`: `facts.go`, `schedule.go`, `conclude.go`, `act.go`,
`view.go`, and `Opened` and `Found` in `effect.go`. They get the facts of the case, the conditions around it and the time. They
return the ledger entries to append and the facts afterwards. There are no tables, endpoints, scheduler or screens yet.

| Question | Function |
|---|---|
| What happens next without anybody asking? | `Next`, then `Carry` |
| What does a run that has ended do? | `Conclude` |
| What may this person do? | `Refuse`, then `Act` |
| What does this person see? | `Look`, `Limits` |
| What does a finding do? | `Opened`, `Found` |

## 1. For those who store and call this

- **Read, decide and write under the lock of the ledger**, in one transaction. The entry passed as `next` is the head plus one with the time
  that the ledger will write.
- **A run needs the entry that brought the case into its state**, not only the state. A case can leave `verifying` and come back while
  a run is under way. By the state alone, the old run would count for the new attempt, with the wrong policy. `runs` therefore
  stores `Run`: id, purpose, state, entry, quorum and time of creation.
- **Whoever stores a new run gives it its id** (`Run.ID`), which is the `runId` that the vantage points sign. The time does not identify a
  run: that of the ledger stands still while the clock is behind the last entry.
- **`Conclude` refuses a run whose verdict does not follow from its observations**, or whose observations break the bounds of
  `evidence-spec.md`, section 4.2. That is an error and not an outcome: `internal/checks` has to refuse such observations when they
  arrive, or the run can never be concluded. Each vote needs an observation of its own. Run, job and vantage point of an
  observation have to come from its signed statement, not from the verdict or a table. `Conclude` sees one run of one case. It is
  left to `internal/checks` to verify the signature, the organisation and the operator class, and that no other run has the
  same `runId` or an observation with the same `jobId`.
- **Only the run that a case waits for is applied, and once.** Any other changes nothing and gets no entry.
- **`Plan.At` can be stored** to find cases that are due. It must be worked out again when the case, the proof, the policy or the vantage points change.
- **Lists have to be computed in the database** (ADR 0012). `Look` is the reference: a test should compare the two.

## 2. When runs start

These numbers are judgements, not measurements. They are constants because nobody has asked to set them.

| Constant | Value | Reason |
|---|---|---|
| `ReproduceAttempts` | 4 | The last starts 4 h 35 min after the first. That outlasts a restart, a deployment and most outages, and a person hears on the same day of a case that cannot be decided |
| First delay | 5 min | The largest clock error that `recipes.md`, section 5.3, lets pass. Observations by a slow clock may have been refused as older than the claim |
| Second delay | 30 min | Outlasts a rolling deployment and common DNS lifetimes |
| Later delay | 4 h | Outlasts most outages |
| `runLead` | 5 s | An observation that began before the entry it answers cannot be used, and clocks differ a little |
| `intervalMargin` | 1 min | The minimum interval is measured by clocks of vantage points. Without a margin a difference of one second costs another run |
| `runAllowance` | 2 min | 45 s for a job and the rest until a vantage point asks for it |

- **Reproduction.** The attempts are those since the case last became `new`. After the last one only a person can start a run. If that cannot
  tell either, automatic attempts do not begin again.
- **Verification.** The first run starts at once. The first K - 1 clean runs are spread evenly over the minimum interval, and the next comes when it
  is over, one minute later. If K is 1 and there is an interval, two runs are needed, because one spans nothing. Runs that
  cannot tell are repeated after the delays above, and then every four hours.
- **Watch.** Re-checks start at the time that the ledger states. One that cannot tell is repeated after the same delays, none longer than the
  re-check interval, and then in that interval. It never gives up. It has no entry, since the specification has no event for
  it, so the ledger shows the closure as overdue for a re-check. That is the truth.
- **A new finding on a closed case** is checked at once. Only a run created after the finding answers it. If that run cannot
  tell, it is repeated after the delays above. Failures of runs that were created before the finding do not count for them.
- **Spacing and quotas** move a run to a later time and never cancel it.
- **Too few vantage points.** No automatic run starts while fewer are available than have to agree. It could decide nothing, and a new case would use up
  its attempts and become open to attestation without having been looked at. The operator is asked to act. A person may still check again by hand.
- **One thing at a time.** While a run is under way nothing else happens to its case by itself.

## 3. The window of an attempt

- **It ends at the claim plus the window of the snapshot,** and is measured like the interval, on the observations. A clean run whose last
  observation ends exactly then still closes the case, also if its entry is a little later. One that ends later is recorded, and the attempt
  has stalled.
- **An attempt stalls when its window is over and no run is under way.** Its last run is awaited, because its observations may lie inside.
- **It does not stop while the proof is missing.** The window is in the signed snapshot, and a pause would need an event that the format does
  not have.
- **An attempt that can no longer succeed still goes on** until its window ends, because a run can show that the exposure is there.

## 4. When the proof does not hold

- **`watch_suspended` and `watch_resumed` are written for `verifying` and `closed_verified`.** After a claim or a closure the ledger lets a reader expect
  checks, so it has to say when there are none. A `new` case has its `reproduce_status`, and the entries about the domain
  say why. `ARCHITECTURE.md`, section 4, can also be read to ask for an entry there; one lost proof would then write one for every waiting
  case of the domain. **To be confirmed.**
- **A suspension ends with the state in which it was recorded.** If the attempt stalls, no `watch_resumed` follows.
- **After resuming, clean runs still count,** and the next run starts when it was due, or at once. The time without checks counts toward the
  minimum interval, because the closure rule asks only when the first and the last clean run were.
- **`blocked_no_ownership_proof`** is shown only while an automatic attempt waits. Once they are used up, `exhausted` and `partially_observed` stay.

## 5. People

- The reasons for a refusal are those of the contract, in its order. `case_changed` comes directly after `forbidden`: whoever saw an
  old page should hear that, and not that the action is impossible.
- A claim needs no free quota and no vantage point. Its runs start when they can.
- **Check again while a run by hand is under way** is refused with `check_running`. The example `case-check-again.json` said
  `automatic_retries_left`, contrary to the description of the operation, and is corrected.
- A person who started work and has since lost the role is no longer asked to go on; the step is shown for the roles that may.

## 6. What is shown

- **Due date.** From the last reproduction or regression that confirmed the case. A fix that failed does not give more time. If a finding raises the severity, the date
  is counted again from the same confirmation and applies if it is earlier, so a changed policy cannot move it back.
- **Views.** `on_watch` has every `closed_verified` case, also while its watch is suspended. Otherwise it would be in no view but `all`.
- **Ownership in the chain** is `blocked` if the case needs a check and `not_reached` if it needs none.
- **`closesIfNextIsClean`** is false whenever a slow run or clocks that differ by seconds could make it untrue. A run that has taken
  longer than `runAllowance` gets that time again from now on, so nothing is promised in the last two minutes of the window
  or after it.
- **The next check** is shown with its time as soon as the proof is back, also before `watch_resumed` is recorded.
- **Limits** count every applied run of the case, so they rather say too much.
- **The two states of phase 5** have a chain and the next step `nobody`. The reasons `closed_attested` and `risk_accepted` are not in the contract yet. Phase 5
  adds them.

## 7. How this is tested

Tables cover every rule and state. A simulation runs random histories with a fake clock, a late scheduler, wrong and missing observations,
clocks that differ, claims, policy changes, lost proofs and findings. Everything goes to a real ledger, which `pkg/verifier` has to
accept, whole and in parts. After every step the state and what each role sees are compared with what a log of the raw observations
proves. That check shares no code with the rules. The simulation found one fault: a re-check for a finding that arrived directly after
another re-check could start before that one's entry, by a slow clock.

## 8. Open points

- **`internal/policy` accepts policies under which no fix can be verified in practice,** for example an interval of 3,600 s and a window of 3,601 s.
  It should ask for at least five minutes between the two.
- **The examples of the contract show attempts used up after one or two runs.** The number is not part of the contract, so they stay.
- **After a long outage many cases are due at once.** Quotas bound the traffic. Which case goes first is for the scheduler to decide.
