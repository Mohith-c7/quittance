# ADR 0011 — Notes from implementing the intake of findings

- Status: Proposed, for the phase 4A gate
- Date: 2026-12-24
- Author: Backend Engineer
- Input: `docs/architecture/finding-mapping.md`, `recipes.md`, `evidence-spec.md` section 4.6, requirements E5.1 to E5.3

Scope: reading, normalising, mapping and fingerprinting findings, and the decision what a finding does to a case.
No tables, endpoints or screens. `finding-mapping.md` was updated in the same change; this records why.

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
  the same finding on every port of a host name. No fingerprint is stored yet, so this needs no new version.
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

## Consequences to know about

- **Raw output.** nuclei includes requests and responses by default, so findings with large responses are
  rejected as `line_too_long`. The upload screen should tell people to use `-omit-raw`.
- **Other URL schemes.** Section 3 accepts only `http` and `https`, so `wss://` findings are rejected as
  `invalid_hostname`, although their host may be one of the organisation's.
- **Open: what a `tcp` finding confirms.** Section 4.2 maps every one to `tcp.port_open`, also if the template tested
  what the service says. The row is implemented as written, and the section now states the limit. The architect
  should confirm or narrow the row before the first case is created.
- **Cost.** The most expensive files found take 8 to 9 seconds to read on the busy development machine: 10 MiB, about
  14,000 lines, each with a name of 4 labels of 60 to 62 different Chinese characters. Names with characters that
  the mapping lengthens (U+FDFA, U+3316) take 4 to 8 seconds; before the second check, a reviewer measured up to 35. The
  endpoint should therefore pass the context of the request, read the file before it opens a transaction, and limit how
  many it reads at once.
- **A higher severity leaves no trace in the ledger.** A further finding can raise the severity of a case, but
  `finding_added` has only `source`. If the change should be provable, the evidence specification has to say how.
- **Unicode versions.** Lowercasing titles and converting names follow the tables of the Go version. A new version can
  give a title or name with newly defined characters another fingerprint.
