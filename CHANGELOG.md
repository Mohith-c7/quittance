# Changelog

All notable changes are recorded here. The format follows Keep a Changelog; versions follow Semantic Versioning.

## [Unreleased]

### Added

- Product decision record, requirements, architecture and phased implementation plan.
- Market and prior-art research in `docs/research/`.
- Phase 0 foundation: Go binary (`server`, `migrate`, `version`; `dev` behind a build tag), environment
  configuration, HTTP layer with problem+json errors and security headers, PostgreSQL store with separate
  owner and runtime roles, forced row-level-security context handling, forward-only checksummed
  migrations, a start-up check that refuses privileged database roles, health and metadata endpoints with
  an OpenAPI contract test, an embedded React web shell, the local gate (`scripts/check.sh`) and CI.
- Phase 1 identity and tenancy: first-run setup with a one-time token, sign-in with server-side sessions, organisations,
  members with roles, API keys, an append-only audit log, `quittance reset-password`, and the web application for these.
  A change of role or disabling a member ends the sessions that are active in that organisation only.
- `deploy/compose.yaml` passes the setup token, trusted proxies and session timeouts to the server.
- Threat model and binding specifications for the evidence format, the network guard and check recipes.
