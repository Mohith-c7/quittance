# ADR 0003 — Architecture changes made in phase 0

- Status: Accepted (CTO approved at the phase 0 gate, 2026-12-24)
- Date: 2026-12-24
- Deciders: CTO, Principal Architect
- Input: `docs/architecture/recipes.md`, the implementation of phase 0, and its code and security reviews

`ARCHITECTURE.md` may change only with an ADR. This one records every change made to it in phase 0.

## 1. A timeout counts as `filtered` only after a path control (section 6)

Before: a connect timeout was `not_exposed` (`filtered`) if the job's control step, resolution through the
configured resolver, succeeded. ADR 0002 describes the rule in that form ("a successful control step").

Now: it counts only if another port on the same address answers, or the vantage's operator-configured control
endpoint is reachable. Otherwise the outcome is `inconclusive`.

Why: successful name resolution does not show that packets from the vantage reach the target. A vantage with
working DNS and a broken route would have reported a fix that did not happen. `docs/architecture/recipes.md`,
section 1.2, specifies the control. "Control step" in ADR 0002 and in requirement E4.2 means this path control.

## 2. A group role holds the runtime privileges (section 4)

Migrations grant to `quittance_runtime` (NOLOGIN); the server's login role is a member. Migrations are fixed
files and cannot contain a name chosen by the operator.

Consequence: roles belong to the whole PostgreSQL cluster. Two installations on one cluster would share the
group, and each server role could connect to the other's database. A cluster therefore hosts one installation.
A group role per database was considered; it would need generated SQL in every later migration.

## 3. The start-up check refuses more roles (section 4)

Besides superusers, BYPASSRLS and table owners, the server refuses a role that owns the schema, has REPLICATION,
or belongs to `pg_read_server_files`, `pg_write_server_files` or `pg_execute_server_program`. These reach data
around the permission checks of the database, so row-level security does not contain them.

## 4. The router holds the web fallback (section 7)

Before: "registered method-less on `/`". Such a pattern matches every method, so `POST /api/v1/meta` would get
the web page instead of a 405. The router now calls the fallback itself. Paths below `/healthz` and `/readyz` are
reserved like API paths: a probe of `/readyz/` must not get a 200 with the web page.

## 5. Module list (section 3)

`httpx` has a place in the import order, in the first layer. `internal/testutil/localpg` is listed: it is the
only package that contains the embedded database, and the only part of `testutil` that `quittance dev` uses.
