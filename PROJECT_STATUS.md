# Project status

Last updated: 2026-12-24 07:10 IST

## State

ACTIVE. Phase 0 is merged to `main` (PR #1, CI green). Four tracks are building in parallel.

- Product: **Quittance** - evidence-first exposure closure (decision: `docs/decisions/0001-product-idea.md`).
- GitHub: `https://github.com/Mohith-c7/quittance` - PRIVATE (re-verified after the phase 0 merge).
- Specs written: evidence, netguard, recipes, finding mapping, threat model.

### Tracks in progress

Each track runs the phase workflow (implement, independent code/QA/security review, fix, verify) in its own
Git worktree. Agents never commit; the orchestrator runs the gate, commits, opens the PR and merges.

| Track | Worktree | Branch | Workflow run id |
|---|---|---|---|
| Phase 1: identity and tenancy | `D:\exposure-platform` | `phase/1-identity` | `wf_e3d22f8c-f78` |
| Phase 2A: evidence core, offline verifier (no database) | `D:\quittance-worktrees\evidence` | `phase/2a-evidence-core` | `wf_3fd3ab8f-dda` |
| Phase 3A: netguard, recipes (no database) | `D:\quittance-worktrees\checks` | `phase/3a-netguard-recipes` | `wf_ca7e6553-950` |
| Phase 7A: container image, deployment docs | `D:\quittance-worktrees\deploy` | `phase/7a-container-deploy` | `wf_f815b944-9fe` |

If a usage limit cuts a run off, resume it with the Workflow tool using its script path and `resumeFromRunId`
(finished agents replay from cache). Do not start a second copy of a track.

## Standing rules

- Follow `docs/MASTER_GUIDELINES.md` (owner's instructions) and `AGENTS.md` in full.
- Model rule (owner, 2026-12-24): research on Fable; building on Opus. The orchestrating session was
  switched to Opus on 2026-12-24, and every agent in workflow `phase-runner-v2` runs on Opus.
- Parallelism (owner, 2026-12-24): use several agents at once, within the machine's memory. At most one
  track may run database or browser tests at a time; check free RAM before adding a track.
- Do not hallucinate: every market claim traces to `docs/research/`; never claim a command passed
  without running it.
- Phases per `IMPLEMENTATION_PLAN.md`; one reviewed, tested pull request per phase; never a broken `main`.
- Machine limits (measured 2026-12-24): 15.7 GB RAM (3.5–6.4 GB free), 12-thread i5, C: 13.3 GB free,
  D: 114.7 GB free. Docker engine installed but NOT running; no PostgreSQL installed. Source
  `scripts/env.sh` so caches go to `.cache/` on D:.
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
| — | Design review | done (ADR 0002) |
| 0 | Foundation | merged (PR #1, CI green) |
| 1 | Identity and tenancy | building |
| 2 | Evidence core | part A building; part B (database ledger, API, screens) waits for 1 and 2A |
| 3 | Assets, checks and vantage points | part A building; part B (domains, jobs, vantage protocol, screens) waits for 2B and 3A |
| 4 | The closure loop - release cut line | not started (mapping spec written) |
| 5 | Breadth | not started |
| 6 | Actions and approvals | not started |
| 7 | Hardening and release | part A (container, deployment docs) building; the rest runs last |

### Phase 0 gate evidence

- `scripts/check.sh` passed for the implementer, an independent verifier and the orchestrator
  (Go format, vet, build with and without the dev tag, tests against real PostgreSQL as the runtime role,
  web typecheck, lint, 15 unit tests, build, and the binary serving the build).
- Independent code review, QA and security review: 21 findings (0 P0, 0 P1, 3 P2, 18 P3); all fixed and
  re-verified by an agent that did not write the fixes.
- CI on Linux passed (Go, web, secret scan).
- Not yet verified: race detector (CGO disabled locally), 375/768 px layout.

### Interface foundation (branch `phase/ui-design-system`): open points for the CTO

Nothing of this is shown in the interface as if it existed. None of it has been decided yet.

- `docs/design/DESIGN.md` 7.1 is not fully met. "Your account" has no list of sessions with "End session", and "People"
  has no operator and no last sign-in, and people can be disabled but not removed. `docs/api/openapi.yaml` offers
  neither the data nor the endpoints. Needed: a phase that adds them, or a written exception.
- `IMPLEMENTATION_PLAN.md` has no section with acceptance criteria for this track.
- The list of API keys no longer shows how a key begins, as DESIGN.md 6.14 demands ("never any part of the secret").
  So an admin cannot match a leaked key to its entry there; the API still returns `prefix`. Needed: a decision of the
  design owner whether that identifier may be shown, or another way to find a key.
- A link to an audit event finds it among the newest 1,000 events and says so if it is not there. An endpoint for one
  event would remove the limit.

## Next steps

1. As each track reports: read its findings, run its gate yourself, commit on its branch, open a PR, wait
   for CI, merge. Suggested order: 1, 2A, 3A, 7A. Rebase is not used; merge `main` into a branch if needed.
2. Phase 2B after 1 and 2A: database-backed ledger, signing-key storage, checkpoints, `quittance key`, ledger screens.
3. Phase 3B after 2B and 3A: policy, domains and DNS proof, vantage protocol, runs/jobs/observations, quorum, screens.
4. Phase 4: the closure loop and the full browser journey (release cut line).
5. Phases 5 and 6 if their gates pass. Add `tls.certificate` and `dns.dangling_cname` to `recipes.md` first.
6. Phase 7: security audit, dependency audit, performance, accessibility and responsive pass, final report.

## Known issues / notes for the owner

- One research agent used this machine's logged-in GitHub CLI for read-only public-repo lookups.
- One research agent made a stray call to the Notion connector with the text "Skip" (no project data sent).
- "Quittance" is a working name; no trademark or domain check has been done. Predicate type
  identifiers use this repository's GitHub URL, so no domain is needed.
- No licence has been chosen for the repository; that is the owner's decision.
