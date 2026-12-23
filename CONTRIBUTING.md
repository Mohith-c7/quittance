# Contributing

All rules for working in this repository — roles, conventions, tests, security, Git — are in `AGENTS.md`.
They apply equally to people and to AI agents.

## Workflow

1. Pick up work from the current phase in `IMPLEMENTATION_PLAN.md`.
2. Branch from `main` as `phase/<n>-<name>` (or `fix/<short-name>` for an isolated fix).
3. Source `scripts/env.sh`, make the change with its tests, and run `scripts/check.sh` until it passes.
4. Open a pull request. It needs an independent review, a green CI run, and the phase acceptance criteria
   checked before it is merged.
5. Update `CHANGELOG.md` and, at phase boundaries, `PROJECT_STATUS.md`.

## Definition of done

- The acceptance criteria for the work are met and demonstrated by tests.
- No failing, skipped or weakened tests; no new linter or vet findings.
- The API contract (`docs/api/openapi.yaml`) and documentation match the behaviour.
- Nothing in the user interface or API is a placeholder.
