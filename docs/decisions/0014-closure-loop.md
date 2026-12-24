# ADR 0014 - The closure loop as a whole: scheduler, tests, lab

- Status: Proposed, to be confirmed at the phase 4 gate
- Date: 2026-12-24
- Author: Backend Engineer (reliability), Integration Engineer
- Input: ADR 0010, 0013, 0015 and 0016; `ARCHITECTURE.md` sections 3, 4, 6 and 9; requirements E3, E5 and E7

## 1. The scheduler

- **It has no plan of its own.** What is due follows from times in the database and the clock. A server that starts after a crash at any point
  goes on, because every step (one run, one verdict, one case) is one transaction. Two servers may do the same round: each step is decided under the lock
  of the ledger, and whoever comes second finds nothing to do.
- **The work of a round is bounded for each organisation:** 200 runs concluded, 100 proofs, 100 cases that change and 1,000 that are only looked at.
  A task that takes longer than 30 seconds for one organisation is cut off. What it has done is kept.
- **Nobody waits for ever.** Organisations are visited one after the other. A round that is cut short after five minutes goes on with the organisation
  whose turn it was. Before, it began again with the first, so with enough work the last ones would never have been reached.
- **What fails does not come first again.** A case that cannot be stored is looked at again a minute later, and a run that cannot be concluded does not
  count against the limit. Otherwise a hundred broken ones would keep out all others of the organisation. Both are errors in the log.
- **The order of the tasks is part of the design:** keys of vantage points, runs, proofs, cases. A proof that ends in a round stops the runs of cases in the same
  round, and proofs come first when the quota of runs is short.
- Not chosen: rounds in parallel for several organisations. One round takes milliseconds for an organisation with nothing due, and parallel ones
  would compete with requests for connections to the database.

## 2. Tests of the whole loop

- **Between processes** (`TestTheClosureLoopBetweenProcesses`): the server with the vantage point in it and two `quittance vantage`, as processes, with
  PostgreSQL and fake DNS and targets that change. It has the happy way and the unhappy ones: a fix that is none, a server and a vantage point that are killed, a
  regression, vantage points that disagree, a lost proof, a stalled attempt. `quittance key` and `quittance verify` run as processes too.
- **The processes share a clock that the test moves,** a file with the difference from the real one, so a week passes at once. The commands take the clock,
  the guard and two waiting times as parameters for that reason. In the program they have one value, `realSurroundings`; no environment variable changes them.
- **A soak test** (`TestSoak`): two servers whose clocks differ, four vantage points and two organisations over two months of a fake clock, with random changes of the truth,
  wrong and missing observations, claims, policies, lost proofs, and work that is cut off at random moments. Then the disturbances end, and every case has to
  reach the state that is true. Every ledger has to pass the offline verifier and an audit with rules of its own, which are written from `ARCHITECTURE.md`
  and E5 and E7 and know what the vantage points have really seen. The audit shares no code with the rules that the server and the verifier use.
- It takes about a minute, more on a busy machine: after a minute it ends as soon as a month has passed.
  `QUITTANCE_TEST_SOAK=30m go test ./cmd/quittance -run TestSoak -timeout 60m` goes on with further and larger histories. `QUITTANCE_TEST_SOAK_SEED` begins
  with a seed. A seed repeats the events, but not the order in which two servers get to them.

## 3. Timeouts in tests with fake targets

`TestCertificateBoundaries` failed once because a busy machine did not connect to its own loopback within 400 ms. A connection attempt in
`fakenet` now ignores the deadline of the caller for up to 15 seconds, unless the test has scripted that packets are dropped. Those still run into the
deadline, so the timeout itself is tested as before. The default limits for the later steps are longer; a test in which such a step has to run out sets its own.

## 4. The lab of `quittance dev`

- **The problem.** Nobody could try the loop on their own machine: it needs a domain with a DNS proof and a public target.
- **`QUITTANCE_DEV_LAB_DOMAIN`** starts a name server for one domain on loopback. Its records are in a file that the developer edits. Targets are whatever the
  developer runs. Nothing is prepared, simulated or answered on the developer's behalf. `docs/development/try-the-loop.md` goes through it.
- **This changes ADR 0010, item 16,** which says that the policy is always `Strict`. With the lab the vantage point inside the server has the policy `Development` of
  `docs/architecture/netguard.md`, which permits loopback and private networks. Every observation carries `netguard: relaxed`, on the ledger and in
  packs, and `quittance verify` warns. The start of the server does too. Without the variable, and in every other command, the policy stays `Strict`.
- **It is not in the production binary.** `internal/testutil/devlab` can be imported only behind the build tag `dev`; a test of the imports enforces that.
- The lab asks only its own name server, which refuses every other name, so a relaxed vantage point cannot be pointed at a host outside it by its name. The zone can
  name addresses of the private network; whoever can edit the file could reach them anyway.
