# ADR 0012 — API contracts for phases 3B and 4

- Status: Accepted for building, to be confirmed at the phase 4 gate
- Date: 2026-12-24
- Input: requirements E3, E4, E5 (core), E7, E8.1; `ARCHITECTURE.md` sections 4, 6 and 7; `evidence-spec.md` section 4;
  `recipes.md`; `finding-mapping.md` version 1 as merged on 2026-12-24, and ADR 0011; `DESIGN.md` sections 5 to 8 and ADR 0007; ADR 0008

## Decision

**Update, phase 4:** every operation has been built and is in `openapi.yaml`, so the draft is deleted (ADR 0016).

`docs/api/draft-phases-3-4.yaml` was the agreement on domains, vantage points, runs, cases, findings and packs. Server and web
application are built against it at the same time. `docs/api/examples/` has invented answers for the states of each
screen, which web tests use as fixtures (`body` is the answer, `request` the body of the request).

- An operation moves to `openapi.yaml` in the change that builds it. `docs/api/contract_test.go` fails if an operation is in both
  documents, or if a component that is in both differs. The draft ends when it is empty.
- The contract may be changed while it is built, by the change that finds the need, together with the examples.
- The test checks the document, every example against its schema, and what a schema cannot say: times and their order on
  the ledger, ids, verdicts and transitions (these two with `internal/evidence/rules`), and whether a finding can have led to
  the check of its case. It also requires that every reason, cause and recipe that `finding-mapping.md` and `recipes.md` name is in the
  contract, so a branch that adds one there fails until the contract has it.

## What the specifications did not decide

### General

1. **Names of people.** Domains, cases and packs show the display name of a person to every member, never the address. The
   ledger list shows only ids (ADR 0008, section 8), because only admins may list members. Those who work on a case have to know
   whom to ask, and a name gives less away than an address.
2. **Permissions.** Ten new ones, in the table at the beginning of the draft. All roles read; analyst, approver and admin work; packs
   need approver or admin (E8.1). Removing a domain is reserved for admins in a session, because it stops the watch over
   closed cases. API keys may do the rest, claims included: a claim closes nothing.
3. **Audit log.** `AddedAuditAction` lists the new events. Events about cases are on the ledger and are not repeated. The
   `target` of an audit event needs the types `domain`, `vantage` and `pack`.
4. **No percentages, sentences or derived labels.** The server returns codes, numbers and times. The interface has the words.

### Domains

5. **Proof states** are the four of the design. `failing` covers both the time in which misses are counted and the time after
   the proof has failed; `checksAllowed` and `misses` tell them apart. The limit of misses is a number in the answer, so
   the server part decides it.
6. **Two organisations may add the same domain.** Each has its own challenge. Neither learns of the other.
7. **Removing a domain** writes the event `suspended`, stops checks and keeps cases and evidence. Its cases have the ownership
   state `removed`. Adding the domain again gives a new challenge and lifts the block once it is proven.
8. **A host name with a case cannot be removed.** The case and its signed entries are about it.
9. **An ownership run that could not tell** has no ledger entry if it changes nothing, so `entry` is optional there.
   `evidence-spec.md` has only `verified`, `failed` and `renewed` for runs.

### Vantage points

10. **Numbers of checks concern the active organisation only.** Vantage points are shared, and totals would show how busy other
    organisations are.
11. **`quorum.available`** counts those that report and whose clock is within the bound. The interface compares it with `m`.
12. **The name is chosen with the enrolment token**, by the operator and not by the machine. The interface writes the command to
    run; the contract has none. ADR 0010 and `.env.example` have the configuration of `quittance vantage`.
13. **The built-in vantage point cannot be revoked** through the API.

### Runs

14. **The id of an observation is its `jobId`**, which is under the signature.
15. **A result without an outcome** is `waiting`, `no_answer` or `revoked`. The specifications have no words for these.
    They are not outcomes and never count.
16. **`attempt`** numbers the runs of a case for each purpose. The table on the case page groups by it.
17. **Runs that were not applied** (the case had moved on) stay visible with `applied: false` and have no entry.

### Cases

18. **Next step.** The first row that applies. `you` becomes `other` if the caller may not do it.

    | Situation | `nextStep` |
    |---|---|
    | A check is needed and the proof of the domain does not hold | `prove_domain` |
    | A check is needed and fewer than `m` vantage points are available | `add_vantage_point`, for operators |
    | `new`, a run is under way or will start | `check`, `reproduce` |
    | `new`, retries used up | `check_again` |
    | `confirmed` | `claim_fix` |
    | `remediating` | `claim_fix`, for the person who started work; `other` with that person for everybody else |
    | `verifying` | `check`, `verify_fix` |
    | `closed_verified` | `check`, `regression` |
    | `not_reproduced`; `unverifiable` | `nobody`. Phase 5 adds the decisions on an unverifiable case |

    `confirmed` and `remediating` need a check too, because a claim starts one.
19. **`nobody`** is a fourth actor beside the three of ADR 0007. Before phase 5 nobody can do anything about an unverifiable case,
    and the list must not say otherwise. It forms a fourth group at the end.
20. **Starting work** was not in the list of actions, but withdrawing was. Work can only be withdrawn if somebody started it, both
    are in the state machine (E5.4), and without actions it is the only way to `remediating`. "Withdraw" means the work. A
    claimed fix cannot be withdrawn: the state machine has no such transition.
21. **Actions name the `version`** of the case that the person saw, the number of its newest ledger entry, as a policy change
    does. If it is old the answer is `409` `case_changed`.
22. **No note on a claim.** The design offers an optional one. `fix_claimed` has no member for it, and a text that looks like part of
    the signed record without being signed would mislead.
23. **A claim needs a valid proof of the domain.** Otherwise the attempt would only run out of time.
24. **Due dates come with phase 4**, although the plan has them in phase 5: the policy has the days already, and the list, the
    order and the view Overdue need them. They count from the last confirmation. `info` has none.
25. **Owner.** The member exists and is absent for every case until phase 5 brings teams. There is no filter for it and no view
    Unowned before that.
26. **All nine states** are in the enumeration, since the state machine is one piece. Two do not occur before phase 5. Events are
    limited to those of phase 4, because the others have data of their own.
27. **Reasons of `state_changed`.** The specifications name `new_finding` and `verification_stalled`. Added: `work_started`,
    `work_withdrawn`, `still_exposed`; for the watch `no_ownership_proof` and `ownership_proof_restored`.
28. **`partially_observed` and `exhausted`** both mean that no automatic retry is left. The first says that somebody saw the
    exposure in the last run.
29. **Counts** are an operation of their own, so that turning pages does not count again. Views, states and severities ignore
    the filters; groups follow them.
30. **The page of a case** gets the last seven runs, 50 findings and 50 entries in one answer. The rest has lists with cursors.
    Facts and digests are only in `getRun`.
31. **What the evidence cannot show** is a closed list, `EvidenceLimit`. `port_only` carries the rule of `finding-mapping.md`
    that an open port does not confirm the claim about the service. `takeover_not_tested` and `alias_may_be_hidden` say the
    same kind of thing about aliases (`recipes.md`, sections 6 and 6.7).

### Findings

32. **The preview takes the same body as the entry** and returns the reason of a refused target as data, for the hint beside the
    field. The entry itself returns `422` with the field.
33. **An upload is the file itself**, as `application/x-ndjson`, not a form. The name of the file is not sent.
34. **The quota of open cases refuses a file whole.** The closed list of reasons for lines has none for it.
35. **`joined`** includes findings that join a case which an earlier line of the same file opened.

### Packs

36. **A pack is made during the request.** If measurements show that this takes too long, the contract needs a state.
    A period that is too large is refused. Measured on 2026-12-24 with `BenchmarkPack` in `internal/packs` (Core i5-1235U, Windows 11,
    database on the same machine, other work running): a pack of 5,003 entries and 8,568 observations (27 MiB) takes about 10 to
    11 seconds and up to 280 MiB of heap, its download 6 to 7 seconds before the first byte, because the server verifies it
    again. One run near the limit, 11,702 entries and 63 MiB, took 21 to 23 seconds and up to 490 MiB. Hence the limit of 64 MiB, one
    pack at a time for the whole server, and two minutes for the work on it. There is no state for a pack in the making. Others
    cannot append for about 5 to 12 milliseconds, while the state of the pack is fixed.
    The checkpoint is that of `POST /api/v1/ledger/checkpoints`: one from the last minute is used again if the ledger has not grown
    (ADR 0008, section 6).
    - **Turns.** Requests of one organisation wait for each other first, and only one of them among those that wait for the
      server. So the others wait for one pack of an organisation, however many it asks for. A request that has waited for two
      minutes gets `503` `packs_busy`. This still happens to an organisation if five or six others make packs of the largest
      size at that moment.
    - **Sending.** The turn ends before the file is sent, because a client can take minutes. The server then has 256 KiB of it in
      memory and reads the rest from the database part by part. It compares the digest before it sends the last part. A
      client has to take a part within 30 seconds and the file within 10 minutes.
      Measured again on the same machine and day after this change, for 27 MiB: 3.6 seconds and up to 203 MiB of heap before the
      first byte, and 0.7 seconds to send the file to a client on the same machine.
    - **Quota.** An organisation that has stored 512 MiB of packs within 24 hours gets `429` `pack_quota_exceeded` until enough of
      them are a day old. That is eight packs of the largest size. The last one may go beyond the limit, because its size is not
      known before it is made. The number is a judgement.
    - The limits are kept in the memory of one server process, except the quota.
37. **Creating, listing and downloading** need the same permission. A pack cannot be deleted through the API. There is no limit
    on all packs of an organisation: one that has reached it could not answer an auditor until the operator acts. An
    organisation can therefore still fill the disk, but not faster than by 576 MiB a day. This risk is accepted
    (`docs/security/threat-model.md`, section 5); the runbook says how an operator finds and removes old packs.

### Recipes

38. **All four recipes of the mapping are in the contract,** although `IMPLEMENTATION_PLAN.md` lists `tls.certificate` and
    `dns.dangling_cname` under phase 5. Mapping version 1 leads to both, and its code does not start without `dns.dangling_cname`. One
    line of a nuclei file would otherwise give the server a case that it cannot return. `tls.certificate` follows as soon as
    `internal/checks` has the rule of `recipes.md`, section 5.3, which is part of phase 3B. Until then such findings are
    unverifiable with the cause `recipe_not_offered`.
39. **A manual finding whose recipe is not offered** gets `422` and opens no case, as `finding-mapping.md`, section 4.2, recommends.
    No operation lists the recipes that are offered: server and web application are one binary, so the change that offers
    `tls.certificate` also shows its choice in the form.
40. **The detail of a cause** (the parameter that the recipe refused, or the recipe that is not offered) is not in the contract,
    because it is a sentence (4). For a manual finding it is the message of the `422`.
41. **`finding_added` always has its severity.** `evidence-spec.md` makes the member optional only for packs from before it existed.

## Room for phases 5 and 6

Both only add: values to enumerations, members of unions, optional members and operations. Comments in the draft mark the
places. Phase 5: the source `api`, teams, decisions on a case and their events, the attestation of a case that stays `new`
included. Phase 6: the actor of an approval, reasons of actions, and the link `action`, which then shows proposals too.

Server and web application are released as one binary, so only a page that stays open over an update can meet a value that
it does not know. Programs with an API key have to expect new values.

## Consequences for those who build

- **Server.** `openapi.yaml` says that every body is JSON and `httpx` limits bodies to 1 MiB; `uploadNuclei` is the exception to
  both. Next step, groups and counts have to be computed in the database, or the order of pages is wrong.
- **Web.** The client gives up after 10 seconds. An upload (ADR 0011: up to 9 seconds of reading) and a pack need longer.
- **Design.** Section 5.3 has no words yet for `address_family_unavailable`, `too_many_addresses`, `value_published`,
  `value_absent` and `authoritative_disagreement`, nor for `no_answer` and `revoked`. The mockup of the domain proof shows a ledger
  number for a check that could not tell; there is none (9).
  The words for certificates and aliases are in `recipes.md`, section 7.
- **`tcp` findings.** ADR 0011 decided that only templates which claim reachability map to `tcp.port_open`. `exposed-redis` and
  `mongodb-unauth` are unverifiable (`no_mapping`), so no example shows them on a case about a port.
