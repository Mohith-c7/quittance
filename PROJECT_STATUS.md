# Project status

Last updated: 2026-12-25 18:15 IST

## State

ACTIVE. `main` is a69fdea: pull request #11 is merged, so the first usable version (`try-quittance.cmd`) is on `main`.

Merged pull requests: #1 phase 0, #2 phase 7A container, #3 phase 3A netguard and recipes, #4 phase 2A evidence and verifier, #5 phase 5A two
recipes, #6 phase 4A findings intake, #7 phases 1 and 2B, #8 interface, #9 phase 3B domains and vantage points, #10 phase 4 closure
loop and packs, #11 screens on the real server and the live loop.

- Product: **Quittance** (`docs/decisions/0001-product-idea.md`). GitHub: `https://github.com/Mohith-c7/quittance` - PRIVATE
  (verified again after each merge).
- **Interface, version 2 (ADR 0019).** On 25 December the owner called the built interface "not at all good" and asked for a design on a
  canvas first, after Material Design, Atlassian and current enterprise tools. The canvas (26 boards on shared tokens and components) is
  https://claude.ai/artifact/2DqWrfRJv9ZwwDR9oEQ9Ff . The owner approved it the same day ("Approve, rebuild UI") and asked for the dark theme
  to be built as well. `docs/design/DESIGN.md` is rewritten as version 2 and is binding; the mockups of version 1 are a record only.

### Tracks in progress

| Track | Worktree | Branch | State |
|---|---|---|---|
| Interface rebuild | `D:\quittance-worktrees\screens` | `phase/4-redesign` (from `main`) | built, reviewed and in a pull request (see below) |

- Built by five engineers on Opus (design system, shell, cases and overview, domains and evidence, administration), joined by a sixth
  who updated `web/e2e` and the gallery test and looked at the screens beside their boards. One independent read-only review found no
  security defect, 5 medium and 15 small findings; all are fixed on the branch.
- The design files for the build are in `.cache/redesign/` of that worktree (not committed): `canvas/quittance.css` is the visual
  specification, `canvas/*.dc.html` the boards, `shots/*.png` their renderings, `built/*.png` the built screens at 1440 by 900 px in
  both themes, `e2e/` the same at every width.
- `CHECK_SEQUENTIAL=1 bash scripts/check.sh` passed on 2026-12-25 in 2688 s: Go formatting, vet and builds; the tests of the command
  (583 s, and 112 s with the dev tag) and of all other packages; web typecheck, lint, 701 unit tests in 42 files, 23 gallery tests in a
  browser and 206 tests of the journey in a browser. A second read-only check then confirmed the fourteen review fixes in the code.
- After the gate, four small fixes from that second check went in: entry links in a sentence are underlined, the focus moves into
  the panel when a window becomes narrow under it, tests assert `inert`, and the target-size test exempts only a link that has words
  beside it. On that final tree typecheck, lint, 703 unit tests in 42 files, the build and 23 gallery tests passed; the journey in a
  browser was not run again locally and runs on it in CI.
- The first CI run of pull request 12 failed two of eight checks, both from axe's `target-size` at 375 px. (1) The underline fix had
  also taken the minimum width from entry links in seven places, so "#12 #14" on the ledger were two small targets side by side; the
  lab journey found it. They have their width again and keep the underline (`underlined` on `EntryLink`). (2) In "cases selected" a
  button of the bulk bar lay over a part of a row's "Claim fix": which row lies under a sticky bar depends on the font, so it passed
  on Windows and on `main` by luck. `web/e2e/targets.ts` now looks at such a target once more in the middle of the window and keeps
  the finding unless it has its size there; two gallery tests prove both directions. The lab journey also still expected words
  that the rebuild had moved into a tile.
- After these fixes, run locally on Windows: typecheck, lint, 703 unit tests, the build, 26 gallery tests, `e2e.sh --lab` (passed)
  and `e2e.sh cases` (64 passed). The other browser specs were not run again locally; CI runs all of them on Linux.
- Lesson kept: after any change to a component, run the browser suites that show it before pushing, also for "one line".
- Not run: `test:closure`, `measure:cases`. Not looked at one by one: about half of the dark screens, most error and loading states,
  the lower half of long pages. `edges.spec.ts`, the closure journey and the gallery call axe without the second look of
  `web/e2e/targets.ts`, so a sticky bar can still fail them by the same luck.
- Phase 5B, web side: the other session (`phase/5b-server` in `D:\quittance-worktrees\design`) merges `main` into its branch after this
  merge. The screens of 5B and the web fixes for its contract (`.cache/5b-for-design.md` there) are then built on a branch from
  `phase/5b-server`, so that server and screens reach `main` in one pull request.
- A preview of the older 7170dc4 runs for the owner at http://127.0.0.1:8090 (`D:\quittance-worktrees\evidence\.cache\preview`). Do not delete its data without
  asking the owner. It stops when the app closes.

## Next steps

1. Merge the interface rebuild when its checks are green. Then tell the owner in plain words how to start `try-quittance.cmd` and what is new.
2. Known gap, older than the rebuild: on a phone, Tab can still reach the top bar, the page head and the filters while the panel of a
   case covers the screen (only the list under it is `inert`). Keep Tab inside the panel below 768 px, as `ui/Dialog.tsx` does.
3. Open decision for the owner: ship the fonts Inter and JetBrains Mono (SIL Open Font License 1.1, which `AGENTS.md` does not allow
   today; see `DESIGN.md` 2.2). Until then the system fonts are used.
4. Phase 5B (`.cache/brief-5b.md`): teams, owner rules, risk acceptance, attestation, metrics, the rest of the overview (latest runs,
   closure by severity), and from the interface gate a list of sessions with "End session", last sign-in, operator flag, removing a
   person. Its screens follow `DESIGN.md` version 2. Then phase 6 (`.cache/brief-6.md`): connectors, approvals.
5. Phase 7: security audit against the threat model, `govulncheck` and `pnpm audit`, performance, accessibility and responsive pass, design
   review of every screen with section 10 of `DESIGN.md`, CHANGELOG, release notes, final report (section 12 of the master guidelines).

Helpers: `python -I .cache/summarise.py <task output>` (phase runs), `.cache/summarise-fix.py` (focused fixes), `.cache/lasts.py <agent jsonl> <n>`.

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
| 1 | Identity and tenancy | merged (PR #7) |
| 2 | Evidence core | merged (PR #4, #7); screens on `phase/4-screens` |
| 3 | Assets, checks and vantage points | merged (PR #3, #9); screens on `phase/4-screens` |
| 4 | The closure loop - release cut line | merged (PR #6, #10, #11); interface version 2 being built on `phase/4-redesign` |
| 5 | Breadth | part A (two recipes) merged; the rest is planned, not started |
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

## Usage budget (read this before starting anything)

On 25 December at 13:25 IST the usage meter (`get_usage`) showed 0 % used on the 5-hour limit and on both weekly limits, on the Team plan;
the weekly limits reset on 30 December, 09:30 IST. The figures of the night before (84 % of the week) no longer hold. Still:
- Check the usage (`get_usage`) before every new run.
- Never buy or enable extra usage; that is the owner's decision.

Plans of phases 5B and 6 are finished, criticised (28 problems, all handled) and revised: `.cache/brief-5b.md`, `.cache/brief-6.md`. Order: 5B, then 6
(6 renames its migration and takes ADR 0018). Their open questions with recommended answers stand in the files; the recommendations hold unless
the owner says otherwise. Check first that brief 6 agrees with 5B where 5B's open question 13 says it does not.

## Decisions that bind later work

tls.certificate joins `recipes.All()` only with the server rule against wrong clocks (3B); a name that exists again is never proof of a fixed
alias; an open port never confirms a larger claim; sessions end only in the organisation concerned; no edit of a merged migration.
After every merge check the CI run of `main` itself. Read CI with the ccd_pr tools; do not poll.

## Known issues / notes for the owner

- One research agent used this machine's logged-in GitHub CLI for read-only public-repo lookups.
- One research agent made a stray call to the Notion connector with the text "Skip" (no project data sent).
- "Quittance" is a working name; no trademark or domain check has been done. Predicate type
  identifiers use this repository's GitHub URL, so no domain is needed.
- No licence has been chosen for the repository; that is the owner's decision.
