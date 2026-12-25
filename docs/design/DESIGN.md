# Quittance design specification

Status: binding for every screen in `web/`. Version 2 of 2026-12-25 (ADR 0019). Version 1 was of 2026-12-24 (ADR 0007).
Evidence behind it: `docs/design/research.md`. Reference: the design canvas "Quittance UI redesign", which the owner
approved on 2026-12-25: https://claude.ai/artifact/2DqWrfRJv9ZwwDR9oEQ9Ff (private to the owner's account). The mockups in
`docs/design/mockups/final/` show version 1 and are no longer the reference.

Order of authority when two sources differ: `ARCHITECTURE.md` and the documents in `docs/architecture/`,
then this file, then the canvas. The server decides what is allowed; the interface only shows it.

"Must" is a requirement. A screen that breaks one is not finished. All names, numbers, digests and policy
values on the canvas are invented samples and are not proposed defaults. Where a board shows something the server
does not give yet, the screen leaves it out until it does.

| Page of the canvas | Boards |
|---|---|
| Product screens | Overview, Cases (with the panel of a case), Case, the decision dialog, Add a finding, Import findings, Sign in, Set up, Domains, Domain, Vantage points, Ledger, Evidence packs, Keys and checkpoints, People, API keys, Audit log, Policy, Change the policy, Organisations, Your account |
| Design system | Foundations (tokens), Components, Conditions of a list, the side menu, the top bar |

---

## 1. The idea and the principles

**A case is a chain of six links, from a claim to a verified closure. The interface always shows how far the
chain holds, who saw what, and what happens next.**

1. **One colour, one meaning.** A tone is chosen once (section 2.1) and means the same on every screen: danger is an
   observed exposure or something invalid, info is a clean observation, warning is "could not tell" or stopped, success
   is proven. Colour never stands alone: the word is always beside it.
2. **Solid is proven.** Only `closed_verified` has a solid label, and only an exposure seen at quorum and a verified
   closure have a solid ring in the chain. Everything else is a tint or an outline.
3. **Whose move is it?** Every row and every case names one next step, or what it waits for and when.
4. **Say what is missing.** Disagreement, too few answers and "could not tell" are stated in a sentence, with
   their effect. Nothing is rounded up.
5. **Evidence in one step.** From any verdict, one click shows method, target, times, signatures and digests.
6. **Nothing is written by accident.** A key or a row button opens a form. The form shows what the ledger will
   hold. Only its named button writes, and the interface waits for the server.
7. **Numbers that lead somewhere.** A count is shown only if it opens the list with the same total. No score, no
   grade, no decorative chart.
8. **One set of parts.** Every screen is built from the tokens of section 2 and the components of section 6. A screen
   never styles a button, a table, a field or a label by hand. A card groups one subject; there is no card inside a card.

## 2. Tokens

Three tiers. The reference palette (`--ref-*`) holds the raw values and is used by nothing but the semantic tokens.
The semantic tokens are what components use; they change with the theme. Components (section 6) are built from
semantic tokens alone. All of it is in `web/src/theme.css`, in the Tailwind theme (`@theme`), so a token and its utility
have one name: `--color-surface` and `bg-surface`. A raw colour, font size or shadow anywhere else is a defect. Tailwind's
default palette is not part of the theme.

### 2.1 Colour

| Token | Light | Dark | Use |
|---|---|---|---|
| `bg` | `#f7f8fa` | `#0f141c` | the page behind the cards |
| `surface` | `#ffffff` | `#161c26` | cards, bars, controls |
| `surface-sunken` | `#f0f2f5` | `#0f141c` | wells, code, quiet notes |
| `surface-overlay` | `#ffffff` | `#1d2430` | menus, dialogs, messages that float |
| `surface-hover` | `#f0f2f5` | `#1d2430` | a hovered row or control |
| `surface-pressed` | `#e3e6eb` | `#2a3240` | a pressed control |
| `surface-selected` | `#eef4ff` | `#15294f` | a selected row |
| `surface-inverse` | `#161c26` | `#f0f2f5` | the bar for selected rows |
| `text` | `#161c26` | `#e6e9ef` | text |
| `text-subtle` | `#46505f` | `#b3bcc9` | secondary text, neutral icons |
| `text-subtlest` | `#626d7e` | `#8f9aab` | hints, placeholders, "None" |
| `text-disabled` | `#a6aebb` | `#626d7e` | a control that is not available |
| `text-inverse` | `#ffffff` | `#0f141c` | text on `surface-inverse` |
| `link` | `#1d56d0` | `#8fb4ff` | links |
| `border` | `#e3e6eb` | `#2a3240` | dividers, the edge of a card; decorative |
| `border-bold` | `#cdd2da` | `#3a4454` | the edge of a button, the line under a table head |
| `border-input` | `#7a8494` | `#6b7687` | the outline of a field |
| `border-focus` | `#2f6beb` | `#8fb4ff` | the focus ring |
| `brand` | `#1d56d0` | `#8fb4ff` | the primary button |
| `brand-hover` | `#1846ab` | `#a9c6ff` | its hover |
| `brand-pressed` | `#163a87` | `#c4d8ff` | its pressed state |
| `on-brand` | `#ffffff` | `#0b1b3d` | text on `brand` |
| `on-bold` | `#ffffff` | `#0f141c` | text on the bold fill of a tone |
| `neutral-bg`, `neutral-bg-subtle`, `neutral-text`, `neutral-bold` | `#e3e6eb`, `#f0f2f5`, `#46505f`, `#626d7e` | `#2a3240`, `#1d2430`, `#b3bcc9`, `#8f9aab` | Not reproduced, Unverifiable, revoked, nothing to say |
| `brand-bg`, `brand-bg-subtle`, `brand-text`, `brand-bold` | `#dce8ff`, `#eef4ff`, `#1846ab`, `#1d56d0` | `#15294f`, `#15294f`, `#a9c6ff`, `#8fb4ff` | New, your move, a selection, Low severity |
| `info-bg`, `info-bg-subtle`, `info-text`, `info-bold` | `#c5eaef`, `#e6f6f8`, `#095c6c`, `#0b7285` | `#0d3037`, `#0d3037`, `#62ccdb`, `#62ccdb` | Not exposed, a clean run, Verifying |
| `success-bg`, `success-bg-subtle`, `success-text`, `success-bold` | `#cdebd9`, `#e9f7ef`, `#166a3e`, `#1b7f4b` | `#12301f`, `#12301f`, `#62d6a2`, `#62d6a2` | Closed, verified; a proof that holds; a valid signature; reporting |
| `warning-bg`, `warning-bg-subtle`, `warning-text`, `warning-bold` | `#fcebaa`, `#fff7d6`, `#7a5a00`, `#946f00` | `#3a2d08`, `#3a2d08`, `#f2c14e`, `#f2c14e` | Could not tell, stopped, Risk accepted, Medium severity, not reporting |
| `high-bg`, `high-bg-subtle`, `high-text`, `high-bold` | `#ffe0c2`, `#fff3e8`, `#9e4200`, `#c25100` | `#3d230c`, `#3d230c`, `#ffa866`, `#ffa866` | Remediating, High severity |
| `danger-bg`, `danger-bg-subtle`, `danger-text`, `danger-bold` | `#ffdad5`, `#fff0ee`, `#a6261f`, `#c8322b` | `#3d1917`, `#3d1917`, `#ff9a92`, `#ff9a92` | Exposed, Confirmed, overdue, Critical severity, an invalid field or signature |
| `discovery-bg`, `discovery-bg-subtle`, `discovery-text`, `discovery-bold` | `#e4d9ff`, `#f3eeff`, `#5531a8`, `#6941c6` | `#2a1f4d`, `#2a1f4d`, `#bda4ff`, `#bda4ff` | Closed, attested |

A tone has four values: a tint for a label (`-bg`), a lighter tint for a message (`-bg-subtle`), a text colour (`-text`) and
a bold fill for a solid label, an icon or a mark (`-bold`). A component takes its tone from one class, `q-tone-danger` and
so on, and reads those four values.

Reference palette, for the record:

| Hue | Steps |
|---|---|
| neutral | 0 `#ffffff`, 50 `#f7f8fa`, 100 `#f0f2f5`, 150 `#e6e9ef`, 200 `#e3e6eb`, 300 `#cdd2da`, 350 `#b3bcc9`, 400 `#a6aebb`, 450 `#8f9aab`, 500 `#7a8494`, 550 `#6b7687`, 600 `#626d7e`, 700 `#46505f`, 750 `#3a4454`, 800 `#2a3240`, 850 `#1d2430`, 900 `#161c26`, 950 `#0f141c` |
| blue | 50 `#eef4ff`, 100 `#dce8ff`, 200 `#c4d8ff`, 250 `#a9c6ff`, 300 `#8fb4ff`, 500 `#2f6beb`, 600 `#1d56d0`, 700 `#1846ab`, 800 `#163a87`, 900 `#15294f`, 950 `#0b1b3d` |
| teal | 50 `#e6f6f8`, 100 `#c5eaef`, 300 `#62ccdb`, 600 `#0b7285`, 700 `#095c6c`, 900 `#0d3037` |
| green | 50 `#e9f7ef`, 100 `#cdebd9`, 300 `#62d6a2`, 600 `#1b7f4b`, 700 `#166a3e`, 900 `#12301f` |
| amber | 50 `#fff7d6`, 100 `#fcebaa`, 300 `#f2c14e`, 600 `#946f00`, 700 `#7a5a00`, 900 `#3a2d08` |
| orange | 50 `#fff3e8`, 100 `#ffe0c2`, 300 `#ffa866`, 600 `#c25100`, 700 `#9e4200`, 900 `#3d230c` |
| red | 50 `#fff0ee`, 100 `#ffdad5`, 300 `#ff9a92`, 600 `#c8322b`, 700 `#a6261f`, 900 `#3d1917` |
| purple | 50 `#f3eeff`, 100 `#e4d9ff`, 300 `#bda4ff`, 600 `#6941c6`, 700 `#5531a8`, 900 `#2a1f4d` |

Contrast, computed from these values with the WCAG 2 formula. The lowest pair in each row is given.

| Foreground | On | Light | Dark | Needs |
|---|---|---|---|---|
| `text` | every ground, the selected row, every subtle tint | 15.05 | 11.08 | 4.5 |
| `text-subtle` | every ground, the selected row, every subtle tint | 7.18 | 7.03 | 4.5 |
| `text-subtlest` | every ground | 4.67 | 5.48 | 4.5 |
| `link` | every ground, the selected row | 5.68 | 6.94 | 4.5 |
| `on-brand` | `brand` and its hover and pressed | 6.37 | 8.19 | 4.5 |
| `text-inverse` | `surface-inverse` | 17.10 | 16.47 | 4.5 |
| `on-bold` | the bold fill of every tone | 4.63 | 6.49 | 4.5 |
| `neutral-text` | its two tints, `surface`, hover, the selected row | 6.52 | 6.73 | 4.5 |
| `brand-text` | its two tints, `surface`, hover, the selected row | 6.80 | 8.35 | 4.5 |
| `info-text` | its two tints, `surface`, hover, the selected row | 5.94 | 7.48 | 4.5 |
| `success-text` | its two tints, `surface`, hover, the selected row | 5.21 | 7.94 | 4.5 |
| `warning-text` | its two tints, `surface`, hover, the selected row | 5.35 | 8.03 | 4.5 |
| `high-text` | its two tints, `surface`, hover, the selected row | 5.16 | 7.55 | 4.5 |
| `danger-text` | its two tints, `surface`, hover, the selected row | 5.57 | 7.04 | 4.5 |
| `discovery-text` | its two tints, `surface`, hover, the selected row | 6.55 | 6.78 | 4.5 |
| `neutral-bold` | `bg`, `surface`, hover, the selected row, its subtle tint | 4.67 | 5.05 | 3.0 |
| `brand-bold` | `bg`, `surface`, hover, the selected row, its subtle tint | 5.68 | 6.94 | 3.0 |
| `info-bold` | `bg`, `surface`, hover, the selected row, its subtle tint | 4.98 | 7.48 | 3.0 |
| `success-bold` | `bg`, `surface`, hover, the selected row, its subtle tint | 4.48 | 7.94 | 3.0 |
| `warning-bold` | `bg`, `surface`, hover, the selected row, its subtle tint | 4.13 | 8.03 | 3.0 |
| `high-bold` | `bg`, `surface`, hover, the selected row, its subtle tint | 4.19 | 7.55 | 3.0 |
| `danger-bold` | `bg`, `surface`, hover, the selected row, its subtle tint | 4.74 | 7.04 | 3.0 |
| `discovery-bold` | `bg`, `surface`, hover, the selected row, its subtle tint | 5.83 | 6.78 | 3.0 |
| `border-input` | `bg`, `surface`, `surface-overlay` | 3.56 | 3.39 | 3.0 |
| `border-focus` | `bg`, `surface`, `surface-overlay` | 4.47 | 7.53 | 3.0 |

- A unit test must recompute this table from the theme file and fail below the "Needs" column.
- Tones that must be told apart never differ by hue alone: a mark has its own shape (section 5.3) and a label has its word.
- Follow the system theme until the person chooses. The three choices are System, Light and Dark. Keep the
  choice in `localStorage`; it is not a server setting.

### 2.2 Type

Text: `"Inter", "Segoe UI Variable Text", "Segoe UI", system-ui, -apple-system, sans-serif`.
Data: `"JetBrains Mono", "Cascadia Mono", ui-monospace, "SF Mono", Menlo, Consolas, monospace`.

| Role | Size / line | Weight | Use |
|---|---|---|---|
| `display` | 28 / 32 | 600 | the number of a tile |
| `heading-xl` | 24 / 28 | 600 | page title |
| `heading-l` | 20 / 24 | 600 | title of a dialog or a panel |
| `heading-m` | 16 / 20 | 600 | title of a card |
| `heading-s` | 14 / 20 | 600 | title of a message, sub-section |
| `heading-xs` | 12 / 16 | 600 | table head, label of a field, lozenge |
| `body` | 14 / 20 | 400; 500 for names and buttons | text, rows, controls |
| `body-s` | 12 / 16 | 400 | secondary text, hints |
| `code` | 12.5 / 18 | 400 | what a person copies or compares |

- Sizes are written in rem, so they follow the size of text that a person has set in the browser.
- `font-variant-numeric: tabular-nums` on the body. Turn ligatures off in monospace.
- Monospace only for things a person copies or compares: digests, keys, entry numbers, URLs, DNS records, codes.
- No text below 12 px, except the initials in a 24 px avatar and the letters on a key (11 px).
- No capitals for emphasis, no letter-spaced labels.

**Fonts.** The canvas was approved in Inter and JetBrains Mono. Both are under the SIL Open Font License 1.1, which is
not among the licences that `AGENTS.md` allows for a runtime dependency, and the content policy blocks font files. So no
font is shipped: the stack names both first and falls back to the fonts of the operating system. To ship them, the owner
must allow the licence; then one change self-hosts WOFF2 subsets, adds the licence texts and a row in
`docs/architecture/dependencies.md`, adds `font-src 'self'` to the policy, confirms tabular figures, and repeats section 9.

### 2.3 Space, shape, depth

- Base 4 px. Steps: 2, 4, 6, 8, 12, 16, 20, 24, 32, 40, 48, 64.
- Page gutter 16 to 32 px, by the width of the window. Sections of a page are 24 px apart.
- Controls 32 px high (small 24, large 40); 44 px below 768 px. Table row 44 px, 50 px where a cell has two lines; 36 px compact.
- Top bar 56 px. Side menu 248 px. Panel of a row 420 px.
- Radius: 4 px lozenges and menu items, 6 px buttons, fields and messages, 8 px cards and menus, 12 px dialogs, full round
  for badges, avatars and switches.
- A card is flat: `surface` with a 1 px `border`. Only things that float cast a shadow: `shadow-overlay` for a menu, the
  panel of a row, a message and the bar for selected rows; `shadow-modal` for a dialog.
- No gradients, no blur, no coloured shadows, no thick coloured edge on a note.

### 2.4 Motion

| What | Motion |
|---|---|
| Hover of buttons, links in bars and rows | background, 100 ms linear |
| Panel opened by a person, a switch | 200 ms, `cubic-bezier(.2,0,0,1)` |
| Everything else | none |

Put both inside `@media (prefers-reduced-motion: no-preference)`. Moving between cases, sorting and filtering are
instant. Nothing loops, pulses, shimmers, counts up or celebrates.

## 3. Layout

A side menu on the left, a top bar above the page, and the page in between.

| Width | Side menu | Cases list | Case page |
|---|---|---|---|
| 1440 px and more | always there | table; the panel of a case stands beside it, 420 px, and the list drops the columns that the panel repeats | main column and a side column |
| 1024 to 1439 px | always there | table; the panel lies over its right side; a wide table scrolls inside its card | main column and a side column |
| 768 to 1023 px | opens from the menu button | table with fewer columns | one column, next step first |
| Below 768 px | opens from the menu button | records, no table | one column, next step first |

- Page order in the DOM: skip link, side menu, top bar, main. The top bar is sticky. The side menu has its own scroll.
- The page background is `bg`; content sits in cards. Lines of text stop at 72 characters. A form on its own page
  stops at 760 px.
- No sideways page scroll at any width from 320 px. A wide table scrolls inside its card; a `pre` inside itself.
- The head of a long table stays below the top bar while its frame is at least 864 px wide. In a narrower frame the
  table scrolls inside its card, and the head moves with it: it cannot do both.
- **Foot of the side menu:** ledger head number and time, the shortened ledger-key fingerprint with copy, and "All times
  are UTC". Show it once phase 2 exists.

## 4. Navigation, palette, keys

### 4.1 Destinations

A side menu, in this order. A destination is one page; there are no sub-menus.

| Group | Destination | From phase |
|---|---|---|
| none | Overview (section 7.5) | 4, with what the server gives; complete in 5 |
| none | Cases: all cases; approvals and unowned cases are views of it | 4 |
| none | Domains: domains, proofs, host names | 3 |
| none | Vantage points: read-only for most roles, managed by operators | 3 |
| Evidence | Ledger; Evidence packs; Keys and checkpoints | 2 (packs from 4) |
| Settings | People; API keys; Audit log; Policy; Organisations; later Teams and owner rules, Connectors | 1 |

- Show a destination only when it exists and the person may open it. Never show "coming soon". A group with no
  destination is not shown.
- The start page is Overview for a person who may read cases, and else the first destination shown.
- The brand is at the top of the side menu and leads to the start page. The organisation is below it, with the person's
  role; with more than one membership it is a menu.
- Cases carries the number of the view "Your move" when it is known.
- The top bar holds the button of the command palette, "Add a finding" as the one primary button for those who may, the
  keyboard shortcuts, and the account menu with Your account, Theme, Keyboard shortcuts and Sign out.

### 4.2 URL

Path, view, filters, sort, selected case, chosen run and tab are in the URL: `/cases?view=yours&severity=critical&case=<id>`,
`/cases/<id>?run=<run id>`. Reload, Back, Forward and a shared link restore the same screen. A row that the address, and
not a press, has selected is scrolled into sight once. Moving with `j` and `k` replaces the history entry; opening a full
case adds one. A secret, a token or free text never goes into the URL.

### 4.3 Command palette

`Ctrl K` (`Cmd K` on macOS) or the search button. One field, then results in this order: actions for the open
case, pages and views, cases. Each result shows its kind on the right. It lists only what the person may do. An
action opens its form. With no match: "Nothing matches. Try a host name or a page."

### 4.4 Keys

| Key | Does |
|---|---|
| `Ctrl K` | palette |
| `?` | this list |
| `/` | focus the filter of the list |
| `j` `k` | next, previous row; with the panel open it follows |
| `Enter` | on a row, open the full case |
| `x` | select the row for a bulk action |
| `Esc` | close the dialog, then the panel, then leave the field |
| `p` `f` `s` `r` | propose an action, claim the fix, start work, accept the risk |
| `a` | go to the approval of the open case |
| `Ctrl Enter` | press the main button of the open form |

- A single key never writes. It works only when the button for it is on the screen, and never while typing.
- Your account has the switch "Single-key shortcuts" (WCAG 2.1.4). `Ctrl K` and `Esc` always work.
- Print the key on the button from 768 px up, in a small bordered `kbd`. Do not print keys on phones.

## 5. Words

### 5.1 Rules

- British English, sentence case, plain words. Short sentences. No exclamation marks, no "please", no "oops".
- A button says what happens: "Approve and send", not "OK" or "Submit". The message afterwards uses the same verb.
- An error says what happened, whether anything changed, and what to do. It carries the request id.
- Say "vantage point", "run" (one round from all vantage points), "check" (one vantage point's part, or the work in
  general), "recipe" (the fixed method), "ledger entry". Do not swap these for other words.
- Never write "secure", "safe", "guaranteed" or "verified" about anything except `closed_verified`.
- The API value may appear beside the label in evidence, never instead of it.

### 5.2 Case states

| API value | Label | Tone | Drawn | Meaning in one line |
|---|---|---|---|---|
| `new` | New | brand | tint | Claimed. Our checks have not settled it yet |
| `confirmed` | Confirmed | danger | tint | A quorum saw it from outside |
| `remediating` | Remediating | high | tint | Confirmed, and somebody is working on it |
| `verifying` | Verifying | info | tint | A fix is claimed. Clean runs are being collected |
| `closed_verified` | Closed, verified | success | solid | Enough clean runs, over enough time. Still watched |
| `not_reproduced` | Not reproduced | neutral | tint | A quorum looked and did not see it |
| `unverifiable` | Unverifiable | neutral | dashed outline | No recipe can check it |
| `closed_attested` | Closed, attested | discovery | tint | A named person says it is gone. No check supports that |
| `risk_accepted` | Risk accepted | warning | tint | Still exposed. Accepted by a named person until a date |

The state is a lozenge with its word. "Open" as a group means"Open" as a group means `new`, `confirmed`, `remediating`, `verifying`
and `unverifiable`. "Reopened" is a fact shown in the case, not a state.

### 5.3 Outcomes and verdicts

The same label serves one vantage point's outcome and the verdict of a run.

| API value | Label | Mark | Tone |
|---|---|---|---|
| `exposed` | Exposed | solid disc | danger |
| `not_exposed` | Not exposed | ring | info |
| `inconclusive` | Could not tell | dashed ring | warning |

A vantage point without an outcome has a thin grey ring. Severity is four bars, filled by level, in danger for Critical, high
for High, warning for Medium and brand for Low, always with its word.

A verdict always carries its count: "Exposed, 2 of 3 vantage points". Reasons of a verdict that could not tell:

| Reason | Text |
|---|---|
| `split` | The vantage points disagree. 1 of 3 still saw it |
| `insufficient_results` | Only 1 of 3 could decide, and 2 must agree |
| `insufficient_vantages` | Only 1 vantage point was available, and 2 are needed |

Reasons of one check. Show the short text in the witness table; add the code in the evidence.

| `outcomeReason` | Short text | `outcomeReason` | Short text |
|---|---|---|---|
| `content_matched` | Content found | `connection_accepted` | Port open |
| `marker_absent` | Content absent | `connection_refused` | Refused |
| `access_denied` | Access denied | `filtered` | No answer, path works |
| `not_found` | Not found | `host_unreachable` | Unreachable |
| `redirect` | Redirected | `resolver_failure` | DNS failed |
| `status_mismatch` | Other status | `name_not_found` | Name does not exist |
| `rate_limited` | Rate limited | `no_address` | No address |
| `server_error` | Server error | `non_public_address` | Private address |
| `tls_error` | TLS failed | `protocol_error` | Bad response |
| `vantage_error` | Vantage point error | `address_family_unavailable` | No route to this address |
| `too_many_addresses` | Too many addresses | | |

Certificates and aliases (`tls.certificate`, `dns.dangling_cname`):

| `outcomeReason` | Short text | `outcomeReason` | Short text |
|---|---|---|---|
| `certificate_expired` | Certificate expired | `no_alias` | No alias |
| `certificate_name_mismatch` | Certificate for another name | `alias_target_exists` | Alias target exists |
| `certificate_not_yet_valid` | Certificate not valid yet | `alias_target_not_found` | Alias target missing |
| `certificate_untrusted` | Certificate not trusted | `alias_domain_not_found` | Domain of the alias missing |
| `certificate_valid` | Certificate valid | `alias_within_domain` | Alias inside the domain |
| `watched_defect_absent` | Watched defect absent | `service_name_not_found` | Name missing at the service |
| `validity_boundary` | Too close to its dates | `service_says_unclaimed` | Service says unclaimed |
| `service_name_in_use` | Name in use at the service | `service_answer_unclear` | Service answer unclear |
| `service_unreachable` | Service unreachable | | |

- A vantage point without an outcome is "At work" (`waiting`), "No result" (`no_answer`) or "Revoked" (`revoked`). None of
  them has an outcome icon, and none is counted.

- `access_denied` and `filtered` always add in the evidence: "The path may still be public elsewhere", or "The port
  may still be reachable from elsewhere".
- **Domain proof is different.** For `ownership.dns_txt`, `exposed` means the record is there. Show "Published" (page
  with a tick), "Not published" (page with a cross) as neutral lozenges, and "Could not tell" in warning. Never danger,
  info or success: a record that is there is not an exposure. The reasons are "Both servers agree", "All servers agree" or "The only server has it" (`value_published`), "No server
  has it" (`value_absent`), "The name servers disagree" (`authoritative_disagreement`), and "No name server answered" or "No
  name server found" (`resolver_failure`). What one name server said is "Record found" (`match`), "Answered without it" or
  "Another value" (`no_match`), "An alias, which does not count" (`alias`), "Does not know the domain" (`not_authoritative`) or
  "No answer" (`no_answer`).
- **One vantage point.** When the policy sets N = 1, the label "Single vantage point" (dashed ink border) stands
  beside every verdict, clean run, closure and exported summary. It cannot be hidden or dismissed.

### 5.4 Actions

| Label | Where allowed by the server | Leads to |
|---|---|---|
| Import findings; Add a finding | Cases | new cases or findings |
| Prove domain | `new`, blocked by a missing proof | the domain page |
| Check again | `new`, retries used up | a new run |
| Assign owner; Change owner | any open case | `owner_assigned` |
| Start work; Withdraw work | `confirmed`; `remediating` | `remediating`; `confirmed` |
| Propose action | `confirmed` | `remediating`, approval needed |
| Review approval, then Approve and send, or Reject | action proposed | action executed, or `confirmed` |
| Claim fix; Claim fix again | `confirmed`, `remediating` | `verifying` |
| Accept the risk; End the acceptance | `confirmed`, `remediating`, `unverifiable`; `risk_accepted` | `risk_accepted`; `new` |
| Close with my statement | `unverifiable` | `closed_attested` |
| Export a pack; Download a checkpoint | Evidence | a file |

"Record decision" is the row label when the choice is between the last two decisions on an `unverifiable` case.

### 5.5 Times, counts, identifiers

- All times are UTC. Write `24 Dec, 05:31`; add the year when it is not the current one. Seconds appear only in
  evidence. Use `<time datetime>` with the full ISO value, repeated in the tooltip.
- Time left or passed stands beside the date for deadlines: "in 22 h 8 m", "in 3 d", "2 d overdue". Below 24 hours
  use hours and minutes; from 24 hours, whole days, rounded down. Refresh once a minute, without animation.
- Past due is the solid danger label "2 d overdue", beside the date.
- Counts are exact, with a comma for thousands: 1,204. A shortened list says so: "10 of 31".
- "None yet", "Not run", "No recipe" and "none" replace a blank or a dash. Never show 0 for something not measured.
- Digests and UUIDs: first 8, an ellipsis, last 6, and a copy button. The copy gives the whole value. The key
  fingerprint keeps its prefix: `ed25519:9320c6e3…02af6a`; its full value is shown on Keys and checkpoints.
- Ledger entries: `#2101` in monospace, linked. Policy: "2 of 3 must agree"; "3 clean runs over at least 48 h".

## 6. Components

Section 8 gives the technical limits. Every component must work in both themes, at 320 px, and at 200 % text size.

### 6.1 The chain

Six links in this order: Claim, Ownership, Reproduction, Action, Verification, Closure.

| Ring, page size | Means |
|---|---|
| Neutral outline with a tick | recorded, holds |
| Solid danger | exposed at quorum |
| Info outline with "2/3" | clean runs so far, out of K |
| Solid success with a tick | `closed_verified` |
| Warning, dashed | could not tell, or stopped |
| Thin outline with its number | not reached |

The line after a ring is dark when the link holds and light when it does not. A `closed_attested` case has a discovery
ring at Closure and a light line before it, so the gap is visible.

- **Row size:** six segments, 99 by 6 px, as many filled as links hold, in the tone of the furthest link. One accessible
  name for the whole drawing: "Claim: recorded; Ownership: recorded; ...". It sits under the state in the cases list.
- **Page size:** the ring, then title, one fact, and the entry number with its date. It wraps to more rows when narrow.

### 6.2 Cases list

- One table for all views, in a card. Columns: select, severity, case (title over host), state over the chain in row size,
  last run (the marks over the words), owner, due, next. The owner column comes with the phase that gives a case an owner.
- Beside the open panel the list drops last run and due, which the panel repeats, and the title keeps at least 280 px.
  Where the table is narrower than 896 px, due and next step share one column, and due shows only the time left.
- **Groups** in the default sort: Your move, Waiting for a check, Waiting for someone else. A group row shows "10 of 31"
  and a link to all of them. Any other sort removes the groups.
- **Views:** Open, Your move, Awaiting approval, Unowned, Overdue, Closed on watch, All. Each shows its count. A view
  is a stored filter, not a different screen. Views for features of a later phase appear with that phase.
- **Next** is one link-like action in the link colour, or subtle text naming what it waits for: "Check at 09:00", "Another
  approver", "Network fixes it". The action gets a border when its row is hovered, focused or selected.
- **Last run** shows one icon per vantage point in a fixed order, then "2 of 3 exposed". Above five vantage points
  show only the text.
- The host shrinks before the title. Neither wraps from 1024 px; the full text is in the panel.
- The row opens the panel on click; the title is a real link, so it opens in a new tab with the usual keys.
- **Pages of the list:** load 100 rows by cursor and add more with a "Show 100 more" button. Virtual rows are allowed only if find-in-page,
  Tab order and the row count for screen readers keep working.
- At 1440 by 900 px, at least 10 rows are visible by default and at least 14 with Compact, a switch in the head that is kept per browser.
- **Below 768 px** a row becomes a record: title and due, host, then state, severity and the next step.

### 6.3 Filters

One text field and one menu for each of State, Severity and Owner. A menu lists its values with counts inside the
current view, as checkboxes that apply at once. An active filter shows its number on the button ("State 2") and "Clear
filters" appears. The filter text waits 200 ms after typing. Sorting is by column heading, with `aria-sort`.

### 6.4 Panel

Order: state and severity, previous and next, close; title and target; the decision or next step; chain; last run by
vantage point; due and source; "Open full case". It is an `aside` with a name, not a modal: the list
stays usable beside it. Where it lies over the list (below 1440 px), focus moves into it, and `Esc` returns focus to
the row. Below 768 px it covers the screen and has a close button at the top; the list under it is `inert` until it closes.

### 6.5 Case page

1. Head: title, state, severity, target, owner, due. Buttons on the right: Change owner, Copy link.
2. Chain band.
3. **Next step**, first in the side column and first after the head on phones. "Your move: propose an action" with one
   primary button, or "Nothing for you to do" with the time of the next run and what each result would do.
4. **What each vantage point saw:** the witness table and the evidence of the chosen run.
5. **Progress to closure** while verifying.
6. Signed record.
7. Side column, after that: facts, "What this evidence cannot show", "Check it without Quittance".

A blocked case shows a note above the chain: which proof is missing, since when, and a link to fix it. A reopened case
leads the next step with the run that reopened it.

### 6.6 Witness table and evidence

- Rows are vantage points with their operator class. Columns are runs, grouped by attempt. Below them: verdict, then
  clean runs. Each cell has the outcome icon and the short reason; the outcome is in the accessible name.
- A vantage point that contradicts the verdict gets a frame and the word "disagrees". A failed check never does.
- Choose a run by its column head (a button with `aria-pressed`). The newest finished run is chosen first.
- Show the last seven runs. Older ones are behind "Earlier runs (12)", which moves by attempt.
- Below 768 px each vantage point is a line of icons under its name, and the evidence below names every outcome.
- **Evidence of a run:** time, verdict and count, purpose, entry number; one sentence on what it means for the case; recipe
  and version, target, parameters, policy; then for each vantage point the outcome, reason code, facts, time to the
  second, signature status and envelope digest. Last line: "The response body is never stored."
- Signature status is "Signature valid" or, in danger with the alert icon, "Signature not valid". The second one is
  also a note above the chain.
- Never offer to show a response body. If observations were made with relaxed network rules, say so beside the verdict.

### 6.7 Progress to closure

K slots with date and entry for each clean run, then the next one with its time. Two bars with text: time since the
first clean run against the minimum ("46 h 40 m of 48 h"), and time left in the attempt with its end date. The bars are
decorative; the text carries the value. The count returns to 0 with a sentence naming who still saw it.

### 6.8 Signed record

Newest first, as a timeline, with the planned run on top in subtle text. Each entry: a mark in the tone of what it records,
its number, one sentence with the actor, one line of detail, time, entry digest. Entries that changed the state name both states. A switch chooses "All
entries" or "Runs and state changes". Say once: "Missing numbers belong to other cases or to the organisation."

### 6.9 Buttons and links

One primary button per region. Others have a border; quiet buttons have none. Destructive acts have no red button:
the form names the consequence. A link goes somewhere; a button does something. While a write runs, the button keeps its
width, reads "Approving…", and cannot be pressed twice. A button that is not allowed keeps its label, uses
`aria-disabled`, stays focusable, and a sentence beside it says why. If a person's role can never do it, leave it out.

### 6.10 Forms

Label above the field, always visible. Hint below, linked with `aria-describedby`. Validate when leaving a field and
again on submit; then focus the first invalid field. An invalid field has a red border, the alert icon and a sentence that says how to
fix it. Server errors that belong to a field appear at that field; others above the buttons. Keep what was typed. Mark
optional fields "(optional)"; do not mark required ones. Let password managers and paste work. Dates are typed as
`YYYY-MM-DD` with a hint. Free text for the ledger shows its limit (2,000 characters) and warns against secrets.

### 6.11 Dialogs and decision forms

Use a dialog only for a form or a confirmation. It has a title, traps focus, closes with `Esc`, and returns focus. On
phones it fills the width. If something was typed, ask before closing. While a request runs whose outcome the person must
see, such as one that creates a secret, nothing closes the dialog, and a question about closing that is open goes away.

Approve, accept a risk, close on a statement, propose, claim a fix, and change the policy all use one pattern, in the
panel or in a dialog:

1. A question as the title, naming the target.
2. The last verdict with its count and time.
3. Who proposed it, when it lapses, whether four-eyes applies and what that means for this person, the intent digest.
4. The fields.
5. **What will be recorded:** the name, the data, the new state, and what does not happen ("It does not close the case").
6. The named button, then the way out.

After 409 the form stays open: "The case changed while you were reading. It is now Verifying." with "Show the case".

### 6.12 Bulk actions

The bar appears above the footer when rows are selected: count, mix of states, one button for each act with the number it applies
to ("Claim fix for 2 of 5"). The preview lists the cases that are left out and why. The result says how many were
recorded and which failed. Approval, risk acceptance and attestation are never bulk actions.

### 6.13 Conditions of a view

Heading, filters and table head stay. Only the rows change. All are drawn in `components.html`.

| Condition | Must show |
|---|---|
| Loading | still skeleton rows of the real height, after 300 ms; `role="status"`. During a refresh keep the old rows |
| Empty, first use | what will appear here, and the button that starts it |
| Empty, filtered | which filters are on, how many are hidden, "Clear filters" |
| Error | what failed, that nothing changed, request id, "Try again" |
| Partial | one line above the rows: what is missing and its effect; the rows still work |
| No permission | which role is needed and who can help; not an empty page, not a redirect |
| Signed out | the sign-in page with "Your session ended", then back to the same URL |

There is never sample data in the product.

### 6.14 One-time secrets

API keys, vantage enrolment tokens and connector secrets. Show the value in full in monospace, with Copy, in a dialog
that says it cannot be shown again. "Done" works after the person ticks "I have stored the key". `Esc` and a click
outside do nothing. Keep the value only in component state: not in the URL, storage, the query cache, a log or a
message.

Lists show the name, creator, dates and state. The list of API keys and the details of an audit event also show how a key
begins ("Begins with `qtn_ab12cd34`"), so that a key that has leaked can be found and revoked. The server stores this
beginning in clear for that purpose. Never show more of a key than it, and nothing of any other secret.

A temporary password whose outcome is unknown stays in the form. Every way out of the form, `Esc`, a click outside and Back
included, first asks whether to lose it; for a reload the browser asks.

### 6.15 Messages

One line and one detail, bottom right, bottom on phones, at most three. A success repeats what the server recorded:
"Approval recorded as entry #2118", with a link, and leaves after 6 s unless hovered or focused. A failure stays until
dismissed. Use `role="status"` and `role="alert"`. Never use a message for something the person must act on later.

## 7. Screens by phase

Every screen has all conditions of 6.13, a page title in the form "Case title · Quittance", and one `h1`.

### 7.1 Phase 1: identity

- **Set up** (`/setup`): a single column of 400 px. Setup token with "It is in the output of the server when it starts", organisation name, your name,
  email, password. Say "This page closes for good after setup". Afterwards go to the application. If setup is
  done, say so and link to sign-in.
- **Sign in:** email, password, one button. One error for every wrong combination: "The email or password is not right." Somebody
  who is disabled gets the same sentence and learns nothing more than anyone else. When limited: "Too many attempts.
  Try again in 4 minutes." No illustration, no marketing text.
- **Your account:** name, change password (say that every session ends), theme, single-key shortcuts, sessions with
  "End session".
- **People:** table of name, email, role, operator, last sign-in. Add, change role, remove. Changing a role says "Their
  sessions in this organisation end now." The last admin cannot be removed; say why. Beside the role choice, list what the role may do.
- **API keys:** name, how the key begins (6.14), role, creator, created, last used, state. Create shows the secret once (6.14). State that a key can never
  approve, accept a risk or attest. Revoking needs a confirmation that names the key.
- **Audit log:** time, person or key, event, target, address. Filters for event, person and dates. Read-only.
- **From phase 5**, because the server does not have the data before: the list of sessions with "End session", the last sign-in
  and the operator in the list of people, and removing a person. Until then the screens leave them out.

### 7.2 Phase 2: evidence

- **Ledger:** number, time, kind, sentence, actor, digest. Newest first; filter by kind and dates; go to a number. A row opens
  the entry in the panel: decoded statement as labelled facts, signature, previous and own hash with copy, link to its
  case or domain. The raw envelope can be copied.
- **Keys and checkpoints:** the full fingerprint in the largest monospace on the page, with Copy and "Give this to your auditor
  through a channel you both trust". Key history with number ranges. "Download a checkpoint", with what it proves in one sentence.
- State the limits from evidence-spec section 10 under "What the ledger cannot show".

### 7.3 Phase 3: domains, vantage points, policy

- **Domains:** name, proof state (Proven, Not proven, Failing, Expired), valid until, last check, host names, cases blocked. The
  proof state is a lozenge: Proven in success, Not proven in neutral, Failing in danger, Expired in warning. A failing or expired proof sorts first and says how many cases it stops.
- **Domain proof:** as in `domain-proof.html`. Each part of the record copies on its own; "Copy instructions" for a DNS team.
  The last check shows every name server for every vantage point and one sentence on what to do. Where that table
  becomes records (a narrow window, or more than three vantage points), the vantage points are named without links. When proven, the page
  leads with "example.org is proven until 24 Mar 2027" and folds the record away under "Keep this record in place".
- **Host names:** on the domain page: name, added by, open cases, last check. Adding a name outside the domain explains the rule.
- **Vantage points:** name, class (built in, operator), last report, checks in 24 h, could not tell in 24 h, state. Two missed
  reports change the state to "Not reporting" with the effect on quorum. Operators enrol (one-time token with expiry and the
  command to run) and revoke (say how many remain against the policy).
- **Policy:** read as sentences first: "2 of 3 vantage points must agree." Edit shows old and new side by side, what applies to
  running cases ("Cases already being verified keep their policy") and what is recorded. M and N refuse illegal pairs with
  the reason. N = 1 needs its own confirmation: "Every result will be marked Single vantage point."

### 7.4 Phase 4: the closure loop

- **Cases** and **case page:** sections 6.2 to 6.8, `case-queue.html`, `case-detail.html`.
- **Import findings:** choose a nuclei JSONL file or drop it; then counts of accepted, joined to existing cases, and rejected.
  Rejected lines show line number and reason, and can be downloaded without the original content. Say before the upload: "Requests, responses
  and extracted results are dropped and never stored."
- **Add a finding:** target, what was found, severity; show the recipe it maps to, or "No recipe can check this, so the case
  will be Unverifiable".
- **Claim fix:** optional note; show the closing rule that will be fixed for this attempt and the time of the first run.
- **Packs:** period, from and to entry, size, created by, digest. Create asks for a period and says it is a contiguous range that
  includes other cases. After it is made: Download, and the exact `quittance verify` command. A person without permission
  sees 6.13 "No permission".

### 7.5 Phase 5: breadth

- **Overview:** as on the board Overview. The title is the answer: "31 cases need you. 3 cases are overdue." With none: "Nothing
  needs you. 9 cases are being verified." Then four tiles, and the chain with a count at each link and the four states outside it. A
  case is counted at its state; a case whose checks are stopped is also counted at Ownership, and the screen says so, because the
  server does not say which states the stopped cases have. Then the most urgent cases for this person, recent runs, vantage points, and closure by severity.
  Each number links to a list with the same total. Each measure has its definition in its column head. Below five closed cases show
  the cases, not a median.
- **Teams and owner rules:** rules in order of priority with pattern, recipe, team and how many open cases match now. A test field
  shows which rule wins for a host name. Reorder with buttons as well as by dragging.
- **Unowned:** a view of Cases. Assign to one or many, and offer "Create a rule for this pattern".
- **Risk acceptance and attestation:** the forms in `components.html`. An acceptance shows its end date on the case and in the row.
- **New recipes:** no new layout. Add their reasons to 5.3 before the code.

### 7.6 Phase 6: actions

- **Connectors:** name, type, address, configuration number, last use, state. The secret is write-only: "Set on 3 Dec. Replace".
  Saving says "2 waiting approvals become void". "Send a test" states that it leaves no ledger entry only if that is true.
- **Approvals:** the view Awaiting approval, with proposer and expiry in place of owner and due. The decision is made in the
  panel, next to the evidence. No approve button in the row.
- **Actions on a case:** in the chain, the next step and the record. An action that failed shows the result code and what is
  safe to do next. Success moves the case to Verifying and says "It does not close the case."

## 8. Technical limits

The server sends `default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri
'none'; form-action 'none'; frame-ancestors 'none'` (`internal/httpx/webapp.go`). The five mockup pages were loaded with
exactly this policy and caused no violation. To stay inside it:

- No `<style>` elements, no `style="…"` in markup, no `setAttribute("style")`, no `cssText`. Setting a single property from script
  (`element.style.width = …`, which is what React's `style` prop does) is allowed. Prefer classes and SVG attributes.
- No inline scripts and no `data:` images or fonts. Set the theme before the first paint with a small file from `public/`,
  loaded by a plain `<script src>` in the head.
- Forms are sent by script with the API client. A native form submission is blocked.
- No font files until `font-src 'self'` is added (2.2). No analytics, no CDN, no remote avatar or favicon.
- Build dialogs, menus and popovers on `<dialog>`, `<details>` and the popover attribute. Do not add a component library that injects
  `<style>` elements; the policy has no nonce. Before adding any library, load it under the policy with the console open.
- **Icons** are our own drawings, 16 px on a 1.5 px line, in the SVG symbols of the mockups. Copy them as React components.
  They belong to the project, so no third-party licence applies. No icon library. One icon has one meaning; the alert
  triangle is for errors only and is never used for an outcome.
- `light-dark()` is used in the mockups. Tailwind 4 already needs Chrome 111, Safari 16.4 and Firefox 128. Either emit two plain
  token blocks, or state the higher browser minimum in the README. Do not ship it without deciding.

The interface needs these from the API. They are not in the documents today, so the backend owner must confirm them:

1. `nextStep` for each case and person: actor (you, check, other), action or reason, and time. Counts and lists must use it.
2. The time of the next run, the end of the attempt, and the clean streak, in list and detail.
3. Counts for each view and filter value.
4. The last run by vantage point in list rows.
5. Whether a person may start a new reproduction by hand after retries are used up ("Check again").

Until 1 exists, do not guess it in the browser: leave out the groups and the view Your move.

## 9. Accessibility

WCAG 2.2 AA is the floor.

- Everything works with a keyboard, in reading order. Focus is a 2 px `border-focus` outline with 2 px offset, never removed, and never
  hidden behind the sticky bar (`scroll-padding`).
- Targets are at least 24 px, and 44 px below 768 px. Exempt: a link inside a sentence, and a title link when the same row
  has an equal button of 44 px or the whole row opens it.
  A target is measured clear of sticky bars: a bar that stays in place always lies over something, and the person can scroll
  it clear. Two entry numbers side by side keep the room of a target each, also where words stand between them.
- One `h1`, headings in order, landmarks with names. Tables are real tables with `scope`. When CSS turns a table into records, keep its
  roles with explicit `role` attributes, as the cases list does.
- No meaning by colour alone, by position alone or by tooltip alone.
- The visible words of a control are part of its accessible name. Icon buttons have a name and a tooltip.
- Announce list results ("12 cases") and message texts politely. Do not announce the clock.
- Forced colours: chain rings, the overdue label and focus keep a border.
- Test every route with axe (tags for WCAG 2.0 to 2.2, A and AA), by keyboard only, at 200 % text, at 320 px, and once with
  a screen reader before the release.

## 10. Acceptance checklist

For an independent reviewer. Use the built product with fixture data, served by the Go binary. Capture 1440 by 900, 768 by
1024 and 375 by 812 px, light and dark. Every line is pass or fail.

**From the screenshots**

1. At 1440 by 900 px the cases list shows at least 10 full rows by default and at least 14 with Compact on, with the panel closed and open.
2. Every case has exactly one label from 5.2. No other word for a state appears anywhere.
3. In a greyscale copy, all nine states and all three outcomes can still be told apart, by their words and marks.
4. Every tone means on this screen what section 2.1 says, and nothing else. A solid label appears only on "Closed, verified" and on "overdue".
5. New, Unverifiable, Not reproduced and Closed, attested look unproven: a tint or an outline, never solid.
6. Severity shows its bars and its word; overdue is a solid danger label with the time.
7. Every row shows one action, or what it waits for and when.
8. The case page shows the next step without scrolling at 1440 px, and before the chain at 375 px.
9. A verifying case shows clean runs out of K, the interval, the next run and the end of the attempt.
10. A run with a disagreement marks who disagreed. A run that could not tell says why and what it means for the count.
11. The evidence of a run shows every item in 6.6. No response body anywhere.
12. With N = 1, "Single vantage point" stands beside every verdict and closure.
13. No measure is repeated on a screen, except a view's count and the group row it matches. No score, grade or decorative chart. Every tile of the Overview opens a list with the same total.
14. One primary button per region. No card inside a card, gradient, or coloured edge on a note. No button, table, field or label that is styled outside the components.
15. Nothing is cut off, overlapping or scrolling sideways at any of the three widths. Titles stay readable at 1024 px.
16. Dark theme has the same hierarchy as light. No pure white areas and no unreadable grey.
17. Times are UTC and follow 5.5. Numbers in columns align.
18. Loading, first use, no match, error, partial and no permission look like the board "Conditions of a list" on every list.
19. Side by side with the boards of the canvas, spacing, sizes and colours match the tokens.

**By using it**

20. Every count opens a list with the same total.
21. Sign in, find a case, read its evidence, propose, approve as a second person, and return: all with the keyboard only.
22. A single key never writes. Shortcuts are silent while typing and can be switched off.
23. Reload, Back and a copied link restore view, filters, case and run.
24. Each decision form shows the six parts of 6.11. The ledger entry matches what the form promised.
25. Approving a stale case, one's own proposal and an expired action each give a clear sentence and change nothing.
26. A one-time secret cannot be found afterwards in the page, the URL, storage or a message.
27. No dead control, placeholder, "coming soon" or sample data. Links to pages of a later phase are absent.
28. The console shows no policy violation and no error on any route.
29. axe reports no violation on any route in both themes. The token contrast test passes.
30. With 10,000 cases, a filter or sort paints in under 200 ms at the 95th percentile and the panel opens in under 100 ms.
    Report the measured values and the machine.

## 11. Why this direction

Three directions were drawn: A (work queue first), B (evidence first), C (clarity first). All were opened in Chrome at
1440, 768 and 375 px in both themes and scored from 1 to 5. Criterion 13 (speed) cannot be judged on a mockup.

| Criterion | A | B | C | Criterion | A | B | C |
|---|---|---|---|---|---|---|---|
| 1 Rows above the fold | 5 | 4 | 4 | 12 Legible | 4 | 4 | 5 |
| 2 One state, one word | 5 | 4 | 4 | 14 Three widths | 4 | 3 | 4 |
| 3 Unproven looks unproven | 5 | 4 | 5 | 15 Consequences | 4 | 4 | 5 |
| 4 Provenance | 4 | 5 | 4 | First impression | 3 | 5 | 4 |
| 5 Next action | 5 | 5 | 4 | Reading order | 4 | 4 | 5 |
| 6 Closure progress | 5 | 5 | 5 | State clarity | 4 | 5 | 4 |
| 7 Keyboard | 5 | 3 | 3 | Density without clutter | 4 | 4 | 3 |
| 8 URL | 5 | 3 | 4 | Honest about uncertainty | 4 | 5 | 5 |
| 9 Navigation | 4 | 4 | 5 | Accessibility | 4 | 4 | 4 |
| 10 Conditions | 5 | 2 | 2 | Recognisable | 2 | 5 | 4 |
| 11 Numbers | 4 | 4 | 5 | **Total of 105** | **89** | **86** | **88** |

**B is the base, although A has the higher total.** The totals are three points apart, which is within the error of one
reviewer. A leads through behaviour: keys, URL state, conditions. Behaviour can be added to any drawing. B leads through its
idea: the chain and the witness table explain the product without words, and no product in the research shows anything
like them. An idea cannot be added later. A looks like a good ticket system; that is its limit.

Taken from A: a separate colour for a clean run, so green means closed; keys that open forms and never write; views as
filters; all list conditions; the table kept on tablets; "Your move". Taken from C: the title as an answer with linked
numbers; "What this evidence cannot show"; "Could not tell" as the one label for inconclusive; help when a DNS check
fails; fewer destinations. New: owner in the list, dense phone records, next step first on phones, one icon per meaning,
the component sheet.

Checked on the final mockups in Chrome on 2026-12-24, with Windows system fonts: 16 rows at 1440 by 900 px by default and
with the panel open; no sideways scroll at 1440, 1024, 768, 640, 375 and 320 px; no axe violation on five pages, in both
themes, at 1440, 1024, 768 and 375 px; no violation under the server's policy; the keys `j p a Esc Ctrl K ? /` do what 4.4 says.

### Version 2 (2026-12-25)

The owner saw version 1 built and rejected it: too grey, and unlike the enterprise tools its users know. Version 2 keeps
the idea (the chain, who saw what, whose move), the words, the behaviour and the limits, and changes how it looks: a side
menu and a top bar in place of one bar, cards on a tinted page, colour by tone for state, outcome and severity, four tiles
on the Overview, and one stylesheet of tokens and components that every screen uses. It follows the conventions of
Material Design and of the Atlassian design system for navigation, tokens in tiers, status labels and tables. Sections 1
to 4.1, 5.2, 5.3, 6.1, 6.2 and the checklist were rewritten; the rest stands. Decision: ADR 0019.

Not drawn in version 1: a full case page where the person must act, and the Evidence, Vantage points, Settings, sign-in and import
screens. Section 7 describes them; the first build of each needs a design review.

Not checked: a screen reader, other browsers and operating systems, real data, speed, and people using it. The words
"Closed, attested" and "Unverifiable" are the ones most likely to need a test with real users.
