# Project status

Last updated: 2026-12-24 09:45 IST

## State

ACTIVE. Merged to `main`: phase 0 (PR #1), phase 7A container (PR #2), phase 3A network guard and recipes (PR #3).
Phase 2A (evidence format and offline verifier) is merged too (PR #4). Phase 5A (two more checks) is merged (PR #5). Phase 4A (findings intake, stricter verifier) is merged (PR #6).

- Product: **Quittance** - evidence-first exposure closure (`docs/decisions/0001-product-idea.md`).
- GitHub: `https://github.com/Mohith-c7/quittance` - PRIVATE (re-verified after each merge).
- The interface design is binding: `docs/design/DESIGN.md` on branch `phase/ui-design-system` (ADR 0007). The owner wants the
  interface to look and work better than ShadowMap and CloudSEK.

### Tracks in progress

Each track runs a workflow (implement, independent code/QA/security review, fix, verify) in its own Git worktree, all on
Opus. Agents never commit; the orchestrator runs the gate, commits, opens the PR and merges.

| Track | Worktree | Branch | Workflow run id | Script |
|---|---|---|---|---|
| Phase 1 follow-up (sessions per organisation, leftovers, deployment docs, faster gate) | `D:\exposure-platform` | `phase/1-identity` | `wf_49e6ec18-7d2` | `focused-fix.js` |
| Phase 3B: domains, vantage points, runs, quorum (server) | `D:\quittance-worktrees\evidence` | `phase/3b-vantage` (contains 1, 2B, main, contracts) | `wf_b63a5e23-5ba` | `phase-3b.js` |
| Phase 4B1: evidence packs, pure decisions of a case | `D:\quittance-worktrees\checks` | `phase/4b-packs-views` (contains 1, 2B, 4A) | newest run of `phase-runner-v3.js` | `phase-runner-v3.js` |
| Interface foundation and phase 1 screens | `D:\quittance-worktrees\design` | `phase/ui-design-system` (contains 1) | `wf_4237f23d-78d` | `phase-runner-v3.js` |
| Screens for phases 2 to 4, against the API contract | `D:\quittance-worktrees\screens` | `phase/screens-3-4` | newest run of `phase-runner-v3.js` | `phase-runner-v3.js` |

The branch `phase/screens-3-4` starts from local snapshots (tags `local/design-snapshot`, `local/screens-base`) and must never be pushed. When
the interface branch is merged, take `git diff local/screens-base phase/screens-3-4` and apply it to a new branch from `main`. The contract for
phases 3B and 4 is on branch `phase/api-contracts` (ADR 0012); the server for them must follow it.

Scripts are in `D:\exposure-platform\.cache\`. If a usage limit cuts a run off, resume it with the Workflow tool
(`scriptPath` and `resumeFromRunId`); do not start a second copy.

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
| 1 | Identity and tenancy | committed on its branch, gate passed; follow-up changes in progress, then PR |
| 2 | Evidence core | part A merged; part B (ledger, keys, policy, API) done and committed on `phase/2b-ledger`, its PR waits for phase 1; screens building |
| 3 | Assets, checks and vantage points | part A merged; part B (domains, jobs, vantage protocol) building, screens building beside it |
| 4 | The closure loop - release cut line | part A (findings intake) merged; part B (cases, scheduler, packs) waits for 3B |
| 5 | Breadth | part A (two recipes) merged; the rest waits for 4 |
| 6 | Actions and approvals | not started |
| 7 | Hardening and release | part A (container, deployment docs) merged; the rest runs last |

### Phase 0 gate evidence

- `scripts/check.sh` passed for the implementer, an independent verifier and the orchestrator
  (Go format, vet, build with and without the dev tag, tests against real PostgreSQL as the runtime role,
  web typecheck, lint, 15 unit tests, build, and the binary serving the build).
- Independent code review, QA and security review: 21 findings (0 P0, 0 P1, 3 P2, 18 P3); all fixed and
  re-verified by an agent that did not write the fixes.
- CI on Linux passed (Go, web, secret scan).
- Not yet verified: race detector (CGO disabled locally), 375/768 px layout.

### Interface foundation (branch `phase/ui-design-system`): open point

- A link to an audit event finds it among the newest 1,000 events and says so if it is not there. An endpoint for one
  event would remove the limit. Not decided yet.

The CTO has decided the other points: see "Decisions after the first screens" in ADR 0007, and the interface track and phase 5
in `IMPLEMENTATION_PLAN.md`.

## Next steps

0. After every merge, check the CI run of `main` itself, not only that of the pull request.
1. Commit the phase 1 follow-up, open its PR, merge.
2. As each track reports: read its findings, run its gate yourself, commit, merge `main` into it, PR, CI, merge.
3. Phase 3B after 2B (brief ready in `.cache/args-3b.json`; branch `phase/3b-vantage` in the evidence worktree): domains and DNS proof, vantage protocol, runs/jobs/observations, quorum, quotas; then screens for the ledger,
   keys, policy, domains and vantage points on the new interface. Server obligations: ADR 0005 section 6, ADR 0006.
4. Phase 4: the closure loop, the next step computed by the server (ADR 0007), packs, the full browser journey (cut line).
5. Phases 5 and 6 side by side if their gates pass.
6. Phase 7: security audit, dependency audit, performance, accessibility and responsive pass, design review of every screen with
   section 10 of `DESIGN.md`, final report.

## Known issues / notes for the owner

- One research agent used this machine's logged-in GitHub CLI for read-only public-repo lookups.
- One research agent made a stray call to the Notion connector with the text "Skip" (no project data sent).
- "Quittance" is a working name; no trademark or domain check has been done. Predicate type
  identifiers use this repository's GitHub URL, so no domain is needed.
- No licence has been chosen for the repository; that is the owner's decision.
