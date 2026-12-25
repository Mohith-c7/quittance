# Quittance

Evidence-first exposure closure.

Quittance takes exposure findings from any source, proves the asset is yours, reproduces the finding from
independent vantage points, drives it to an owner and an approved action, verifies from outside that it is
gone and stays gone, and records every step as signed evidence that can be verified offline by anyone who
holds the organisation's key fingerprint.

> **Status:** under construction. See `PROJECT_STATUS.md` for what works today. Nothing described here
> should be assumed to exist until that file says so.

## Why

Security teams already know about most of the exposures that later hurt them. What fails is the path from
"found" to "provably gone". The reasoning and the evidence behind this product are in
`docs/decisions/0001-product-idea.md`.

## Local development

Prerequisites:

| Tool | Version |
|---|---|
| Go | 1.27.5 |
| Node.js | 22.22.2 or later (CI uses 22.24.0) |
| pnpm | 10.12.4 |
| Bash | Git Bash on Windows |

Docker and an installed PostgreSQL are not needed: tests and `quittance dev` download PostgreSQL 16 the first
time they run. Commands below are for Bash, from the root of the repository.

Load the environment first, in every new shell. It keeps the caches of Go, the embedded PostgreSQL and
Playwright in `.cache/` inside the repository:

```sh
. scripts/env.sh
```

Build the web application, then start everything:

```sh
(cd web && pnpm install --frozen-lockfile && pnpm build)
export QUITTANCE_DNS_RESOLVERS=1.1.1.1,8.8.8.8
go run -tags dev ./cmd/quittance dev
```

The resolvers are for the vantage point that runs inside the server. They see the names that it checks; `.env.example` says which
ones are suitable.

Open <http://127.0.0.1:8080>. The first time it asks for the setup token, which the server has written to its log
as `setup_token`. The setup creates the first organisation and its admin; then sign in. Stop the server with
Ctrl+C. `QUITTANCE_LISTEN_ADDR` changes the address. The database stays in `.cache/embedded-postgres/dev`; delete that
directory to begin with an empty installation, or set `QUITTANCE_DEV_DIR` to use another one.

To try the closure loop on a Windows computer, without a domain, a public target or knowledge of Go, double-click
`try-quittance.cmd` and follow [docs/development/try-the-loop.md](docs/development/try-the-loop.md).

The web application is embedded when the Go binary is compiled, so run `pnpm build` before `go build` or
`go run`, and again after a change. A binary compiled without it works, but answers `/` with a `503` that says
so.

To work on the web application with live reload, keep `quittance dev` running and start Vite in a second
shell. It passes API requests to port 8080. The Content-Security-Policy applies only to pages from the Go
server, so check the built application too. The policy blocks `<style>` elements that a library adds, so
`web/src/ui` builds on the elements of the browser. It needs Chrome or Edge 114, Safari 17 or Firefox 128.

```sh
(cd web && pnpm dev)
```

`docs/design/DESIGN.md` is binding for the interface. The gallery shows every component in its states, with invented
data. It is an application of its own for tests and reviews and is not a part of the product:

```sh
(cd web && pnpm gallery)       # to look at it
(cd web && pnpm test:gallery)  # to test it in Chromium
```

After a failure `web/test-results-gallery` contains a trace of it.

After changing `docs/api/openapi.yaml`, regenerate the API types:

```sh
(cd web && pnpm gen:api)
```

The end-to-end journey runs in Chromium against a real server with an empty database. The script builds what it
tests, and stops and removes everything it started. It downloads the browser the first time:

```sh
bash scripts/e2e.sh
```

The same run opens every screen in every condition, such as loading, empty and failed, with invented answers. To keep a
picture of each view at three sizes in both themes, set `QUITTANCE_E2E_PICTURES` to a directory.

After a failure `web/test-results` contains a trace of it. CI runs the same journey with the production binary and a
PostgreSQL server; the head of the script says how to do that locally.

Run the full gate before proposing a change. It includes that journey and works from any directory. Several checks run at
the same time; after a failure it starts no more, and ends when those that are running have ended:

```sh
bash scripts/check.sh
```

CI runs the same checks and also scans the Git history for secrets. To run that scan locally:

```sh
go run github.com/zricethezav/gitleaks/v8@v8.30.1 git --redact --no-banner .
```

See `docs/deployment/database.md` for the database roles and for running against your own PostgreSQL.

## Documents

| Document | What it is |
|---|---|
| `PROJECT_STATUS.md` | Current state, test results, known defects, next steps |
| `docs/requirements/PRODUCT_REQUIREMENTS.md` | What the product must do, with acceptance criteria |
| `ARCHITECTURE.md` | How it is built |
| `IMPLEMENTATION_PLAN.md` | Phases and gates |
| `AGENTS.md` | Rules for everyone working in this repository |
| `docs/research/` | Market and prior-art research behind the product decision |

## Licence

Not yet decided by the owner. This repository is private and all rights are reserved until a licence is
chosen. The intended open-source parts are the evidence specification and the offline verifier.
