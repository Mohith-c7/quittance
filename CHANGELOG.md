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
- Threat model and binding specifications for the evidence format, the network guard and check recipes.
