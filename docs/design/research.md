# Interface research: ShadowMap, CloudSEK, and the products worth learning from

- Author: design researcher. Date of all observations: 2026-12-24.
- Method: public pages only, fetched as text or viewed in a browser without signing in, submitting a form,
  accepting a cookie or consent banner, or downloading a file. No product was used hands-on.
- Rules followed: no competitor copy or imagery is reproduced; screens are described in our own words;
  reviewer statements are paraphrased. Nothing here proposes copying a look.
- Evidence labels used below:
  - **Seen** — a public screenshot or page was viewed today.
  - **Documented** — the vendor's public documentation describes it; the screen itself was not seen.
  - **Snippet** — known only from a search-result summary; the page was not opened.
  - **Not seen** — no public material was found. It is not evidence that the thing does not exist.

## 0. Findings that change earlier assumptions

1. **ShadowMap documents an on-demand retest.** Its Alerts documentation describes a "re-check" for one
   alert, for up to 100 selected alerts, or for all open alerts of one CVE, with four results (gone, still
   present, could not check, not possible for this type), and says an alert closes only on proof and that
   an unreachable site never counts as fixed. It also documents automatic reopening when a closed exposure
   is detected again. ADR 0001 and `docs/research/shadowmap_product_teardown.md` say ShadowMap has "no
   retest". **That statement no longer matches the vendor's public documentation and should be corrected
   by the owner of the ADR.** What the documentation does not describe: more than one vantage point,
   consecutive clean runs, a minimum interval, a signed record, or a check method the reader can re-run.
   One clean re-check closes the alert at once.
   Source: <https://docs.shadowmap.com/modules/threats/alerts>
2. **ShadowMap's triage screen is competent.** Keyboard movement between alerts in the drawer, filters kept
   in the URL, "select all matching" bulk actions with a previewed count, documented loading, error and
   empty states. Quittance will not beat it by having these; it must have them and be better elsewhere.
3. **CloudSEK publishes almost nothing about its working screens.** Only three cropped overview
   screenshots and one stylised animation were found. Its list, detail, filter and workflow screens are
   not seen. Comparisons with CloudSEK below rest on those three crops and on customer reviews.

## 1. ShadowMap (Security Brigade)

### 1.1 What was seen

| # | What | Label | URL |
|---|---|---|---|
| S1 | Alerts triage queue, light theme, 1440×900 screenshot | Seen | <https://docs.shadowmap.com/assets/screenshots/modules__threats__alerts.png> on <https://docs.shadowmap.com/modules/threats/alerts> |
| S2 | Dashboard Overview, light theme, 1440×900 screenshot (same image is used in the navigation guide) | Seen | <https://docs.shadowmap.com/assets/screenshots/modules__dashboard__overview.png> on <https://docs.shadowmap.com/modules/dashboard/overview> |
| S3 | Subdomain inventory table, dark theme, cropped | Seen | <https://shadowmap.com/shadowmap/screens/subdomains.webp> on <https://shadowmap.com/platform/> |
| S4 | CVE table, dark theme, cropped | Seen | <https://shadowmap.com/shadowmap/screens/cves.webp> |
| S5 | Finding evidence pane (HTTP request and response), dark theme, cropped | Seen | <https://shadowmap.com/shadowmap/screens/alert-evidence.webp> |
| S6 | Alerts page behaviour: status model, columns, filters, drawer, detail page, bulk actions, re-check | Documented | <https://docs.shadowmap.com/modules/threats/alerts> |
| S7 | Shell and navigation behaviour | Documented | <https://docs.shadowmap.com/getting-started/navigation-guide> |
| S8 | Action Center behaviour and states | Documented | <https://docs.shadowmap.com/modules/dashboard/action-center> |
| S9 | Module list and documentation index | Documented | <https://docs.shadowmap.com/> |
| — | Alert detail drawer and full detail page; Action Center screen; vendor, regulatory, reports and technology screenshots; settings; sign-in; mobile layout; keyboard-shortcut list; theme switch | Not seen | — |

All screenshots show demonstration data. S3–S5 are tight crops on a marketing page and may be styled for it;
S1 and S2 look like captures of the running product.

**Shell (S1, S2, S7).** Left sidebar about 200 px wide with ten labelled sections (Dashboard, Attack Surface,
Brand Protection, Data Exposure, Dark Web, Threat Intelligence, Threat Feeds, CART, Vendor Risk Management,
Reports) and five utility links at the bottom. The documentation says the rail is 56 px and icon-only by
default, expands as an overlay on hover, and can be pinned. A top bar holds the organisation name, a search
box with a three-key shortcut hint, a bell, an alerts shortcut, a keyboard-shortcuts button and the user
menu. Below it a horizontal strip of tabs lists the pages of the active section; the documentation says the
strip scrolls sideways, with chevrons, when a section has more tabs than fit, and that Attack Surface has
"well over a dozen". The documentation sidebar lists roughly one hundred product pages.

**Alerts queue (S1).** From the top: page title with "customise columns" and two toggles (analytics,
metrics); five large count cards; a row of eight state tabs with counts; a filter panel with chips and seven
text buttons; a result count; then the table. Default columns: checkbox, title (with a small dot before
it), host (monospace link), risk badge, analyst-response badge, AI assessment, AI score out of 1000, first
seen, and two row icons. In the 900 px-high capture the first table row starts roughly 620 px down and
about five rows are visible.

**Overview (S2).** Six count cards in two rows, a yellow banner with a link to the Action Center, a
half-circle gauge with a letter grade, four graded category bars, two donut charts with legends, and a
right-hand activity feed.

**Inventory and CVE tables (S3, S4).** Dark background, comfortable row height (about 63 px in a 1023 px
image with nine rows), small coloured count pills, a "new" tag beside recent hostnames. The CVE table puts a
"confirmed by scan" chip next to some IDs and shows, per CVE, how many of the organisation's assets are
"verified" and how many "unverified".

**Evidence pane (S5).** Two panels side by side, labelled request and response, monospace blue text on a
dark panel. The response panel shows headers and the body of the exposed file.

### 1.2 Strengths (credit where due)

- **One queue with a real workflow.** Deduplicated alerts, tabs with live counts, 23 composable filter
  categories, sortable columns, column chooser that persists. (S1, S6)
- **URL carries filter, sort and page state**, so views are shareable and the back button works. (S6, S8)
- **Fast triage is designed for:** side drawer, previous/next with keys, Esc to close, Ctrl/Cmd-click opens
  the full page in a new tab. (S6)
- **Careful bulk actions:** page versus all-matching selection, a preview of the captured count, background
  execution with progress and cancel, selection kept on failure, mandatory reason for accepting risk or
  dismissing. (S6)
- **Scanner state is separated from the team's decision**, and the documentation is candid about it. (S6)
- **Cells are pivots:** host, IP and port link to the filtered asset views. (S6)
- **States are documented** for the Action Center: loading, error with retry, no matches, a source being
  unavailable, no access. (S8)
- **Re-check on demand with a four-valued result and close-on-proof.** (S6)
- **Navigation follows the URL** and is filtered by permission before it renders. (S7)
- **Visual restraint in S1 and S2:** neutral greys, one blue accent, monospace for technical values.

### 1.3 Concrete weaknesses

**Layout and density**
- W-S1. On the triage screen about two thirds of the first screen is chrome: count cards, tabs and the
  filter panel come before the first row, leaving about five rows at 1440×900 (S1). The page is described as
  where analysts spend most of their day (S6). The cards can be hidden, but the default is the costly one.
- W-S2. Row height is generous everywhere seen (about 48 px in S1, about 63 px in S3); no density control
  was seen or documented.
- W-S3. Titles are cut with an ellipsis at roughly fifty characters while the table has free width (S1).
  Three visible rows have the same title and differ only by host.

**Hierarchy**
- W-S4. In the Needs Review tab every visible row carries the same two badges (risk "high", response "needs
  review"). Two of the five default data columns therefore say nothing in the default view (S1).
- W-S5. Five count cards have equal weight, but four are filters and the fifth ("unassigned") is a read-only
  count from a different population (3,804 against 119 needing review) (S1, S6).
- W-S6. The Overview shows the same score three times above the fold (count card, gauge, right rail) and
  three different "critical/high" numbers (14 in a card, 49 in the banner, 14 and 18 in the donuts) without
  saying on screen how they differ (S2).
- W-S7. The Overview pairs a failing letter grade with "100 % SLA compliance, on track" at the same visual
  weight; nothing tells the reader which one to act on (S2).

**Status model**
- W-S8. Two status axes, and one word means two things on them; the vendor's documentation needs a call-out
  to explain it, and the "closed" tab is a union of both meanings (S6).
- W-S9. Scanner state is reduced to a filled or hollow dot a few pixels wide beside the title; the hollow
  dot has two meanings that only a hover separates (S1, S6). Shape-and-hover-only signalling fails for
  keyboard and touch users and in a screenshot pasted into a ticket.
- W-S10. Eight state tabs, two of them special cases (S1).
- W-S11. Severity vocabulary changes between screens: the Alerts page has no "critical" band (everything
  from 8.0 is "high") while the Action Center and the Overview speak of "critical" (S2, S6, S8).

**Navigation**
- W-S12. Ten sections and about a hundred pages; the second level is a tab strip that scrolls horizontally
  (S7, S9). Finding a page depends on remembering which section holds it.
- W-S13. Search is a three-key chord (S1). A command palette that also runs actions was not seen.
- W-S14. Shortcuts documented are previous/next and close inside the drawer (S6). A keyboard path for
  dispositioning, assigning or re-checking was not seen.

**Evidence presentation**
- W-S15. The evidence pane seen is a raw request and response (S5). In the crop there is no time of
  observation, no place it was observed from, no tool or method version, no digest, and nothing a third
  party could use to check it. The response body, which is the sensitive content itself, is displayed.
- W-S16. "Confirmed by scan", "verified" and "unverified" chips appear without the method, the time or the
  count of observations behind them (S4).
- W-S17. Blue monospace text on a dark blue-grey panel (S5) and seven distinct hues in one CVE row
  (S4: green ID, red score, orange and amber chips, blue links, amber counts, orange priority). Two chip
  columns have the same value in every visible row.
- W-S18. The evidence tab exists only when evidence exists (S6); a finding without evidence is then shown
  without a statement that it has none.
- W-S19. A single clean re-check closes an alert immediately (S6). The interface as documented has no way
  to show "fixed for now, still being watched" as distinct from "closed".

**Next actions**
- W-S20. No default column shows owner, due date or what happens next; the row offers a rollup icon and a
  bookmark (S1). Assigned, team and SLA exist but are hidden columns or separate pages (S6).
- W-S21. The Action Center row links to a finding but offers no action in place (S8).
- W-S22. Remediation is "share to a tool"; no approval step, proposed action or record of what was sent is
  described in the pages read (S6).

**Other**
- W-S23. Marketing shows dark tables, documentation shows a light application. Whether the product offers
  both themes was not seen.
- W-S24. Mobile behaviour is documented only as "the rail becomes a drawer" and "a button opens the sources
  panel" (S7, S8); no narrow-width screen was seen.

### 1.4 What reviewers say

No independent review of ShadowMap was found: not on G2, Gartner Peer Insights, AWS Marketplace, or in the
trade press (searched today; the earlier teardown reached the same result). **Usability feedback from
ShadowMap customers: not seen.**

## 2. CloudSEK (XVigil, BeVigil, SVigil, Nexus AI)

### 2.1 What was seen

| # | What | Label | URL |
|---|---|---|---|
| C1 | XVigil overview dashboard, light theme, cropped | Seen | image on <https://www.cloudsek.com/platform/xvigil> |
| C2 | BeVigil overview dashboard, light theme, cropped | Seen | image on <https://www.cloudsek.com/platform/bevigil> |
| C3 | Nexus AI overview, light theme, cropped | Seen | image on <https://www.cloudsek.com/platform/nexus-ai> |
| C4 | Animated "attack chain" graphic (stylised illustration, not a product capture) | Seen | image on <https://www.cloudsek.com/platform/xvigil> |
| C5 | Platform page: text diagrams and cards only, no product screens | Seen | <https://www.cloudsek.com/platform> |
| C6 | Product updates page: one undated entry with no interface detail | Seen | <https://www.cloudsek.com/product-updates> |
| C7 | Customer reviews, BeVigil Enterprise listing, page 1 | Seen | <https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=1> |
| — | Incident or alert list; incident detail; filters; bulk actions; assignment; takedown workflow; reports; settings; loading, empty and error states; keyboard support; mobile layout; dark theme; SVigil screens; any public product documentation; BeVigil Community web app | Not seen | — |

The site showed a cookie banner; it was left unanswered.

**XVigil overview (C1).** Three tabs (exposure, threats, remediation) and a date range. Left card: a
three-step funnel of counts with percentages, above a two-ring sunburst chart whose labels follow the arcs
(several are upside down) and whose pale outer ring has no labels. Middle: a grid of eight monitored-asset
counts and a word cloud of asset names in four colours and several sizes. Right: a live feed of cards with a
red bar at the left edge, and a threat-intelligence feed.

**BeVigil overview (C2).** Same three tabs. A large circular diagram with a numeric rating in the centre and
nine category icons around the ring; a list of five technology counts at the left; at the right a list of
finding titles, each with one coloured count pill, under three severity pills with totals. A world map
starts below.

**Nexus AI overview (C3).** Left: two money figures ("predicted" and "prevented"), two totals with a bar,
and a chat box with example questions and a microphone button. Right: a radial diagram of risk categories,
each labelled low or moderate.

### 2.2 Strengths

- **One visual language across the three overviews** (white cards, blue accent, the same tab set). (C1–C3)
- **Monitored-asset counts are plain numbers in a grid**, the most readable element seen. (C1)
- **The severity pills on the BeVigil list double as counts**, so the distribution is visible before
  filtering. (C2)
- **Ask-in-words entry point** with example questions lowers the cost of a first query. (C3)
- **Ease of use is the most-cited positive in reviews** (Snippet: the G2 summary counts 53 reviews praising
  it; see 2.4).
- **A "remediation" tab exists at the top level of the overview** (C1, C2). Its content was not seen.

### 2.3 Concrete weaknesses

Scope note: these concern the three overview crops. The working screens are not seen, so no claim is made
about them beyond what reviewers report.

**Layout and density**
- W-C1. None of the three overviews shows a row a person can act on above the fold: no owner, no due date,
  no state, no action (C1–C3). The largest element on each is a decorative chart.
- W-C2. Large areas are spent on shapes that carry little data: the sunburst (C1), the ring of icons (C2),
  the radial diagram (C3), the world map (C2).

**Hierarchy and data presentation**
- W-C3. The funnel's numbers do not read as a funnel: the third stage is larger than the second
  (about 41 thousand after 31 thousand) and its percentage is higher (C1). Either the stages are not nested
  or the chart type is wrong; the screen does not say.
- W-C4. The Nexus overview shows more "incidents" than "events" (4.5 thousand against 4.1 thousand) and a
  "prevented" figure a thousand times smaller than the "predicted" one, with percentage changes beside
  them and no visible definition or method (C3).
- W-C5. A word cloud encodes something in font size and colour without a scale; the largest word is a
  personal-looking email address (C1).
- W-C6. Sunburst labels are rotated up to 180°; the outer ring's colours are explained only by a footnote
  (C1).
- W-C7. Colour carries meaning alone in several places: outer ring, word cloud, feed bars, count pills
  (C1, C2).
- W-C8. A rating out of ten in a green ring sits beside a list that starts with ten high-severity items
  (C2); the relationship is not explained on screen.

**Navigation**
- W-C9. Five or six product names (XVigil, BeVigil, SVigil, AIVigil, Threat Intel, Nexus AI) with their own
  overviews (C5). How a user moves between them, or whether there is one queue, is not seen.

**States, evidence, next actions**
- W-C10. Not seen in any public material: how evidence for an incident is shown, how a finding is
  validated, what a closed incident looks like, or any loading, empty or error state.
- W-C11. The feeds show what arrived, not what to do; no card in the crops has an action (C1).
- W-C12. Money figures and "attack activity" levels are presented as facts with no route to the evidence
  behind them (C3).

### 2.4 What reviewers say about usability

All from the AWS Marketplace page, which republishes G2 and PeerSpot reviews (C7), unless marked Snippet.
Statements are paraphrased.

| Theme | What was said | Who, where, when |
|---|---|---|
| Cluttered overview | The dashboard feels crowded when alert volume is high, which slows investigation | Madhav P. and Prateek G., G2, 28 May 2026 |
| Too many steps to find something | Getting a specific item takes several searches and repeated filtering | Pratham G. and Madhav P., G2, 28 May 2026 |
| Filters too coarse | Finer filtering in the interface would avoid going to support | Manish R., G2, 14 May 2026 |
| Volume and false positives | Out-of-the-box alert volume is overwhelming; false positives in credential and impersonation alerts; setup needs a real investment of time to calibrate rules | Manish R., G2, 14 May 2026 |
| Repetition | Repeated alerts during large phishing campaigns; tuning needed | Prateek G., G2, 28 May 2026; Abhijith P., G2, 1 June 2026; Sourav K., G2, 8 May 2026 |
| Workflow | Weak automation for handling related alerts together | Abhijith P., G2, 1 June 2026 |
| Reporting and executive views | Dashboard and reporting need work; executive dashboards need more customisation; report and workflow customisation limited | Pratham G., G2, 28 May 2026; Sujeet K., G2, 15 May 2026; Sourav K., G2, 8 May 2026 |
| Learning curve | Advanced features are hard to learn | Sourav K., G2, 8 May 2026 |
| Context | Some alerts and reports lack the detail needed for fast analysis | Sarvesh G., G2, 26 April 2026 |
| Accuracy and integration | Alert accuracy needs to improve; ticketing and SIEM integration still in progress, so the customer built its own unified dashboard | Nishant Kandpal, PeerSpot, 7 May 2026 |
| Complex dashboard | G2's own tally lists 16 reviews calling the dashboard complex or overwhelming, and 53 praising ease of use | Snippet, <https://www.g2.com/products/cloudsek/reviews> |
| Too cluttered, split it up | Gartner reviewers call the dashboard complicated and suggest spreading it over several pages | Snippet, <https://www.gartner.com/reviews/market/security-threat-intelligence-products-and-services/vendor/cloudsek/product/cloudsek-xvigil> |
| Missing remediation steps | An AWS reviewer lists missing remediation steps and a cluttered dashboard | Snippet, <https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=5> |

Ratings are high overall (4.8 on the aggregate). G2 and Gartner pages could not be opened directly; their
items above are search summaries and are marked so.

## 3. What makes the best dense products good to work in

Sources were read today unless marked. No hands-on use; none of these products' signed-in screens was seen.

| Pattern | Where it is documented | Why it matters for Quittance |
|---|---|---|
| **A fixed, tiny set of decisions per item, each on one key.** Linear's triage offers four outcomes, each with a single-key shortcut | <https://linear.app/docs/triage> | A case in a given state has few legal transitions (ARCHITECTURE §4). Show only those, one key each. Eight tabs and a status menu is the alternative we saw |
| **Views are lenses, not copies.** The same items, filtered, grouped and saved | <https://linear.app/docs/conceptual-model> | One case table serves the analyst queue, the unowned queue, overdue, awaiting approval and the auditor's period view |
| **State lives in the URL.** Filters, tabs, pagination and open panels deep-link; back and forward work | <https://vercel.com/design/guidelines> | An approver is sent a link and must land on exactly the case, tab and evidence the proposer was looking at |
| **Every screen designed in four conditions (empty, sparse, dense, error) and every screen has a next step** | <https://vercel.com/design/guidelines> | PRD E9.2 and E8.3 already require the states; this adds "dense" (10,000 cases) and "a next step" |
| **Spinners delayed and held for a minimum time; optimistic update only when success is likely, with rollback** | <https://vercel.com/design/guidelines> | Lists must not flicker. But a ledger write is never optimistic: the server is the authority (PRD E9.4), so transitions show "recording…" until confirmed |
| **Tabular numerals; hit targets of at least 24 px; visible focus on everything; links are real links** | <https://vercel.com/design/guidelines> | Dense tables of counts, sequence numbers and digests stay aligned and operable at compact row height |
| **Facets with counts beside a typed query.** Click a value to include it; the query bar remains the complete form; views can be saved | <https://docs.datadoghq.com/logs/explorer/facets/> | Answers the reviewers' "repeated searches and filters" complaint: the count is visible before the click |
| **Status is derived by re-analysis, not asserted; dismissal needs a reason; the comment goes on the item's timeline for audit** | <https://docs.github.com/en/code-security/code-scanning/managing-code-scanning-alerts/resolving-code-scanning-alerts> | Same principle as "no proof, no verified status", already familiar to engineers who own the assets |
| **Evidence is shown as the path that leads to the conclusion, grouped under one alert, with where it was observed listed at the side** | <https://docs.github.com/en/code-security/code-scanning/managing-code-scanning-alerts/about-code-scanning-alerts> | Per-vantage observations grouped under one verdict, with recipe and version beside them |
| **A colour system where contrast is guaranteed by construction** (perceptually uniform lightness per hue; any two steps a fixed distance apart meet the text threshold) | <https://stripe.com/blog/accessible-color-systems> | State and severity colours that are provably legible in both themes instead of tuned by eye |
| **A shortcut list on one key; pinned and recent pages; a log of every request with its outcome** | <https://docs.stripe.com/dashboard/basics> | Discoverable shortcuts; operators return to the same few pages; the request log is the model for the ledger view |
| **Graph and context that tell the user where to start** | Snippet: G2 reviews of Wiz praise this and also report a steep learning curve and noisy lists, <https://www.g2.com/products/wiz-wiz/reviews> | Praise is for "tells me where to start", criticism is for volume. Lead with the next action, not the graph. Wiz screens: not seen |

Not verified today and therefore not relied on: Linear's command menu and peek preview (the page returned
404), GitHub's security overview, Datadog's side panel, Vercel's dashboard screens.

**What the good products share, stated as principles for Quittance**

1. The list is the product. Chrome is small; the first row is near the top.
2. One object, one state, one next action. The state machine is shown, not hidden behind tabs and badges.
3. The keyboard is a first-class input and the shortcuts are discoverable.
4. Every claim on screen can be traced to its source in one step.
5. Numbers reconcile: a count is a link to the list it counts.
6. Colour is a system with guaranteed contrast and never the only signal.
7. The URL is the state.
8. The interface is honest about what it does not know (loading, partial, stale, unverifiable).

## 4. Where Quittance can honestly beat both

From the weaknesses above, in order of advantage:

1. **Evidence with provenance** (W-S15, W-S16, W-S18, W-C10, W-C12). Neither competitor was seen to show
   who observed what, from where, when, with which method and version, or how to check it independently.
   This is Quittance's core and must be the best-designed surface in the product.
2. **One lifecycle, visibly** (W-S8 to W-S11, W-S19). Nine states, one word each, with the reason and the
   progress toward the next state on screen.
3. **A next action on every row and every case** (W-S20 to W-S22, W-C1, W-C11).
4. **Rows, not charts** (W-S1, W-S6, W-C1 to W-C6).
5. **Small navigation** (W-S12, W-C9). Quittance v1 has about eight destinations; keep it that way.
6. **Numbers that reconcile and have definitions** (W-S6, W-S7, W-C3, W-C4).

Where Quittance must first reach parity with ShadowMap before claiming anything: URL-held filters, drawer
triage with keys, bulk selection with previewed counts, documented loading, error and empty states.

## 5. Criteria: how we will know the interface is better

Each criterion is checkable on a build with fixture data. "Beats" names the observation it answers.
Thresholds are targets set by this research, not measurements; nothing has been measured yet.

| # | Criterion | How to test | Beats |
|---|---|---|---|
| 1 | **Rows above the fold.** At 1440×900 the default case queue shows at least 14 case rows without scrolling; a density control offers a compact row of 36 px or less | Screenshot test with a 50-case fixture; count rows fully visible | W-S1, W-S2 (about 5 rows); W-C1 (none) |
| 2 | **One state, one word.** Every case shows exactly one of the nine lifecycle states; no label is used for two meanings anywhere in the interface; each state is rendered as icon plus text, and all nine are distinguishable in a greyscale screenshot | String audit against `transitions.go`; greyscale snapshot test | W-S8, W-S9, W-S10, W-S11 |
| 3 | **Nothing unproven looks proven.** `new`, `unverifiable`, `not_reproduced` and `closed_attested` never use the visual treatment of `confirmed` or `closed_verified`; single-vantage results carry a visible label wherever evidence is shown | Component test over every state fixture; rule in the design tokens that the "verified" treatment is bound to two states only | W-S16, W-C12 |
| 4 | **Provenance in one step.** From any verdict, at most one click or key shows: M of N, each vantage and its operator class, recipe and version, parameters, time of each observation, signature status, ledger sequence number and envelope digest (copyable). No response body is ever displayed | Automated check that each field is present for every run fixture; grep for body rendering | W-S15, W-S18, W-C10 |
| 5 | **A next action everywhere.** For every state × role, the case header and the list row show either one primary action or a plain statement of what the system is waiting for and when it will next act. A disabled action states why | Table-driven test: 9 states × 4 roles, assert one of the two is present; no dead controls (PRD E9.1) | W-S20, W-S21, W-C1, W-C11 |
| 6 | **Closure progress is visible.** A `verifying` case shows clean runs achieved out of K, time remaining on the minimum interval, time of the next run and time left in the verification window; a reopened case shows the observation that reopened it | Fixture test for 0 of K, part-way, stalled and regression | W-S19 |
| 7 | **Whole job by keyboard.** Sign in, open the queue, move between cases, open one, read evidence, propose or approve an action and return, with no pointer. One key lists all shortcuts; a command palette reaches every page and every action the role may perform; single-key shortcuts are inactive while typing | End-to-end keyboard-only test; axe check for focus order and visible focus | W-S13, W-S14 |
| 8 | **The URL is the state.** Filters, sort, saved view, selected case, open drawer and its tab are in the URL; reload, back, forward and a link opened by another permitted user restore the same view | End-to-end test: build a view, reload, compare; open in a second session | parity with ShadowMap, extended to the drawer |
| 9 | **Small navigation.** At most eight top-level destinations; no horizontally scrolling navigation at 1024 px or wider; every page reachable in two clicks or one palette query | Route audit; viewport test | W-S12, W-C9 |
| 10 | **Six conditions for every data view.** Loading (skeleton, delayed, no layout shift), empty with a next step, error with retry and a request id, partial (for example a vantage unavailable), no permission, and dense (10,000 cases). No sample data ever | One fixture per view per condition; layout-shift assertion | W-S24, W-C10; PRD E8.3, E9.2 |
| 11 | **Numbers reconcile and are defined.** Every count on the overview is a link to a list whose total equals it; no figure appears twice on one screen; every metric has an on-screen definition; no composite score or grade; no chart whose data would fit in one row of numbers | Automated click-through equality test; review checklist | W-S5, W-S6, W-S7, W-C3, W-C4, W-C5 |
| 12 | **Legible by construction.** WCAG 2.2 AA in light and dark themes; text contrast at least 4.5:1 and non-text 3:1, verified from the tokens; state and severity never signalled by colour alone; at most four semantic hues and one accent on a screen; tabular numerals in every numeric column | Token contrast test; axe with zero serious or critical violations on every route; hue count in snapshot review | W-S17, W-C6, W-C7 |
| 13 | **Fast at size.** On a 10,000-case fixture a filter or sort change paints in under 200 ms at the 95th percentile and the drawer opens in under 100 ms on the reference machine; lists are virtualised or paginated by cursor | Performance test in CI on the built application; report as measured | reviewers on slow investigation; PRD §7 |
| 14 | **Usable at three widths.** At 375, 768 and 1440 px there is no horizontal page scroll; the queue, a case, its evidence and an approval can be completed at 375 px; touch targets are at least 44 px there | Viewport end-to-end tests | W-S24; PRD E9.3 |
| 15 | **Decisions show their consequences.** Approval, risk acceptance and closure attestation each present on one screen: the evidence, the proposer, the intent digest, the expiry, the four-eyes status and exactly what will be written to the ledger. Bulk actions show the count and the state breakdown before confirmation, and never apply an illegal transition silently | Fixture test of each dialog; bulk test with a mixed-state selection | W-S22; parity with ShadowMap bulk preview |

Secondary checks that support the above: absolute UTC time available on every relative time; deadlines
(SLA due, approval expiry, proof expiry) shown as time remaining with a distinct overdue treatment; ids,
digests and fingerprints in monospace with middle truncation and one-click copy; destructive or
ledger-writing controls never placed where a neighbouring shortcut could trigger them.

## 6. Limits of this research

- No hands-on use of any product. Everything about behaviour comes from documentation or screenshots.
- ShadowMap's alert drawer and detail page, the surfaces most comparable to a Quittance case, are
  documented but not seen.
- CloudSEK's working screens are not seen at all; no public product documentation was found.
- Screenshots show demonstration data and may not match the current release.
- G2 and Gartner Peer Insights were read only through search summaries and the AWS Marketplace
  republication; one page of reviews (of 140) was read in full.
- No independent usability feedback exists for ShadowMap, so the comparison there is ours alone.
- Row counts and pixel positions were estimated from scaled screenshots and are approximate.
