# Project status

Last updated: 2026-12-24 05:05 IST

## State

ACTIVE. Design is written and under independent review. No product code exists yet. Nothing is committed yet.

- Product: **Quittance** — evidence-first exposure closure (decision: `docs/decisions/0001-product-idea.md`).
- GitHub: `https://github.com/Mohith-c7/quittance` — created 2026-12-24, visibility verified PRIVATE.
  Local remote `origin` is set. Nothing pushed yet.
- Current step: design review workflow (three independent reviewers: security, evidence-format
  correctness, buildability) is running. Next: apply findings to the documents, first commit, Phase 0.

## Standing rules

- Follow `docs/MASTER_GUIDELINES.md` (owner's instructions) and `AGENTS.md` in full.
- Model rule (owner, 2026-12-24): research and planning on Fable; implementation on Opus (give
  implementation agents model `opus`).
- Do not hallucinate: every market claim traces to `docs/research/`; never claim a command passed
  without running it.
- Phases per `IMPLEMENTATION_PLAN.md`; one reviewed, tested pull request per phase; never a broken `main`.
- Machine limits (measured 2026-12-24): 15.7 GB RAM (3.5–6.4 GB free), 12-thread i5, C: 13.3 GB free,
  D: 114.7 GB free. Docker engine installed but NOT running; no PostgreSQL installed. Keep to two agents
  or fewer when builds/tests run; source `scripts/env.sh` so caches go to `.cache/` on D:.
- Toolchain: Git 2.48, Node 22.24 + pnpm 10.12, Python 3.13, Go 1.27.5, cargo 1.75, GitHub CLI 2.108
  (logged in), Claude Code 2.1.119.
- Usage limits: the research round consumed one whole 5-hour allowance. An in-session hourly resume check
  (minute :17) restarts work after a limit pause; it works only while the app is open and the machine awake.

## Completed

- Research (all in `docs/research/`): ShadowMap and CloudSEK teardowns, open-source building blocks,
  competitor landscape, buyer pain and regulation, frontier whitespace, and adversarial prior-art checks
  for six candidate ideas (A–F).
- Idea decision (ADR 0001) with evidence for and against, and what was rejected and why.
- Product requirements, architecture, implementation plan (seven phases, 0–6).
- Private GitHub repository created and verified; `git init` on `main`; root documents (README, AGENTS,
  CLAUDE, CONTRIBUTING, SECURITY, CHANGELOG, .gitignore); `scripts/env.sh`.

## Phase tracker

| Phase | Name | Status |
|---|---|---|
| — | Design review | in progress |
| 0 | Foundation | not started |
| 1 | Identity and tenancy | not started |
| 2 | Evidence core | not started |
| 3 | Assets, checks and vantage points | not started |
| 4 | Exposure cases | not started |
| 5 | Actions, approvals, evidence packs, metrics | not started |
| 6 | Integration, hardening and release | not started |

## Next steps

1. Read the design-review results; fix the documents for every P0/P1 and sensible P2; record what was
   declined and why in `docs/decisions/0002-design-review.md`.
2. First commit on `main` (documents only), push, confirm the repository is still private.
3. Phase 0 on branch `phase/0-foundation` with an Opus implementation agent, then independent review, QA
   and security review, fixes, local gate (`scripts/check.sh`), pull request, CI, merge.
4. Continue phases 1–6 in order, updating this file after each.
5. Final engineering report and production-readiness checklist.

## Known issues / notes for the owner

- One research agent used this machine's logged-in GitHub CLI for read-only public-repo lookups.
- One research agent made a stray call to the Notion connector with the text "Skip" (no project data sent).
- "Quittance" is a working name; no trademark or domain check has been done. `quittance.dev` appears in
  the evidence format as an identifier string only — the domain is not registered by this project.
- No licence has been chosen for the repository; that is the owner's decision.
