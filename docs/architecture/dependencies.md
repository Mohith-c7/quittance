# Dependencies

Rule: runtime dependencies must be MIT, BSD, Apache-2.0, ISC, 0BSD or MPL-2.0. Prefer the standard library. Add
a row here in the same change that adds a module. Every licence below was read from the licence file of the
exact module version on 2026-12-24.

Toolchain: Go 1.27.5. UUIDs come from the standard library package `uuid`.

## Linked into the production binary

As listed by `go version -m` for a binary built without tags.

| Module | Version | Licence | Used for |
|---|---|---|---|
| `github.com/jackc/pgx/v5` | v5.13.0 | MIT | PostgreSQL driver and pool |
| `github.com/jackc/pgpassfile` | v1.0.0 | MIT | Needed by pgx |
| `github.com/jackc/pgservicefile` | v0.0.0-20240606120523-5a60cdf6a761 | MIT | Needed by pgx |
| `github.com/jackc/puddle/v2` | v2.2.3 | MIT | Needed by pgx (pool) |
| `golang.org/x/crypto` | v0.62.0 | BSD-3-Clause | Password hashing (`argon2`) |
| `golang.org/x/sync` | v0.25.0 | BSD-3-Clause | Needed by puddle |
| `golang.org/x/sys` | v0.51.0 | BSD-3-Clause | Needed by x/crypto (CPU features), miekg/dns and x/net |
| `golang.org/x/text` | v0.45.0 | BSD-3-Clause | Needed by pgx and by `golang.org/x/net/idna` |

Used by the check recipes; linked as soon as a subcommand runs them:

| Module | Version | Licence | Used for |
|---|---|---|---|
| `github.com/miekg/dns` | v1.1.74 | BSD-3-Clause | DNS messages in `internal/recipes/netguard` |
| `golang.org/x/crypto/x509roots/fallback` | v0.0.0-20261222204925-9fdfd382df7f | BSD-3-Clause | Mozilla root certificates (package `bundle`) in netguard; linked on Windows only |
| `golang.org/x/net` | v0.65.0 | BSD-3-Clause | Packages `idna` (host names to A-labels, in `internal/recipes/netguard`) and `publicsuffix` (Public Suffix List, in `internal/recipes`); also needed by miekg/dns on Linux |

## Tests and the `dev` build only

| Module | Version | Licence | Used for |
|---|---|---|---|
| `github.com/fergusstrange/embedded-postgres/v2` | v2.0.1 | MIT | PostgreSQL for tests and `quittance dev` |
| `github.com/getkin/kin-openapi` | v0.154.0 | MIT | Contract tests |
| `github.com/go-openapi/jsonpointer` | v0.22.5 | Apache-2.0 | Needed by kin-openapi |
| `github.com/go-openapi/swag/jsonname` | v0.25.5 | Apache-2.0 | Needed by jsonpointer |
| `github.com/santhosh-tekuri/jsonschema/v6` | v6.0.3 | Apache-2.0 | Needed by kin-openapi (JSON Schema 2020-12) |
| `go.yaml.in/yaml/v4` | v4.0.0 | Apache-2.0 | Needed by kin-openapi |
| `github.com/secure-systems-lab/go-securesystemslib` | v0.11.1 | MIT | Interoperability test: verifies our DSSE envelopes |
| `github.com/in-toto/attestation` | v1.2.0 | Apache-2.0 | Interoperability test: reads and validates our Statements |
| `google.golang.org/protobuf` | v1.36.11 | BSD-3-Clause | Decodes Statements in that test; needed by in-toto/attestation |
| `golang.org/x/crypto` | v0.62.0 | BSD-3-Clause | Needed by go-securesystemslib |
| `golang.org/x/sys` | v0.51.0 | BSD-3-Clause | Needed by x/crypto |

`internal/architecture_test.go` fails if shipped code imports the embedded PostgreSQL. DSSE, the in-toto
Statement, Ed25519, AES-256-GCM and strict JSON decoding (`encoding/json/v2`) use only the standard library.

## Linked into the web application

The browser bundle that `pnpm build` writes and the Go binary embeds. `web/package.json` pins exact versions
and `web/pnpm-lock.yaml` pins everything they need. Licences were read with `pnpm licenses list --prod`.

| Package | Version | Licence | Used for |
|---|---|---|---|
| `react` | 19.3.1 | MIT | User interface |
| `react-dom` | 19.3.1 | MIT | User interface |
| `scheduler` | 0.28.0 | MIT | Needed by react-dom |
| `@tanstack/react-query` | 5.108.9 | MIT | Loading, error and refresh state of API requests |
| `@tanstack/query-core` | 5.108.9 | MIT | Needed by react-query |
| `openapi-fetch` | 0.17.0 | MIT | Typed API client over the types generated from `openapi.yaml` |
| `openapi-typescript-helpers` | 0.1.0 | MIT | Needed by openapi-fetch (types only) |
| `react-router` | 8.5.5 | MIT | Pages and their addresses |
| `cookie-es` | 3.1.1 | MIT | Needed by react-router |
| `@remix-run/route-pattern` | 0.22.1 | MIT | Needed by react-router |
| `@radix-ui/react-dialog` | 1.3.6 | MIT | Dialogs: focus, Escape, hiding the page from screen readers |
| `@radix-ui/react-dropdown-menu` | 2.3.1 | MIT | Menus: focus, arrow keys, position |
| `tailwindcss` | 4.3.5 | MIT | Build tool; its base styles are part of the generated CSS |

The two Radix packages need these. All are MIT except `tslib`, which is 0BSD (ISC without its only
condition; ADR 0004 section 12).

| Packages | Versions |
|---|---|
| `@radix-ui/react-arrow`, `-collection`, `-compose-refs`, `-context`, `-direction` | 1.1.21, 1.2.4, 1.1.7, 1.3.2, 1.2.2 |
| `@radix-ui/react-dismissable-layer`, `-focus-guards`, `-focus-scope`, `-id`, `-menu` | 1.2.5, 1.2.2, 1.3.5, 1.1.7, 2.3.1 |
| `@radix-ui/react-popper`, `-portal`, `-presence`, `-primitive`, `-roving-focus`, `-slot` | 1.5.1, 1.3.1, 1.1.15, 2.2.4, 1.2.6, 1.5.4 |
| `@radix-ui/react-use-callback-ref`, `-use-controllable-state`, `-use-effect-event` | 1.1.7, 1.3.4, 0.0.7 |
| `@radix-ui/react-use-is-hydrated`, `-use-layout-effect`, `-use-size`, `@radix-ui/utils` | 0.1.5, 1.1.6, 1.1.8, 0.0.6 |
| `@floating-ui/core`, `dom`, `react-dom`, `utils` | 1.8.1, 1.8.1, 2.1.10, 0.2.13 |
| `react-remove-scroll`, `react-remove-scroll-bar`, `react-style-singleton`, `get-nonce` | 2.7.2, 2.3.9, 2.2.3, 1.0.1 |
| `use-callback-ref`, `use-sidecar`, `detect-node-es`, `tslib` | 1.3.3, 1.1.3, 1.1.0, 2.9.1 |

## Web build and test tools

Not part of the bundle.

| Package | Version | Licence |
|---|---|---|
| `vite`, `@vitejs/plugin-react`, `@tailwindcss/vite` | 8.4.5, 6.4.0, 4.3.5 | MIT |
| `typescript` | 5.9.3 | Apache-2.0 |
| `openapi-typescript` | 7.13.0 | MIT |
| `eslint`, `@eslint/js`, `typescript-eslint`, `eslint-plugin-react-hooks` | 10.17.0, 10.0.1, 8.77.0, 7.1.1 | MIT |
| `vitest`, `jsdom`, `@testing-library/react`, `@testing-library/dom` | 5.1.2, 31.3.0, 16.3.3, 10.4.2 | MIT |
| `@testing-library/user-event` | 14.6.15 | MIT |
| `@playwright/test` (with `playwright`, `playwright-core`) | 1.66.1 | Apache-2.0 |
| `@axe-core/playwright`, `axe-core` | 4.14.1, 4.14.1 | MPL-2.0 |
| `@types/react`, `@types/react-dom`, `@types/node` | 19.3.4, 19.3.0, 22.20.8 | MIT |

Playwright downloads its build of Chromium into `PLAYWRIGHT_BROWSERS_PATH`. It is not part of any release.

CI also runs `github.com/zricethezav/gitleaks/v8` v8.30.1 (MIT) with `go run`; it is not in `go.mod`.

### Programs that embedded-postgres runs

They are kept in `QUITTANCE_PG_CACHE_DIR`, are never committed and are not part of any release of Quittance.

| Program | Version | Licence | Origin | Integrity |
|---|---|---|---|---|
| PostgreSQL | 16.15 (bundle 16.15.1) | PostgreSQL Licence; notices of bundled libraries are in the bundle | Download from the GitHub releases of `theseus-rs/postgresql-binaries` | SHA-256 pinned in the Go module, which `go.sum` covers |
| embedded-postgres supervisor | v2.0.1 | MIT | Compiled from the source in the Go module by `internal/testutil/localpg` | `go.sum` |

## Container image and compose stack

The image that `Dockerfile` builds contains two files: the binary, with the modules of the first table, and a
bundle of CA certificates. It starts from `scratch`, so it has no base image and no operating system packages.

| Component | Version | Licence | Used for |
|---|---|---|---|
| Mozilla CA certificates | as in the Go build image | MPL-2.0 | `/etc/ssl/certs/ca-certificates.crt` in the image; the only third-party file besides the binary |
| `postgres` (Docker Official Image) | 16.15-bookworm | PostgreSQL Licence; Debian packages under their own licences, including GPL | Database, bootstrap step and health check in `deploy/compose.yaml`; a separate container, not part of our image |
| `golang` (Docker Official Image) | 1.27.5-bookworm | Go: BSD-3-Clause; Debian packages as above | Build stage only |
| `node` (Docker Official Image) | 22.24.0-bookworm-slim | Node.js: MIT; Debian packages as above | Build stage only; its Corepack fetches the pnpm version of `web/package.json` |

All three images are pinned by the digest of their multi-platform index, read from the registry on 2026-12-24.

`scripts/lint-deploy.sh` also runs `github.com/rhysd/actionlint` v1.7.12 (MIT) with `go run`; it is not part of the
product.

## Decisions

- **`github.com/miekg/dns` for messages only.** netguard opens every connection itself and gives it to the
  library's codec, so the library's own client, which dials, is not used. The versions of `golang.org/x/sync`
  and `golang.org/x/text` rose with it, because the module graph asks for them.

- **`golang.org/x/crypto/x509roots/fallback`, package `bundle` only.** The root store of Windows is incomplete by
  design (netguard.md, rule 11). The module has no dependencies and no tagged versions; its certificates are
  generated from the NSS trust store. The parent package is not imported, because it changes the roots of the whole
  process. Update it with every release: its authors ask for that, and `govulncheck` reports outdated versions.

- **TypeScript 5.9.3, not 7.1.2.** openapi-typescript 7.13.0 supports only TypeScript 5, and
  typescript-eslint 8.77.0 only versions below 6.1.
- **openapi-fetch** is the companion of openapi-typescript: it derives request and response types from the
  generated file, so no hand-written client can drift from the contract.
- **Radix without its overlay and modal menus.** Both lock scrolling with `react-remove-scroll`, which adds a
  `<style>` element. The Content-Security-Policy blocks that, and stays as it is. `web/src/ui` draws its own overlay and
  locks scrolling with a rule in the stylesheet. The end-to-end journey fails on any violation of the policy.
- **`ignore ./web/node_modules` in `go.mod`.** An npm package (`flatted`, needed by ESLint) contains Go code
  that `./...` would otherwise build and vet.

- **embedded-postgres v2.0.1, not v1.34.0.** Both can run PostgreSQL 16 on a chosen port with chosen
  directories. v2 can pick a free port itself and retry if it is taken; keeps shared binaries, temporary
  servers and persistent data in separate directories; pins the checksum of the PostgreSQL bundle; stops
  PostgreSQL when the owning process dies; and has no Go dependencies (v1 needs `lib/pq` and `xi2/xz`). Its
  cost is the extra supervisor program. By default the library downloads it and checks it only against a file
  of the same release; we compile it instead, so that nobody who can change that release can run code here.
- **OpenAPI 3.1.** kin-openapi v0.154.0 validates 3.1 documents with a JSON Schema 2020-12 validator. A test
  confirms that it rejects violations of `const`, `enum`, `pattern`, types, bounds, required and
  undocumented properties, content types and required headers, so the fallback to 3.0.3 is not needed.
- **`scratch`, not distroless, as the final base.** `gcr.io/distroless/static-debian13` contains the Debian
  packages `base-files` (GPL-2+) and `netbase` (GPL-2). The binary is static and needs only CA certificates.
- **No separate Dockerfile linter.** CI runs BuildKit's own checks (`docker build --check`), and the rules of this
  project are in `internal/deploy_test.go`. hadolint is GPL-3.0. dockerfile-utils (npm) would run dependencies that
  no lockfile pins.
