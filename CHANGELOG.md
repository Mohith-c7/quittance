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
- Interface foundation after `docs/design/DESIGN.md`: light and dark theme, own components on the elements of the browser
  instead of Radix, one bar with a command palette and keyboard shortcuts, and a component gallery for tests and reviews.
- The screens of phase 1 after section 7.1 of that document: a start page, signing in directly after setup, what each role
  may do beside the choice, filters that apply at once, a panel for each audit event, and lists whose filters, pages and
  selection are in the address. Signing in no longer loads the whole application. Two parts of section 7.1 are missing,
  because the API has no data for them: the sessions of an account with "End session", and the last sign-in and the
  operator in the list of people.
