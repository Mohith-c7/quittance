# ADR 0011 — Notes from implementing the intake of findings

- Status: Accepted (CTO, phase 4A gate, 2026-12-24)
- Date: 2026-12-24
- Author: Backend Engineer
- Input: `docs/architecture/finding-mapping.md`, `recipes.md`, `evidence-spec.md` section 4.6, requirements E5.1 to E5.3

Scope: reading, normalising, mapping and fingerprinting findings, and the decision what a finding does to a case.
No tables, endpoints or screens. `finding-mapping.md` was updated in the same change; this records why. The points that
the first version left open are decided in "Decided at the gate", which also changes `evidence-spec.md` and the state machine
in ARCHITECTURE.md.

## Corrections to the specification

- **A new reason, `not_a_match`.** With `-matcher-status`, nuclei also writes a line for each template that did not
  match (`matcher-status: false`, no `matched-at`). The fallback to `host` would have turned each into a finding, which
  is the opposite of what nuclei said. No existing reason says this, so the closed list has one more. A line without
  the member counts as a match.
- **A finding that matched with a query is not mapped** (`query_required`). Section 2 removes the query and section 4.2
  looked only at the path, so `/l.php?act=phpinfo`, which the template `phpinfo-files` requests, would have been checked
  as `/l.php` and could have been recorded as not reproduced. The cost is that a finding whose query did not matter
  is unverifiable too.
- **Order of the steps in section 3.** An IP address is not a valid host name, so the step for host names would have
  given the wrong reason. Addresses are recognised first, and again after the conversion, which turns full-width digits
  into ASCII ones. Forms such as `0x7f.1` and `2130706433` are `invalid_hostname`.
- **`line_too_long` and "over-limit files are refused whole"** contradict each other for lines. The reason exists, so a
  long line is rejected on its own; size and number of lines refuse the file.
- **Path parameters are removed like the query.** The specification kept them, but `;jsessionid=…` is a session id, and
  the path of a mapped finding goes into the ledger for good. Such a finding is unverifiable
  (`path_parameters_required`), because the rest of the path is not what nuclei requested.
- **The port is part of the fingerprint of an unverifiable finding.** Without it, one attestation or risk acceptance covered
  the same finding on every port of a host name. No fingerprint is stored yet, so this needs no new version. Scheme and
  path are not part of it. See "Decided at the gate".
- **`ds-store` also looks for `DSDB`.** The template accepts either signature, so `Bud1` alone could have recorded
  as not exposed what nuclei had found. The extra headers that the template requires are still left out.
- **Stored text is limited and shown as it is.** The path of `matchedAt` had no limit, and invisible characters could
  reorder a title on the screen or split a case in two.

The nuclei version checked, v3.11.1, is in `finding-mapping.md`. The fixture `testdata/nuclei.jsonl` was written by hand
after that source; it is not the output of a run.

## Decisions

- **Place of the host name conversion.** There was a check for the normal form (`netguard.ValidHostname`) but nothing
  that produces it. `NormaliseHostname` is next to it, because `assets` and `cases` may both import that package, and
  the two functions have to agree. It uses `golang.org/x/net/idna`, a package of a module that was already needed.
- **Not `idna.Lookup`.** That profile refuses underscores and names such as `r3---sn-….example.com`, which exist and
  which the recipes accept. The settings are those of browsers; `ValidHostname` decides afterwards.
- **No public suffix check here.** Findings are compared with the organisation's domains. That a domain is not a public
  suffix has to be ensured where domains are added, in `assets`. No such code exists yet.
- **Results are returned at the end, not line by line,** because a file over a limit is refused whole. The raw line
  is only in the read buffer; the decoder has no member for anything that is not used.
- **Hostname quota.** `Upload.LimitHostnames` is pure too: the caller says which host names exist and how many may be
  added. The first lines win.
- **The length of a name is checked twice,** before the mapping of UTS #46 and between it and the encoding as
  punycode, whose time grows with the square of the length. The mapping makes 18 characters of U+FDFA.
- **`ReadNuclei` takes a context** and looks at it before every line, so that a request that has ended stops the work.
- **A refused mapping keeps its explanation.** `Mapping.Detail` is the text of the recipe's `ParamError`, which has
  fixed wording and does not repeat values. The endpoint for manual findings should show it as a validation error
  instead of creating an unverifiable case.
- **Import boundary.** The six files may import only a fixed list of packages, without storage, HTTP, files and
  logging. The rule is per file because handlers and SQL will be in the same package.

## Decided at the gate

- **A `tcp` finding is mapped only if its template claims reachability.** The first version mapped every one to
  `tcp.port_open`. An open port would then have confirmed `exposed-redis`, whose claim is access without a password, and
  switching on a password would never have closed the case. The architect decided that a finding is mapped only if the
  recipe tests what it claims. The templates that qualify are a named table (finding-mapping.md, section 4.7), read one by
  one; every other `tcp` finding is `unverifiable` with the cause `no_mapping`. The cost is that most network
  findings are not checked. An analyst can still ask for a check of any port.
- **One mapping version.** The rows for certificates and aliases (ADR 0009) were written as version 2. Nothing had been released
  and no case existed, so versions 1 and 2 are merged into version 1. The numbering starts to matter with the first
  release.
- **A recipe that is not offered yet has a cause of its own**, `recipe_not_offered`. At present this is `tls.certificate`.
  Mapping to it anyway would create cases that no job can check; `no_mapping` would be untrue. Once the recipe is offered, the
  same table maps the finding, without a new version, and a new finding creates a case with the recipe beside the old one.
- **A case that stays `new` can be attested.** ADR 0009 left cases that no check can decide. When `reproduce_status` is
  `exhausted`, an approver or admin may attest the closure, under the four-eyes setting, as for an unverifiable case.
  The verifier requires at least one undecided reproduction verdict since the case last became `new`, and none that
  saw the exposure, so that an attestation cannot replace a check that nobody tried or contradict one that decided. That the
  retries were exhausted is known to the server only. Rejected: moving such a case to `unverifiable` first,
  because it has a recipe, and the ledger would say something untrue. The verifier enforces that too: `state_changed` from `new`
  to `unverifiable` was legal for every case, so this detour would have led to an attestation without an attempt, even after a
  confirmed exposure. It is now legal only for a case without a recipe, which needs it when a risk acceptance ends. (A
  pack that did not show whether the case has a recipe still verified at this point. See "Decided after the gate".)
- **A recurrence goes back to where the closure was attested.** `recurrence` says so in `to`, which was always
  `unverifiable` before. A case attested from `new` is checked again. The state is not a free choice of the server: the
  verifier compares it with the attestation if that is disclosed. `Attach` therefore needs to be told the state, and the table
  of statements has to keep it.
- **`finding_added` can carry `severity`**, that of the finding, not that of the case. The severity of the case follows
  from its events, so the two cannot contradict each other. The member is optional, because packs written before it, such as the
  golden pack, have to keep verifying. The verifier shows the result, and says "at least" if entries are not disclosed.
- **The port of `matchedAt` stays part of the fingerprint of an unverifiable finding; scheme and path stay out.** As a consequence the
  same title entered for `www.example.com` and for `https://www.example.com` gives two cases, without a port and with
  port 443. This is accepted: a bare host name does not say which service was meant. Two cases cost a second statement by a person,
  while one would let a statement about one service silently cover another. The path stays out because one weakness is
  often reported for many paths, and whoever attests has to be shown all of them (finding-mapping.md, section 5). The request
  to confirm this rule named the path as part of the fingerprint too. It never was, so this record describes the rule as it is
  specified, implemented and tested. Adding the path would be a change of the fingerprint, which the architect would have to decide.
- **The second length check of `NormaliseHostname`** changes no result, only the time that a hostile name costs, so no test
  noticed its removal. The encoding is now a parameter of an internal function, and a test sees which names reach it.

## Decided after the gate

- **A case without a recipe can never be verified** (E5.3). The verifier enforced only the other direction: it took any run as
  proof of a recipe, so a case created as `unverifiable` could be risk-accepted, become `new`, be reproduced and end as
  `closed_verified`. A run of such a case is now refused (`run-without-recipe`), and so are the states that only a run
  leads to. The rule is `rules.CheckWithoutRecipe`, for the server to use as well.
- **Every run is compared with the `created` event.** This was the case only for reproductions, and only when `created` happened to be
  disclosed. Re-checks were compared with the confirming run, and verification runs only when they counted toward a closure, so
  a run with another check went unnoticed when no closure followed. `rules.CheckRun` now covers all four kinds. As a result, a run
  with another check is reported at its own entry as `observation-mismatch`, before a closure can be reported as `closure-check-mismatch`.
- **A pack discloses `created` with every run, verified closure and attestation**, wherever its range begins. Without it neither rule can
  be checked. This makes partial packs from earlier builds invalid. None had been released, and the golden pack, which has the full range,
  verifies unchanged. The entry adds the source of the finding, and its severity, time and actor, to what is shared.
- **A withheld "became new" entry is reported and no longer refused if `created` made the case `new` too.** The verifier cannot tell which of the two an
  attempt followed. Whoever made the pack could get the same result before by including `created`.

## Consequences to know about

- **Raw output.** nuclei includes requests and responses by default, so findings with large responses are
  rejected as `line_too_long`. The upload screen should tell people to use `-omit-raw`.
- **Other URL schemes.** Section 3 accepts only `http` and `https`, so `wss://` findings are rejected as
  `invalid_hostname`, although their host may be one of the organisation's.
- **Cost.** The most expensive files found take 8 to 9 seconds to read on the busy development machine: 10 MiB, about
  14,000 lines, each with a name of 4 labels of 60 to 62 different Chinese characters. Names with characters that
  the mapping lengthens (U+FDFA, U+3316) take 4 to 8 seconds; before the second check, a reviewer measured up to 35. The
  endpoint should therefore pass the context of the request, read the file before it opens a transaction, and limit how
  many it reads at once.
- **Unicode versions.** Lowercasing titles and converting names follow the tables of the Go version. A new version can
  give a title or name with newly defined characters another fingerprint.
