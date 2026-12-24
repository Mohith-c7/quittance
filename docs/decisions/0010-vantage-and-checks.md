# ADR 0010 — Vantage points: enrolment, protocol and program

- Status: Accepted (CTO, 2026-12-24; proposed by Backend Engineer, phase 3B)
- Date: 2026-12-24
- Input: requirements E3 and E4; ADR 0005 section 8, 0008 section 9, 0012 and 0013; the implementation of `internal/vantage`

ADR 0013 has the decisions on domains, runs and quorum. This one has those on vantage points.

## 1. Enrolment

1. **Two requests.** The holder of a token gets a challenge of 32 random bytes and signs it with the new key. The signature covers a fixed text, the
   challenge, the hash of the token and the public key, so it is good for one token and one key and cannot be taken for a signed observation.
   The challenge is kept with the token in the database, so a restart or a second server does no harm. It lasts five minutes, and the last one counts.
2. **A token works once, without exception.** If the answer to the enrolment is lost, the vantage point exists but nobody has its credential. The operator
   revokes it and makes another token; the program says so. Giving the credential out again would make the token work twice.
3. **Refusals do not say** whether a token is unknown, used or expired. The log has the address of whoever tried. Ten attempts at once and then one every
   six seconds are admitted from each address, for both requests together.
4. **A token is good only while the person who made it is an operator** and not locked out of the installation, as with API keys. Otherwise whoever had taken over the session of an operator could
   enrol a vantage point after the account was closed. The name of such a token is free. If the person comes back within the hour, so does the token.
   - The API has no operation that lists or withdraws unused tokens. Ending the sessions of an operator or giving them a new password does not end their tokens: for up to an hour a token that has leaked
     still enrols one vantage point. The runbook has the statement that withdraws one. Every enrolment is on every ledger and in the list, and can be revoked.
5. **The program makes a new key for every attempt to enrol** and writes it to its state file first. If the file cannot be written, the token is still good.

## 2. Keys and ledgers

6. **The table says who may take part, and the ledgers follow it.** A transaction writes to one ledger only (ADR 0008), so a change cannot be on all ledgers at
   once. `vantage.Sync` compares one ledger with the table and records what is missing. It runs after each change, in the transaction that creates an
   organisation, and in every round of the scheduler. No list of outstanding work can therefore get lost in a crash.
   Until a ledger has caught up, `internal/checks` counts only vantage points on which both agree, so a revocation counts at once everywhere.
7. **`ledger.Append` enforces the two obligations of ADR 0008, section 9,** under the lock of the ledger and for every caller: a vantage point has one active key,
   and no key is introduced twice, whatever its role. The table has the same rules for the whole installation (`public_key` is unique, revoked ones included).
8. **A vantage point that is revoked before a ledger knows it** is not recorded there. No entry can rest on it.
9. **The actor is whoever caused the change**, also if the scheduler writes it down: the vantage point for its enrolment, the operator for a revocation, the system for
   the vantage point inside the server. Members of every organisation see the id of the operator, as they do for the genesis entry.
10. **Audit events** are in the log of the organisation in which the operator was working. The other organisations have the ledger.
11. **Time.** With 300 organisations on the development machine an enrolment took 3 to 8 seconds and a round of `Sync` without changes 2 seconds (one measurement each, other work
    running). A request waits at most 5 seconds; the scheduler does the rest.

## 3. The vantage point inside the server

12. **Its private key is in the database, encrypted under the master key,** because the server keeps no files. All servers of an installation are the same vantage point, also after a
    restart. A key made anew at each start would add two entries to every ledger each time.
13. **If the key cannot be opened, the vantage point is replaced** by a new one, with a warning. Unlike a ledger key it holds nothing together. The ledger keys are checked before, so a wrong
    master key still stops the server.
14. It has no credential and cannot be revoked through the API. Its name is `core`.

## 4. The program

15. **One loop for both**, with a `Source` that is either the server over HTTP or `internal/checks` in the same process. It asks for work every 5 seconds, runs up to 4 recipes at once, and goes on
    reporting while all 4 are at work. After a failure it waits from about 1 to 25 seconds, so it reports again within the 70 seconds after which it would count as silent.
    The protocol has no long requests: at this rate polling is simpler and costs one line in the access log each time.
16. **It decides for itself what it does.** Recipe and version must be in its own program, the parameters must pass the recipe's own validation, and netguard judges every address. It signs only observations
    that it has made. A server that has been taken over can still choose which public hosts are checked with these recipes; that is the purpose of the job.
17. **Always the policy `Strict`,** as the task for this step demands, also with `QUITTANCE_ENV=development`. `netguard.md` allows `Development` there. Nothing uses that policy now, so no observation of this version is
    marked as relaxed. (Changed by ADR 0014, section 4, for the lab of `quittance dev`.)
18. **Stopping** ends the recipes and gives their leases back. The lease still counts as one of three attempts, so a job is not handed out for ever. Its number goes with it: a return that comes late does not end a newer lease
    of the same job, which the same vantage point can have, or for the one inside the server another server. Requests that are under way are finished, because one that is cut off could
    have leased a job that nobody knows of.
19. **A result is sent again** until its lease has run out: the same bytes after a failure, and shortly after `observation_in_future` (ADR 0013, item 13). Any other refusal is final.
20. **A revoked vantage point ends** with an error, instead of asking for ever. An answer counts as a revocation only if it is a problem document with the code `unauthenticated`, so a `401` of a proxy does not.
21. **The state file** has the private key and the credential, with mode 0600. The program refuses one that others can read. Windows has no such mode; the file has the permissions of its directory there.

## 5. API

22. The three operations for operators and members moved from the draft to `openapi.yaml` unchanged. Added there: the five operations under `/vantage/v1`, the scheme `vantageCredential`, the target type `vantage` of audit
    events. The order of the list is by name, revoked ones last, and then by id.
23. `auth.Routes` has a new kind of access, the credential of a vantage point. Cookies are ignored on such a route, and an API key is not accepted.
24. `QUITTANCE_DNS_RESOLVERS` is now required by `quittance server` and `quittance dev`. The compose files have a default, which is documented beside it: the operators of these resolvers learn which names are checked.
