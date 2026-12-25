# Changelog

All notable changes are recorded here. The format follows Keep a Changelog; versions follow Semantic Versioning.

## [Unreleased]

### Changed

- The interface is rebuilt after version 2 of `docs/design/DESIGN.md` (ADR 0019), which the owner approved on a design canvas:
  a side menu and a top bar in place of one bar, cards on a tinted page, colour by tone for states, outcomes and severity, and
  one set of tokens (`web/src/theme.css`, in three tiers) and component classes (`web/src/ui/components.css`) that every screen
  uses, in light and dark. Evidence and Settings have no sub-menus any more: every page is one destination of the side menu.
  Behaviour, keys and addresses are as before, except that the start page is now the Overview. The fixed words (states,
  outcomes, actions) are as before; some notes and descriptions were reworded or added on API keys, People, Organisations, the
  audit log, the policy, Domains and Vantage points.

### Added

- An Overview as the start page of a person who may read cases: four counts that each open the list with the same total, the
  closure pipeline, the cases that need this person first, and the vantage points. "Latest runs" and "Closure by severity"
  follow with the measures of phase 5.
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
- Interface foundation after `docs/design/DESIGN.md`: light and dark theme, own components on the elements of the browser
  instead of Radix, one bar with a command palette and keyboard shortcuts, and a component gallery for tests and reviews.
- The screens of phase 1 after section 7.1 of that document: a start page, signing in directly after setup, what each role
  may do beside the choice, filters that apply at once, a panel for each audit event, and lists whose filters, pages and
  selection are in the address. Signing in no longer loads the whole application. The list of API keys and the audit log show
  how a key begins, so that a leaked one can be found. Some parts of section 7.1 follow in phase 5, because the API has no
  data for them: the sessions of an account with "End session", the last sign-in and the operator in the list of people,
  and removing a person.
