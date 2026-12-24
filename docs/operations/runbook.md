# Operations runbook

For the person who runs an installation. Installing, upgrading, backup and restore are in
`docs/deployment/self-hosting.md`; the database roles are in `docs/deployment/database.md`.

**How this was verified.** The responses, log lines and error messages below were produced on 2026-12-24 with a
production binary on Windows and PostgreSQL 16.15, unless a line says otherwise; the text that the operating
system adds to connection errors differs on Linux. The `docker compose` commands had not been run when this was
written, because the development machine has no Docker engine; `.github/workflows/container.yml` runs the stack, and with
it the setup, signing in, a restart, `reset-password`, backup and restore. What is said below about users, sessions and
the setup is covered by the Go tests of `cmd/quittance`.

The parts about the master key and the ledger were checked with the Go tests of `cmd/quittance`, and the removal of packs with
one of `internal/store`, not by hand.

The parts about vantage points were checked with the Go tests of `internal/vantage` and `cmd/quittance`, in which a server and three vantage points run as processes.

The part about the closure loop was checked with the Go tests of `internal/scheduler`, `internal/checks` and `cmd/quittance`, two of which kill or cut off servers in the middle of their work.

**Not yet built:** metrics, tracing, alerts, scheduled backups, email. The health endpoints, the log, the audit log and the
list of vantage points are the only sources of information.

`docker compose` commands are run in the `deploy` directory.

## Health endpoints

Neither needs authentication.

| Endpoint | Question | Use it for |
|---|---|---|
| `GET /healthz` | Is the process alive? Checks nothing else | Deciding whether to restart the server |
| `GET /readyz` | Can it serve requests? | Load balancers, alerts, checking an upgrade |

`/healthz` answers `200 {"status":"ok"}`. No answer means that the process is not running, hangs, or cannot be
reached. It stays `200` while the database is down, on purpose: a restart would not help.

`/readyz` answers `200` with `{"status":"ready","checks":{"database":"ok","migrations":"ok","role":"ok"}}`, or
`503` with `"status":"not_ready"`. The checks run in this order and stop at the first failure; the rest are
`not_checked`. They have 3 seconds in total. The reason is not in the response but in the log, in a record
`readiness check failed` with `check` and `error`.

| Failed check | Meaning | What to do |
|---|---|---|
| `database` | PostgreSQL does not answer, or refuses the connection | Is PostgreSQL running and reachable? Has the password changed? The server recovers by itself when the database is back |
| `migrations` | The schema is not the one this version expects | `N migrations have not been applied` or `relation "public.schema_migrations" does not exist`: run `quittance migrate`. `which this version of quittance does not know`: the database belongs to a newer version; run that one or restore a backup. `was changed after it was applied`: the binary is not from the same history as the database; do not edit `schema_migrations`, find the right binary. `the ledgers are still being prepared`: the server is checking the ledger keys after the migrations; wait. `ledger of organisation ...`: see "The server refuses to start: the master key" below. Until this check passes for the first time the API answers `503` with the code `not_ready` |
| `role` | The database role became too powerful after the server started | Undo the change to the role: see "The server refuses to start: the database role" below. Until then tenant isolation may not hold |

In the compose stack, `docker compose ps` shows the result of `/readyz` as the health of `server-health`. Docker
does not restart anything because of it. The restart policy restarts a server that *exits*.

## Logs

One JSON object per line on standard output: `docker compose logs server`, or `journalctl -u quittance`. Every
record has `time`, `level` (`DEBUG`, `INFO`, `WARN`, `ERROR`) and `msg`. A command that fails also prints one line of
plain text, `quittance <command>: <reason>`, on standard error, so a log parser must tolerate it. The exit code is
1 for a failure and 2 for wrong usage.

Each request gives a record `http request`:

```json
{"time":"2026-12-24T07:31:55.24+05:30","level":"INFO","msg":"http request","request_id":"01a2a5c8-9328-73d5-ae42-b9fe91e1a992","method":"GET","path":"/healthz","route":"GET /healthz","status":200,"bytes":16,"duration_ms":0,"remote_addr":"127.0.0.1:54092","client_ip":"127.0.0.1"}
```

- `request_id` is also in the response header `X-Request-ID`. Ask users for it: it finds the records of their
  request. An id sent by the client is ignored.
- `remote_addr` is the peer, so behind a reverse proxy it is the proxy. `client_ip` is the client if the proxy is in
  `QUITTANCE_TRUSTED_PROXIES`, and otherwise the peer too.
- **One secret is in the log:** `setup_token`, as long as the installation has not been set up. It is of no use afterwards.
- Query strings, headers, bodies, passwords and connection URLs are not logged. A failed connection names the
  database role, the host and the database. Paths and addresses can still be personal data.

Worth an alert: `readiness check failed`, `panic in http handler` (a defect: report it with its `stack`), and any
start-up failure. `QUITTANCE_LOG_LEVEL` sets the level; `warn` hides the request records. The compose file keeps at
most five files of 10 MB for the server and for the database. Send logs elsewhere if you need them longer.

## Start, stop, restart

```sh
docker compose up --detach        # start, or apply changed settings
docker compose restart server
docker compose stop               # stop everything, keep the data
```

On SIGTERM or Ctrl+C the server logs `shutting down`, accepts no new connections, lets running requests finish for
up to 20 seconds, logs `server stopped` and exits with 0. If requests are still running after that it cuts them off
and exits with 1. A supervisor must therefore wait longer than 20 seconds before it kills the process; the compose
file and the example systemd unit wait 30. (Read from the code and covered by the Go tests of `cmd/quittance`;
CI checks the stop of the container.) The vantage point inside the server gives its unfinished checks back, and the next start goes on with them. After a
crash that takes up to 90 seconds longer.

After the host restarts, the server may start before PostgreSQL. It then exits after a failed connection and the
restart policy tries again until the database answers.

## People and access

| Task | How |
|---|---|
| Set up a new installation | "First sign-in" in `docs/deployment/self-hosting.md` |
| Somebody lost their password, also the only admin | `docker compose exec server /quittance reset-password person@example.com`, or the command without containers in "Lost password" of `docs/deployment/self-hosting.md`. It ends all their sessions |
| Somebody leaves one organisation | An admin disables them under "People". Their sessions in that organisation end; those in others continue. API keys that they created keep working until an admin revokes them |
| An account is no longer trusted, or somebody leaves altogether | Lock them out of the installation: `docs/deployment/database.md`, "Tasks that have no endpoint" |
| Sign everybody out | As superuser `delete from sessions;`. Nobody loses more than their session |
| See who did what | The audit log in the web application. Events that belong to no organisation, such as sign-ins with unknown addresses, only in the database: `docs/deployment/database.md` |

A session ends after 30 minutes without use and at the latest after 12 hours. `QUITTANCE_SESSION_IDLE_TIMEOUT` and
`QUITTANCE_SESSION_ABSOLUTE_TIMEOUT` change that. Sessions are in the database, so a restart ends none.

## Common failures

| Symptom | Cause | Fix |
|---|---|---|
| Compose: `required variable ... is missing a value` | `deploy/.env` is missing or incomplete, or the command was run in another directory. `down` and `ps` need the file too | Fill in the file; run the command in `deploy` |
| `bootstrap: OWNER_PASSWORD is empty or has characters other than ...` | A password cannot be put into a URL as it is | Use `openssl rand -hex 32` |
| `bootstrap: the owner and the runtime role must not have the same password` | The same value twice in `deploy/.env` | Use two values |
| `bootstrap: the superuser must not have the same password as the owner or the runtime role` | The superuser password is used twice in `deploy/.env` | Change the owner or runtime password. To change the superuser's, see "Change a password" |
| `bootstrap` cannot read `/bootstrap-roles.sh` (expected, not reproduced) | The source was cloned with a strict umask and the container user may not read the file | `chmod 644 deploy/bootstrap-roles.sh` |
| `bootstrap`: password authentication failed for user "postgres" | `QUITTANCE_DB_SUPERUSER_PASSWORD` was changed after the database was created | Put the old value back, or change the role as described below |
| `role quittance_runtime does not exist` during `migrate` | The roles were not created | `docs/deployment/database.md`, step 1 |
| `QUITTANCE_DATABASE_URL is required`, or the same for `QUITTANCE_MIGRATE_DATABASE_URL` | The variable did not reach the process | Check the environment file of the service |
| `reach database: failed to connect ...` and exit | The database is down, or the host, port or network is wrong | Start or fix it; the process manager restarts the server |
| `password authentication failed for user "quittance_app"` | The password in the URL is not the one in the database | Set it again: next section |
| `listen: listen tcp ...: bind: ...` | Another process uses the port | Free it, or change `QUITTANCE_LISTEN_ADDR`; in the stack `QUITTANCE_HTTP_PORT` |
| Warning `not ready to serve` at start, and `/readyz` is 503 | Migrations are missing | `quittance migrate`; no restart is needed. The server then checks the master key, and stops with `refusing to go on` if it is wrong |
| Warning `the connection to the database can be unencrypted` | `sslmode` allows plain text to another host | Expected in the compose stack. Otherwise set `sslmode=verify-full` |
| The page asks for a setup token | Nobody has set the installation up, or the server uses another, empty database | "First sign-in" in the guide. If it was set up before, check `QUITTANCE_DATABASE_URL` and the volume before you do anything |
| No `setup_token` in the log | The setup is done; or `QUITTANCE_SETUP_TOKEN` is set, which the log says; or `QUITTANCE_LOG_LEVEL=error` | Use the chosen token, or set the level to `warn` and restart |
| `The setup token is wrong` although it is from the log | The server has been restarted since and has logged another one | Take the last one |
| `QUITTANCE_SETUP_TOKEN must have at least 32 characters` and exit | The chosen token is too short | `openssl rand -hex 32` |
| Signing in seems to work, but the sign-in page comes back | The browser refuses the `Secure` cookie, because the page was opened over plain HTTP | Use the HTTPS address of the proxy |
| `cross_origin_request` when signing in or changing something | The browser sends no `Sec-Fetch-Site`, because it is old or the page was opened over plain HTTP, and the proxy does not pass the `Host` header | Use HTTPS; `proxy_set_header Host $host;` in nginx |
| `Too many attempts` for people who have not tried | They share one limit, because `QUITTANCE_TRUSTED_PROXIES` is not set or wrong. If it concerns one person: somebody is trying their address, see `session.sign_in_failed` in the audit log | "The address of the client" in the guide. The limits are in memory: they refill by themselves, and a restart resets them |
| Answers 503 with the code `busy` | Many requests of one organisation want to change something at the same time, or a large file is being stored | Repeat the request after the seconds in `Retry-After`. If it goes on, look for a program that sends too many |
| `/` answers 503 while `/readyz` is 200 | The binary was compiled without the web application | Build `web/` before the binary |

| `QUITTANCE_DNS_RESOLVERS is required` | The server has a vantage point inside it, which needs resolvers | Name one to four. `.env.example` says which are suitable |

### The server refuses to start: the master key

| Message | Cause | Fix |
|---|---|---|
| `QUITTANCE_MASTER_KEY or QUITTANCE_MASTER_KEY_FILE is required` | Neither variable reached the process | Set one of them. For a new installation make a key first; for an existing one find the old key |
| `only one of QUITTANCE_MASTER_KEY and QUITTANCE_MASTER_KEY_FILE may be set` | Both are set | Remove one |
| `QUITTANCE_MASTER_KEY_FILE: cannot use the file that it names (value not shown)` | There is no such file, or the server may not read it. The value is not repeated, because it could be the key itself | Put the path of the file there. If it was the key, move it to `QUITTANCE_MASTER_KEY` |
| `... it must be 32 random bytes in base64` | The value is cut off, or is something else | Compare it with your copy. It has 44 characters |
| `refusing to start: ledger of organisation "...": this is not the master key that the installation has used so far` | The key belongs to another installation, or was made anew | Put the old key back. **Do not make a new one:** it cannot open anything |
| `... the value is damaged or belongs to another location` | The row of the ledger key in the database was changed | Treat it as tampering or a failing disk. Restore `signing_keys` from a backup |
| `... the ledger and its keys do not fit together: ...` | Rows of `signing_keys` or `ledger_entries` were added, changed or removed. `quittance key` and the list of keys fail with the same message | The same. Do not pass on a fingerprint of this organisation until it is resolved |
| `a stored checkpoint is not valid and is not given out` (an error in the log; the server runs) | Somebody wrote to `ledger_checkpoints` | Treat it as tampering. The server has issued another checkpoint instead |

If the server started before the migrations were applied, it finds these faults later and stops with `refusing to go on:`
instead of `refusing to start:`.

### The server refuses to start: the database role

```
quittance server: refusing to start: database role "quittance_owner" must not be used by the server: it owns or can assume ownership of tables in the application schema, and it owns ...
```

This is a safety check, not a fault. Isolation between organisations relies on row-level security, which does not
bind such a role. Production binaries have no switch that turns the check off.

- The role is `quittance_owner` or a superuser: the wrong URL is in `QUITTANCE_DATABASE_URL`. Use `quittance_app`.
- The role is `quittance_app`: somebody gave it more rights. Take them away, for example with
  `revoke quittance_owner from quittance_app` or `alter role quittance_app nosuperuser nobypassrls noreplication`.
  Do not make the server use another powerful role instead.

## Change a password

Owner and runtime role, with containers: change the value in `deploy/.env` and run `docker compose up --detach`. The
bootstrap step sets the new password and the server is recreated with it. Without containers: `\password
quittance_app` in `psql` as superuser, then change the environment file and restart the server.

Superuser, with containers: run `docker compose exec database psql --username=postgres --command='\password'`, enter
the new password, put the same value into `deploy/.env` and run `docker compose up --detach`.

## The master key

It encrypts the private key of every ledger. `openssl rand -base64 32` makes one; do that once, before the first start.

**Keep at least one copy outside the machine**, for example in the password manager of your organisation or printed in a
safe, and never together with the database backups: whoever has both can write a false ledger that verifies.

**If it is lost,** nobody can recover it, and this version has no way to go on without it:

- No organisation can add another ledger entry. The server does not even start.
- What is recorded is not lost. Entries, checkpoints and fingerprints are not encrypted, and packs that were made before
  can be verified as ever. `quittance key <organisation>` works without the master key.
- Rotating the ledger key does not help, because the old key has to sign the rotation. The organisation has to start again
  in a new installation, with a new ledger and a new fingerprint, and tell those who verify its packs.

**If somebody else has it** and has also seen the database or a backup, they have the ledger keys that were current then.
Take the database access away first, then replace the ledger key of every organisation. That protects only what comes
after, and only from somebody who cannot read the database again. This version cannot change the master key itself.

## Ledger keys

`quittance key <organisation>` prints the fingerprints of an organisation, given its slug. Run it with the environment of the
server. With containers: `docker compose run --rm --no-deps server key <organisation>`. The API gives the same at
`/api/v1/ledger/keys`. Pass a fingerprint to those who verify evidence by a way that they trust, not with the evidence.

An admin replaces the key with `POST /api/v1/ledger/keys`. Fingerprints that were handed out stay valid: the ledger leads
from the old key to the new one. If you replace the key because somebody may have had access to it, **also give the new
fingerprint and a new checkpoint to everybody who has the old fingerprint**. Whoever has the old key can make another ledger
that branches off before the rotation, and only the new fingerprint or a checkpoint exposes it. The private part of the old key is erased
from the table. Copies remain in write-ahead logs and backups, and in the table file until PostgreSQL vacuums it;
`vacuum full signing_keys` as a superuser does that at once.

Give a checkpoint (`POST /api/v1/ledger/checkpoints`, then download it) regularly to somebody outside, such as the auditor.
It is the only protection against a ledger that is rewritten by whoever holds the database and the master key.

## Vantage points

`GET /api/v1/vantages` shows them all. `quorum.available` counts those that report and whose clock is right; with fewer than `quorum.m` every verdict is `inconclusive`. An operator, in a session, adds one with a
token (`docs/deployment/self-hosting.md`) and revokes one with `DELETE /api/v1/vantages/{id}`.

| What you see | Cause | Fix |
|---|---|---|
| State `not_reporting` | No report for 70 seconds: the program or its machine is down, or it does not reach the server | Look at its log. It tries again by itself, at least every 25 seconds |
| Clock `out_of_bounds`; its log says `the clock differs too much from that of the server` | More than 2 seconds of difference | Synchronise both clocks (NTP). It gets work again with the next report. Runs do not wait for it longer than about a minute |
| Its log: `the server cannot be asked for work`, with `503 not_ready` | The server waits for its migrations | See `/readyz` |
| The same with `does not come from a Quittance server` | A proxy answers in place of the server | Let `/vantage/v1/` through |
| It ends: `the server does not accept vantage point ... any more` | It was revoked, or the server has another database, for example after a restore | Delete the state file and enrol again with a new token |
| It ends: `the server does not accept the enrolment token` | The token is unknown, used or older than an hour. If its name is in the list, an earlier answer was lost | Revoke the one in the list, make a new token |
| It ends: `the state file has the mode ...` | Others can read its private key | `chmod 600`. If somebody may have read it, revoke the vantage point |
| `429` while enrolling many from one address | Ten attempts at once and one every 6 seconds are admitted, and each enrolment is two | Wait. The program does |
| Server log: `an observation was refused` | `code` says why. `lease_expired` and `already_answered` can follow an interruption | Anything else from a vantage point of the same version deserves a look: its machine may have been taken over. Revoke it if in doubt |
| Server log: `an enrolment was refused` | Somebody tried a token that is wrong, used, expired or that of an operator who is locked out; `client_ip` says from where | Harmless in small numbers |
| Server log: `the key of the vantage point inside the server cannot be used` | Its row was changed, or the key was made under another master key | Nothing. It has been replaced by a new one, which every ledger shows. If nobody changed the database on purpose, treat it as tampering |

**If the machine of a vantage point has been taken over, revoke it first.** That works at once, for runs that are under way too, and is recorded on the ledger of every organisation. Verdicts that were recorded before stay as they
are: look at the runs in which it took part, above all those with a policy of 1 of 1. A revoked vantage point does not come back; its machine enrols as a new one.

After a restore of the database, vantage points that enrolled after the backup are unknown to the server and end. Enrol them again.

**If the session or the account of an operator has been taken over,** lock the account or take the operator flag away. That also ends the enrolment tokens that it has made. A new password or the end of its
sessions does not: a token works for up to an hour. Then look at the list for vantage points that nobody knows, and revoke them. To withdraw a single token that has leaked, run this as `quittance_owner`:

```sql
delete from vantage_enrolment_tokens where name = 'vp-frankfurt' and used_at is null;
```

## The size of a ledger

A pack carries the digest of every entry since the first, so an organisation with more than about 1,000,000 ledger entries cannot make packs any more, whatever the period
is. Entries cannot be removed. This statement, run as a superuser, shows how far each organisation is and how much the last 30 days have added:

```sql
select o.slug, max(l.seq) as entries, count(*) filter (where l.recorded_at > now() - interval '30 days') as last_30_days
from public.ledger_entries l join public.organizations o on o.id = l.org_id group by o.slug order by entries desc;
```

If one grows fast, look in the ledger for who causes the entries. A key that does it can be revoked. Otherwise lower the quota of runs in an hour, or make the re-check
interval longer, long before it gets there.

## The closure loop

Every server looks for work every 5 seconds: runs to conclude, proofs of domains to check, cases to check or to move on. What is due is in the database, so nothing is lost
when a server stops or crashes, and several servers may run on one database. After an outage the work that has become due is done at the next rounds, a limited amount for each organisation in each.
Times that have passed meanwhile count: an attempt whose verification window has ended returns to `confirmed`, and a proof whose validity has ended is lost.

`GET /api/v1/cases/{id}` says for each case what happens next (`nextStep`) and what it waits for (`block`). If nothing seems to happen:

| `nextStep.move` | Cause | Fix |
|---|---|---|
| `add_vantage_point` | Fewer vantage points report than the quorum needs | See "Vantage points". Checks start within about a minute after enough report again |
| `prove_domain` | The DNS record is missing, or the domain was removed | Publish the record and ask for a check of the domain. Checks of its cases stop at once when a proof is lost, and go on by themselves when it is back. The timeline shows `watch_suspended` and `watch_resumed` |
| Nothing, and the log has `proofs of domains are due, but the organisation has used up its quota of runs` | More checks are due than `maxRunsPerHour` | Raise it in the policy, or have fewer cases |

| Log | Meaning | What to do |
|---|---|---|
| `scheduled work failed and will be tried again` | `task`, `org_id` and `error` say what. Other work goes on. A case that fails is tried again after a minute | Once, for example while the database restarts: nothing. Again and again for the same case or run: report it |
| The same with `context deadline exceeded` | The task took longer than 30 seconds for this organisation. What it had done is kept, and the next round goes on | Look for a slow database, or somebody who uploads very large files |
| `a round of scheduled work failed` | The database cannot be reached, or a round took longer than 5 minutes. The next one goes on with the organisation whose turn it was | See `/readyz` |

## Evidence packs

Every pack that is made stays in the database: up to 64 MiB each, and at most 512 MiB and one pack more in 24 hours for each
organisation. The application cannot delete them, so watch the disk. In `psql`, connected to the database as superuser, this
shows how much they take:

```sql
select o.slug, count(*) as packs, pg_size_pretty(sum(octet_length(p.content))) as size, min(p.created_at) as oldest
from packs p join organizations o on o.id = p.org_id group by o.slug order by sum(octet_length(p.content)) desc;
```

Ask the organisation before you remove packs. Copies that were handed out can still be verified, and a new pack can be made
for the same period, but it is another file with another digest. The table refuses deletions, so the trigger has to be off
for the length of one transaction. Requests for packs wait meanwhile.

```sql
begin;
alter table packs disable trigger reject_update_delete;
delete from packs where org_id = (select id from organizations where slug = 'example') and created_at < now() - interval '1 year';
alter table packs enable trigger reject_update_delete;
commit;
```

PostgreSQL uses the space again after its next vacuum. `vacuum full packs` gives it back to the operating system, and needs
as much free space as the packs that remain. The audit log keeps who made and downloaded a pack, and its digest.

| Code | Meaning | What to do |
|---|---|---|
| `packs_busy` | Others were making packs for two minutes. The server works on one at a time | Try again. If it happens often, ask who makes packs, and how large: `http request` records with the route `POST /api/v1/packs` |
| `pack_quota_exceeded` | The organisation has stored 512 MiB of packs within 24 hours | Usually a program that makes too many. The audit log names the API key; an admin can revoke it. The quota comes back by itself |

An error `download of a pack was cut off` with `was changed after it was verified`, or `does not verify` in a failed
download, means that the row in the table `packs` is not what the server stored. Treat it as tampering or a failing disk.

## The clock

Keep the clock of the host synchronised (NTP). Vantage points need that too: see above. The time of ledger entries never decreases. If the clock was ahead for a while and
has been corrected, new entries get the time of the last one until the clock has caught up, and the log has the warning
`the clock of this machine is behind the last ledger entry`.

## What to back up

| What | Why |
|---|---|
| The database `quittance`, dumped as superuser | All data of the application |
| The master key, apart from the database | It cannot be replaced: see above |
| `deploy/.env`, or the files in `/etc/quittance` | Passwords, and the master key. The passwords can be replaced, but a restore is faster with them |
| The source version or image that was running, and your changes to `compose.yaml` | A dump fits the version that made it, or a later one |
| Configuration and certificates of the reverse proxy | Not part of Quittance |

The server keeps no files of its own.
