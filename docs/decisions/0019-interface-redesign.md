# ADR 0019 - Interface redesign

- Status: Accepted (owner, 2026-12-25)
- Replaces: the look and the layout decided in ADR 0007. The idea of ADR 0007 stands.
- Input: the owner's judgement of the first interface built from ADR 0007 ("not at all good"); the owner's instruction to
  design everything on a canvas first, with Material Design, the Atlassian design system and current enterprise tools as
  references, and with tokens and components reused instead of written by hand; the canvas "Quittance UI redesign", which
  the owner approved on 2026-12-25.

## Decision

`docs/design/DESIGN.md`, version 2, is binding for every screen in `web/`. Its reference is the canvas, not the mockups in
`docs/design/mockups/final/`.

What stays from ADR 0007: a case is a chain of six links from a claim to a verified closure; every row names whose move
it is; evidence is one step away; nothing is written by accident; the words of section 5; the behaviour (keys, the URL,
the conditions of a list, one-time secrets); the technical limits of section 8; the accessibility floor of section 9.

What changes:

1. **Navigation.** A side menu and a top bar replace the single bar. Every page is one destination in the side menu, so
   Evidence and Settings have no sub-menu of their own.
2. **Colour.** Colour is no longer kept for observations alone. A tone is chosen once and means the same everywhere:
   states, outcomes and severity are coloured, always with their word. Solid stays for what is proven.
3. **Surfaces.** The page has a tinted ground and its content sits in flat cards. ADR 0007 allowed a frame for four
   things only.
4. **Overview.** It leads with four counts as tiles. Each opens the list with the same total, so the rule against
   decorative numbers holds.
5. **One set of parts.** Tokens in three tiers (reference palette, semantic tokens, components) live in one file. The
   semantic tokens are the Tailwind theme, so a token and its utility have one name. Component classes (`q-*`) are
   written once in `web/src/ui/components.css`, and the React components of `web/src/ui/` render them. A screen is built
   from those, and never styles a button, a table, a field or a label by hand.

## Consequences

- The Overview is built in phase 4 from what the server gives today (the counts of cases, the list of the view "Your
  move", the vantage points). "Latest runs" and "Closure by severity" wait for the measures of phase 5.
- The boards show a few things the server does not give yet: the operator flag, the last sign-in and the removal of a
  person, the list of sessions, a note with a claimed fix. They are left out until their phase; no screen shows a
  control that does nothing.
- The canvas was approved in Inter and JetBrains Mono. Both are under the SIL Open Font License 1.1, which `AGENTS.md`
  does not allow for a runtime dependency, and the content policy blocks font files. No font is shipped; the stack names
  both and falls back to the system fonts. Shipping them is the owner's decision (DESIGN.md, 2.2).
- The contrast test now covers the whole token set in both themes, 25 rows, and still reads its values from the design
  document.
- The mockups of version 1 stay in the repository as a record. They are no longer a reference.

## Alternatives that were not taken

- Keeping the single top bar and adding colour only. The owner asked for the conventions of enterprise tools, and eleven
  pages do not fit one bar without sub-menus.
- A component library (Material UI, Atlaskit). Both inject style elements, which the content policy forbids without a
  nonce, and both would bring their own tokens beside ours.
