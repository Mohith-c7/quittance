# ADR 0013 — Domains, ownership proofs, runs and quorum on the server

- Status: Accepted (CTO, 2026-12-24; proposed by Backend Engineer, phase 3B)
- Date: 2026-12-24
- Input: requirements E3 and E4; ADR 0005 section 6, 0006, 0008, 0009 and 0012; the implementation of `internal/checks`,
  `internal/assets` and `internal/scheduler`

`ARCHITECTURE.md` was changed with this ADR in sections 3, 4 and 6, `evidence-spec.md` in section 4.1 (it now names the two members of
`control` that `recipes.md` already had) and `recipes.md` in sections 5.3 and 8. The numbers below are judgements, not measurements.

## 1. Domains and proofs

1. **Two organisations may claim the same domain.** (ADR 0012, item 6.) Each has its own random value, and a name can have several TXT records, so both can prove
   it, and neither can use, prevent or see the proof of the other. Refusing the second would tell it that another organisation
   uses this installation, and would let anybody block a domain by adding it first. That both are proven is right: both could change the zone.
2. **A proof fails with the third check in a row that finds that the record is not there.** The specifications left the number
   open. One miss can be a zone transfer or a mistake that is being corrected. After a miss the next check is due in an hour, so
   checks of the hosts stop about two hours after the first miss, and within about 26 hours of the removal of the record.
   - Only a verdict `not_exposed` counts. A check that could not tell neither counts nor resets the count.
   - **Hosts are checked only within 48 hours after a check has seen the record,** however long the proof is valid. The policy cannot change this. Without it an
     organisation could lose a domain and go on checking its hosts for up to 90 days, by setting a quorum that nobody can reach, so that no check decides anything. A long lack
     of vantage points has the same effect without intent. 48 hours leave a day for repetitions. The proof itself stays as it is, without an entry, and the next check that sees
     the record renews it. The API shows this as `checksAllowed: false`.
   - The 26 hours are therefore those of an organisation whose quorum can be reached; the limit in every other case is 48 hours after the last success.
   - Ownership checks are judged by the quorum of the policy like all others, because the verifier demands the policy in force in every verdict.
   - A proof ends at its `validUntil` also if the server was not running to say so. The entry `expired` follows when it runs.
3. **Entries.** `issued`, `verified`, `renewed`, `expired`, and `suspended` for a removal. `failed` is written once, with the miss that ends the
   proof. Misses before that, checks that could not tell, and checks of a domain that was never proven have none: nothing
   that others rely on has changed, and a domain that waits for its record would otherwise fill the ledger.
4. **When it is checked.** A valid proof 23 hours after the last success, which leaves an hour for a repetition within the day. A new domain every 15 minutes on the first
   day. Everything else every hour for a week after it was added or last proven, and then every 23 hours. A domain that has not been proven within 30 days
   is checked only when somebody asks: nobody seems to want the proof, and each check costs others something.
5. **Names.** Public suffixes are refused, those of the private section of the list (`github.io`) included, because whoever has such a
   suffix gives the names below it to others. The operator of one cannot add it.
6. **A host name keeps the domain it was added under.** If the organisation later adds a longer domain that also contains it,
   it stays where it is, with the proof that it has. New names go to the longest domain (ADR 0012).
7. **Removal** deletes the domain, its proof and its host names. Runs keep their verdict and lose the reference to the domain. Whoever adds cases has to
   refer to host names by name, or decide otherwise there.
8. **An organisation can have 1,000 domains.** Adding one needs no proof, and an API key can do it, but each costs a permanent entry and repeated checks. The number is fixed and not a quota of the
   policy, because the re-checks of valid proofs are not held up by the quotas (item 17) and need a bound that the organisation cannot move. An admin in a session can
   still write entries without a limit, by adding and removing domains again and again. An API key cannot, because it may not remove any.
9. **Numbers about cases** (`blockedCases`, `openCases`) are 0 and `hostname_in_use` does not occur, because there are no cases yet. Phase 4 has added them (ADR 0016).

## 2. Runs

10. **At most N vantage points get a job.** `evidence-spec.md` allows no more than N observations in a run. First come those that report
   and whose clock is right; among equals the choice changes from run to run. Those that do not report get a job too if there are fewer than N.
11. **`eligibleVantages`** counts the vantage points whose key the ledger of the organisation has as enrolled and which the
    installation has not revoked. The second condition matters while a revocation is written to one ledger after the other. The number can be lower than that of the
    ledger, which the verifier allows, but not higher.
12. **Times of a run.**

    | Constant | Value | Reason |
    |---|---|---|
    | Clock bound | 2 s | Synchronised clocks stay far below it. It includes the time that the report travels |
    | Start delay | 5 s | Between the entry that the run answers and its first job. More than the clock bound, so that a clock that is behind does not date an observation before the entry |
    | Lease | 90 s | A recipe ends after 45 s |
    | Attempts | 3 | |
    | Report interval | 30 s | What the vantage program has to keep. Not reporting is two missing reports with 10 s of room: 70 s |
    | Run | 15 min | Room for jobs that wait because the vantage points are busy. The jobs of silent ones end after 70 s, and so do those of vantage points that have not reported with a right clock for as long: they get no work, so nothing can come from them. One slow report costs nothing, because the offset includes the time that it travels |

13. **A result from the future is refused and can be sent again.** `finishedAt` may not be after the receipt, without any tolerance.
    A vantage point whose clock is ahead within the bound gets `observation_in_future`; the same bytes are accepted a moment later. The vantage
    program has to repeat this one refusal after a short wait.
14. **Acceptance is stricter than verification.** The verifier ignores unknown members. The server refuses an observation that has
    any, or facts outside the bounds of `recipes.md`, a reason that is not in the table of its recipe or does not belong to its outcome, or a resolver that is not an address with a port, because nobody would look at what they contain
    (product rule 7). A newer vantage program that records more therefore needs a newer server first.
15. **The observation is stored before the run is concluded,** in a transaction of its own. If the conclusion fails, for example because the server
    stops, the observation is there and the scheduler concludes the run. A lost answer is no problem either: the same bytes are accepted again.
16. **Servers with different clocks.** If an observation was received by a server whose clock is ahead of that of the server that
    concludes, the conclusion waits until the entry is not older than the observation.
17. **Limits.** The spacing is counted per target, and apart for ownership checks, which ask the name servers and not the host. For them it is at most 15 minutes, also if the policy says a day: the spacing would
    otherwise put off the checks that end a proof. Both quotas of runs count ownership checks too, but the regular checks of valid proofs do not wait for them, because they decide whether the
    organisation may still check the hosts. All other checks of domains wait if a quota is used up. They are tried again every 5 minutes, those first that have waited longest since their last check, and the log says
    so once each time.
18. **Fairness.** The organisations with jobs for a vantage point take turns, the one that it has not worked for the longest first.
19. **`tls.certificate` is offered now.** `internal/checks` refuses results of recipes that depend on the clock when they start more than 5 minutes
    before the lease. That they do not finish long after the receipt follows from item 13.

## 3. Scheduler

20. It has no plan of its own. Every 5 seconds it asks each package, for each organisation, to do what is due by the times in the
    database. Each piece of work is decided again under the lock of the ledger, so two servers do nothing twice. With many
    organisations a round takes longer; this was not measured.
21. A task gets 30 seconds for one organisation, so that one that hangs, for example on a lock that a stuck session holds, does not keep the others waiting. A round gets 5 minutes. If they are not enough, the
    next one goes on where it stopped.

## 4. Contract

22. The ten operations on domains, host names, runs and observations moved to `openapi.yaml` unchanged. The description of `CertificateCheck` no longer
    says that the recipe is not offered. Audit events about domains and host names have the target type `domain`.
23. The operations on vantage points, their protocol and their program came with the next step: ADR 0010.
