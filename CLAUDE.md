# Quittance

Evidence-first exposure closure platform. Go modular monolith + PostgreSQL + embedded React web app.

Before doing anything, read `AGENTS.md` (binding rules and conventions), then `PROJECT_STATUS.md`,
`IMPLEMENTATION_PLAN.md` and `ARCHITECTURE.md`. The owner's standing instructions are in
`docs/MASTER_GUIDELINES.md`.

Hard rules, in short:

- No fake functionality, no invented facts, no claiming a command passed without running it.
- Never delete or weaken tests, never disable security checks, never commit secrets.
- Stay inside the current phase's scope and the architecture; shared files change minimally.
- This machine is resource-constrained: source `scripts/env.sh`, run heavy commands one at a time, use timeouts.
- Model policy from the owner: implementation work runs on Opus; research and planning on Fable.
