# Finding mapping, version 1

Status: binding for implementation (entry condition for Phase 4). Package: `internal/cases`.

A finding is a claim from an outside source. This document defines what is kept from a finding, how its
target is normalised, how it becomes a case, and which findings can be turned into a check recipe so that
Quittance can reproduce them. Anything not mapped here is `unverifiable`.

The mapping table is versioned. A change to it is a new version recorded in this file; the version in
force is stored on each case at creation (`mappingVersion`).

## 1. Sources

| Source | How it arrives | Identity recorded |
|---|---|---|
| `manual` | A signed-in analyst enters it in the web app | the user |
| `nuclei` | Upload of a nuclei JSONL results file | the uploader and the file's SHA-256 |
| `api:<name>` | Generic JSON API with an API key (Phase 5) | the key and the caller-supplied source name |

## 2. What is stored from a finding

Only these members are stored; everything else is discarded at the door and never logged:

`source`, `sourceRuleId` (nuclei: `template-id`), `title` (nuclei: `info.name`, truncated to 200
characters), `severity` (`critical`, `high`, `medium`, `low`, `info`; unknown values become `info`),
`target` as normalised below, `matchedAt` reduced to scheme, host, port and path (query string and
fragment removed), `observedAt` (nuclei: `timestamp`), and `type` (nuclei: `type`).

From nuclei output the members `request`, `response`, `curl-command`, `extracted-results`, `interaction`,
`meta` and `matcher-name` values are never stored: they routinely contain the secret that was found.

The implementer MUST confirm the nuclei member names against the `ResultEvent` structure in the nuclei
source (`pkg/output`) at implementation time and record the nuclei version checked.

## 3. Target normalisation

1. Take the host from `matchedAt` (or `host` / `url` when `matchedAt` is absent). Accept a bare
   hostname, `host:port`, or an `http`/`https` URL.
2. Lowercase; strip one trailing dot; convert to A-label form with IDNA lookup rules; reject anything
   that is not a valid hostname afterwards.
3. Reject IP-literal targets (reason `ip_target_not_supported`).
4. Find the organisation's domain that is the longest suffix of the hostname on a label boundary.
   None: reject (reason `outside_organisation_domains`).
5. Create the hostname row under that domain if it does not exist (subject to the hostname quota).

Each uploaded line is accepted or rejected independently. The response reports the number accepted,
the number rejected, and for each rejection the line number and reason. Reasons are a closed list:
`invalid_json`, `missing_target`, `invalid_hostname`, `ip_target_not_supported`,
`outside_organisation_domains`, `hostname_quota_exceeded`, `line_too_long`.

Upload limits: 10 MiB per file, 64 KiB per line, 20,000 lines; over-limit files are refused whole.

## 4. Mapping to recipes

### 4.1 Manual findings

The analyst chooses one of: a port (`tcp.port_open`), a path with a matcher (`http.path_exposed`, using
one of the named matchers in §4.3 or a custom `contains` pattern), or "cannot be checked by Quittance"
(`unverifiable`).

### 4.2 nuclei findings

| Condition | Recipe and parameters |
|---|---|
| `type` is `tcp` and `matchedAt` has a port | `tcp.port_open` with that port |
| `type` is `http`, `template-id` is in §4.3, and the path of `matchedAt` satisfies that row's path rule | `http.path_exposed` with scheme, port and path from `matchedAt`, `expectStatus` `[200]`, and that row's matcher |
| anything else | `unverifiable` |

### 4.3 Named HTTP matchers (version 1)

Template ids, paths and match conditions were read from the `projectdiscovery/nuclei-templates`
repository on 2026-12-24. Each matcher is a simplification of the template's conditions into one
pattern; where the template has extra exclusions (for example "body is not an HTML page") Quittance's
pattern is the positive condition only, so Quittance can confirm slightly more than nuclei would.
That direction is safe: the result is still an observed match of the stated pattern.

| Matcher id | nuclei `template-id` | Path rule | Kind | Pattern |
|---|---|---|---|---|
| `git-config` | `git-config` | ends with `/.git/config` | regex | `\[(core\|credentials)\]` |
| `dotenv` | `laravel-env` | last segment starts with `.env` | regex | `(?mi)^(APP_(NAME\|ENV\|KEY\|DEBUG\|URL\|PASSWORD)\|DB_(HOST\|PASSWORD\|DATABASE))=` |
| `phpinfo` | `phpinfo-files` | ends with `.php` | regex | `PHP Version` |
| `apache-server-status` | `apache-server-status` | is `/server-status` or `/server-info` | regex | `Apache Server (Status\|Information)` |
| `ds-store` | `ds-store-file` | ends with `/.DS_Store` | contains | `Bud1` |

(The `\|` above is a literal `|` escaped for the table.)

## 5. Fingerprint and dedupe

```
mapped:        SHA-256( LP("v1") LP(org_id) LP(hostname) LP(recipe_id) LP(recipe_version) LP(canonical_params) )
unverifiable:  SHA-256( LP("v1u") LP(org_id) LP(hostname) LP(source) LP(source_rule_id) LP(normalised_title) )
```

`LP(x)` is the 4-byte big-endian length of `x` followed by its UTF-8 bytes, so fields cannot run into
each other. `canonical_params` is the recipe's parameters serialised with members in a fixed order
defined by the recipe (defaults filled in). `normalised_title` is the title lowercased with runs of
whitespace collapsed.

A finding whose fingerprint matches an existing case is attached to it (`finding_added`). If that case
is `not_reproduced` it returns to `new`; if `closed_attested` it becomes `unverifiable` and a recurrence
is recorded; if `closed_verified` an immediate regression run is scheduled (the finding itself never
reopens a verified case — only an observation does).

## 6. Severity

The case takes the highest severity among its findings. Severity never affects verification; it affects
the SLA due date and ordering only.

## 7. Required tests

Every row of §3's reason list; every branch of §4.2; each matcher in §4.3 against a fixture body that
should match and one that should not; that discarded nuclei members are absent from the database, logs
and ledger after an upload containing a canary secret in `response`, `request`, `curl-command` and
`extracted-results`; fingerprint stability and field-separation (two inputs that differ only in where a
boundary falls produce different fingerprints); each dedupe branch in §5.
