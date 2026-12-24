# ADR 0004 — Architecture changes made in phase 1

- Status: Proposed, except section 1, which the CTO decided before the phase
- Date: 2026-12-24
- Deciders: CTO, Backend Engineer
- Input: the implementation of phase 1 (epic E1)

`ARCHITECTURE.md` may change only with an ADR. This one records every change made to it in phase 1.

## 1. User and membership changes are audit events, not ledger entries (section 11)

Before: section 11 and accepted risk 4 of the threat model said that user creation is on the ledger, so an admin
who creates a second user to defeat four-eyes approval leaves a trace there.

Now: these changes are recorded in the append-only table `audit_events`. The ledger arrives in phase 2.

Consequence: the trace is weaker than a ledger entry. The server's database role cannot change it, but it is
not signed or chained, so whoever controls the database can change it unnoticed, and it is not part of an
evidence pack.

## 2. More permissions are session-only (section 7)

The architecture names three permissions that no API key may hold: `action.approve`, `case.accept_risk` and
`case.attest_closure`. `member.manage`, `api_key.manage`, `organization.list` and `organization.create` are now
session-only too.

Why: a key with the role admin could otherwise create a user with the role approver and a password of its choice,
sign in as that user, and hold the three permissions. An admin key can still read members, keys and the audit log.
The operator's permissions concern the installation, and a key belongs to one organisation.

## 3. Disabling concerns the membership (section 4)

A person can belong to several organisations, and an admin of one must not lock them out of the others. So
`memberships` has a `disabled_at`, and that is what an admin sets. Someone without an active membership cannot
sign in, unless they are an operator.

`users.disabled_at` locks a person out of the whole installation. The server obeys it, but nothing in the API sets
it in this phase; `docs/deployment/database.md` gives the SQL. The server's role may not write the column.

A new role or disabling in one organisation ends all sessions of the person, as section 7 requires, so they must
sign in again for their other organisations too. The reviews of phase 1 found that an admin could use this against anyone,
because they could add any account to their organisation. Section 9 prevents that. It remains possible for a person
whom an operator has added to both organisations (accepted risk 11). Ending only the sessions that are active in
the admin's organisation would remove it, and would be safe because the role is read anew for every request, but
it changes the wording of E1.2, so it is **left to the CTO**.

## 4. How the look-up functions pass row-level security (section 4)

The two `SECURITY DEFINER` functions run as the owner of the schema, but FORCE ROW LEVEL SECURITY applies to the
owner as well, so on their own they would find nothing. `memberships` and `api_keys` therefore have a second policy,
for SELECT, for the owner only, and only while the function has set the parameter `app.definer_lookup`. The
runtime role gains nothing by setting the parameter, because the policy does not apply to it. The owner still sees
no rows with an ordinary query.

## 5. Audit events without an organisation (section 4)

A failed sign-in for an unknown address belongs to no organisation. The tenant policy would reject such a row,
because null equals nothing. A second policy lets a transaction without an organisation insert, and only insert,
rows without one. No endpoint shows them; they can be read in the database (`docs/deployment/database.md`).

A failed sign-in for a member is recorded in the organisation the sign-in would have entered. If someone belongs to
several, only that one sees it: one event is written in every case, so the time of the answer does not depend on
the account.

## 6. Session cookie in development (section 7)

With `QUITTANCE_ENV=development`, which `quittance dev` sets, the cookie is called `quittance_session` and has no
`Secure` attribute. Not every browser accepts `Secure` cookies from `http://localhost`. Nothing else can switch this
on: production, which is the default, always uses `__Host-quittance_session` with `Secure`. The two names differ, so
a production server never accepts a development cookie. In development mode the server logs a warning if it
listens on an address that other machines can reach.

## 7. The route table belongs to `auth` (sections 3 and 7)

`auth.Routes` wraps the router of `httpx`. A handler is registered with a pattern and exactly one access: public,
signed in, or one permission. The organisation of a request is part of `auth.Principal`; section 3 had placed it in
`tenancy`, but the guard needs it together with the role, and `tenancy` builds on `auth`.

## 8. The creator of an organisation is its first admin

An organisation without members could not get any, because only its own admin can add them. The operator who creates
one becomes its admin, which the audit log of that organisation shows. They can add another admin, who can then
disable them.

## 9. Only an operator adds an existing account to an organisation (sections 4 and 7)

Before: any admin could add an account by its address alone. An admin of one organisation could create the account for
an address, wait until another organisation added it, and then act there with its role.

Now this needs the new permission `member.add_existing`, which operators hold, besides `member.manage`:

- An admin who is not an operator gets `403`, whether or not the address has an account.
- `users` records who created an account and in which organisation. If that was not the operator, the first request
  is refused with this information, and the operator must repeat it with `confirmAccount` after asking the person.
- An account that still has a temporary password cannot be added, because whoever created it knows the password.

Alternatives: an invitation that the person accepts with a one-time secret is the better protection, since it proves
the consent of the person instead of relying on the operator's judgement. It needs a new table, an endpoint, a page, and
a way to sign in without a membership, which is more than this phase should add. Accounts per organisation would
contradict the model of section 4.

Consequences: an operator who is not an admin of an organisation cannot add an existing account to it. An
address that somebody else has taken must be freed in the database (`docs/deployment/database.md`).

## 10. A lost password is reset on the host (section 1)

`quittance reset-password <email>` sets a new temporary password, prints it, ends the person's sessions and records
`user.password_reset`. Without it an installation whose only admin forgets the password would be lost. It
is not in the API: accounts are shared, so an admin who could reset passwords would control people in other
organisations. Whoever can run it has the database credentials of the server and gains nothing new.

## 11. API keys of people who leave (section 7)

A key still outlives the membership of its creator (see below), but:

- the keys stop working when `users.disabled_at` locks the creator out of the installation, which is what one does with a
  person or an account that is no longer trusted;
- the API returns with each member how many active keys they created, and the web application says so before and after a
  member is disabled or gets another role.

## 12. The licence 0BSD (section 2): awaits the CTO

`tslib`, which the Radix packages need, has the licence 0BSD. It is the ISC licence without its only condition,
but the rule in section 2 and in `AGENTS.md` does not name it. This ADR proposes an exception for `tslib`. The rule
itself has not been changed.

## Decisions within the architecture

- **Failed authentication is recorded, a flood of it is not.** A wrong password at sign-in or when changing the password
  and a wrong setup token are events. Of the attempts that a rate limit refuses, the first after each admitted
  one is recorded, so a limit never causes more events than it admits attempts. Refused attempts at setup are only
  in the access log.

- **`GET /api/v1/meta` stays public and unchanged.** The threat model asked phase 1 to decide again. The version alone
  identifies the release, and with it the source and the Go version, so hiding the other members would gain
  little. See accepted risk 8.
- **An API key stays valid when its creator is disabled.** Keys belong to the organisation; a departure should not stop
  integrations without warning. The list shows the creator, so an admin can revoke the keys. See section 11.
- **Email addresses are ASCII only.** Otherwise upper and lower case would depend on the database's locale, which would
  let one account have several rate-limit buckets, and addresses could look alike.
- **Every use of a password costs a token** of the rate limits, success included, before the password is hashed. At
  most four hashes (46 MiB each) are computed at a time.
