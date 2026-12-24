# ADR 0007 - Interface design

- Status: Accepted (CTO, 2026-12-24)
- Input: the owner's requirement that the interface looks and works better than ShadowMap and CloudSEK;
  `docs/design/research.md`; three independent design directions with working mockups; `docs/design/DESIGN.md`

## Decision

`docs/design/DESIGN.md` is binding for every screen in `web/`. The mockups in `docs/design/mockups/final/` are its
reference. The direction is "evidence first": a case is a chain of six links from a claim to a verified closure, and the
page shows how far the chain holds, what each vantage point saw, and what happens next.

A phase that delivers screens passes its gate only if an independent reviewer has applied section 10 of that document to
screenshots of the built product.

## Answers to the questions the design left open

1. **Next step.** The server computes the next step of a case for the person who asks (who must act, what or why, and when), the
   time of the next run, the end of the attempt, the clean streak, the counts of each view and the last run of each vantage point
   in list rows. The browser never guesses them. Phase 4 delivers this with the cases API.
2. **"Check again".** An analyst, approver or admin may start a new reproduction by hand when the automatic retries are used
   up. It counts towards the quotas and the spacing between checks, and it is a ledger entry like any other run.
3. **Fonts.** The fonts of the operating system. No font file is shipped and the policy stays as strict as it is.
4. **Components.** Dialogs, menus and popovers use the elements of the browser. Radix is removed, because it adds style elements that
   the Content-Security-Policy blocks and has to be worked around. This changes the technology table in `ARCHITECTURE.md`.
5. **Colour themes.** Two plain sets of colour values, one for each theme, so the minimum browser versions do not rise.

## What is not claimed

That the interface is better than both products is a judgement against their public screenshots and documents. Nobody has
used either product for it, and no real user has tested ours. `docs/design/research.md` says what was not seen.
