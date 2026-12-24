# Finding mapping, version 1

Status: binding for implementation (entry condition for Phase 4). Package: `internal/cases`. ADR 0011 records what the
implementation settled, ADR 0009 the rows for certificates and aliases.

A finding is a claim from an outside source. This document defines what is kept from a finding, how its
target is normalised, how it becomes a case, and which findings can be turned into a check recipe so that
Quittance can reproduce them. Anything not mapped here is `unverifiable`.

The mapping table is versioned. A change to it is a new version recorded in this file; the version in
force is stored on each case at creation (`mappingVersion`).

| Version | Content |
|---|---|
| 1 | Network templates that claim reachability (§4.7), named HTTP matchers (§4.3), certificate templates (§4.4), alias templates (§4.5), and the manual choices for the four recipes (§4.1) |

Until 2026-12-24 this document had a version 2 for the certificate and alias rows. No version had been released and no
case existed, so the two were merged into version 1. From the first release on, every change is a new version. What a
new version means for existing cases is in §4.6.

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
`target` as normalised below, `matchedAt` (nuclei: `matched-at`) reduced to scheme, host, port and path (user
information, path parameters, query string and fragment removed), `observedAt` (nuclei: `timestamp`), and `type` (nuclei: `type`).

- In `title`, `sourceRuleId` and `type` a control character, U+2028 and U+2029 become a space, invisible characters
  and white space at the ends are removed, and the limit of 200 characters applies to each. Invisible characters are those
  with the Unicode property `Bidi_Control`, U+00AD, U+200B, U+2060 and U+FEFF: they reorder text on the screen or make
  two titles differ that look the same. U+200C and U+200D stay, because some scripts need them.
- In the path of `matchedAt` control characters, the same invisible characters, invalid UTF-8 and white space at the
  end are percent-encoded. At most 2,048 bytes of the result are kept, and it is recorded that the path was cut.
- A path parameter is everything from `;`, or `%3B`, to the end of a segment of the path. Servlet containers put session
  ids there (`;jsessionid=…`), and a path becomes part of the ledger. It is recorded that there was one. A secret that is a
  whole segment, such as a token in a link, cannot be recognised and stays.
- `severity` is compared without regard to case. nuclei also has the severity `unknown`, which becomes `info`.
- `observedAt` is absent if `timestamp` is not an RFC 3339 time. Nothing relies on it.
- `matchedAt` is absent if nuclei gives none; `host` and `url` name only what was scanned. For a manual finding it is
  the target that the analyst entered, if that has a scheme or a port, and absent for a bare host name.

From nuclei output the members `request`, `response`, `curl-command`, `extracted-results`, `interaction`,
`meta` and `matcher-name` values are never stored: they routinely contain the secret that was found. The same
holds for every member not named above, `template-encoded`, `req_url_pattern`, `analyzer_details` and `error` included.

**Member names checked** on 2026-12-24 against `ResultEvent` in `pkg/output/output.go` of nuclei v3.11.1, commit
`a8c88feb4a1c8e961b7902534ce3af97e9d524a4`, together with `pkg/model`, the severities and the names of the protocols
(`pkg/templates/types`). All names used here exist. The source adds the following:

- `matcher-status` is `false` on lines that nuclei writes for templates that did **not** match, when it runs with
  `-matcher-status`. Such a line is not a finding and is rejected (`not_a_match`). The member itself is not stored.
- The type of network templates is `tcp`, and their `matched-at` is `host:port`.
- nuclei writes the raw request and response by default, with up to 1 MiB of the response, so many lines are longer
  than the limit of section 3. Files should be made with `-omit-raw`.

## 3. Target normalisation

1. Take the host from `matchedAt` (or `host`, then `url`, when `matchedAt` is absent). Accept a bare
   hostname, `host:port`, or an `http`/`https` URL. A URL without a port gets the default port of its scheme and one
   without a path the path `/`. Any other form, a port outside 1 to 65535, and a backslash in the authority of a URL
   (software disagrees about the host it names) are rejected as `invalid_hostname`.
2. Reject IP-literal targets (reason `ip_target_not_supported`), before and after the next step.
3. Lowercase; strip one trailing dot; convert to A-label form with IDNA lookup rules (UTS #46 as browsers apply it:
   underscores, and hyphens in the third and fourth place, are permitted); reject anything that is not a valid
   hostname afterwards. `netguard.NormaliseHostname` does steps 2 and 3 for the whole product.
4. Find the organisation's domain that is the longest suffix of the hostname on a label boundary.
   None: reject (reason `outside_organisation_domains`).
5. Create the hostname row under that domain if it does not exist (subject to the hostname quota).

Each uploaded line is accepted or rejected independently. The response reports the number accepted,
the number rejected, and for each rejection the line number and reason. Reasons are a closed list:
`invalid_json`, `not_a_match`, `missing_target`, `invalid_hostname`, `ip_target_not_supported`,
`outside_organisation_domains`, `hostname_quota_exceeded`, `line_too_long`. No reason and no error quotes the line.

`invalid_json` also covers a line that is not one JSON object, a member of section 2 with another type than in
nuclei, a member name that occurs twice, and invalid UTF-8. Blank lines are skipped but counted. One UTF-8 byte order
mark at the start of the file, which some Windows tools write, is skipped; it counts for the size and the SHA-256.

Upload limits: 10 MiB per file, 64 KiB per line (without the line feed), 20,000 lines. A file over the size or the
number of lines is refused whole; a line that is too long is rejected on its own (`line_too_long`).

## 4. Mapping to recipes

### 4.1 Manual findings

The analyst chooses one of: a port (`tcp.port_open`), a path with a matcher (`http.path_exposed`, using
one of the named matchers in §4.3 or a custom `contains` pattern), a certificate
(`tls.certificate`, with a port and at least one defect; the form preselects all four), an alias that leads nowhere
(`dns.dangling_cname`), or "cannot be checked by Quittance" (`unverifiable`). The form offers a choice only while its recipe
is offered (§4.2). An analyst can ask for the check of any port: then the claim is that the port accepts connections. The
path rules of §4.3 are about what nuclei templates request and do not apply. A custom pattern has the matcher id `custom`; like all parameters it becomes
part of the ledger, so it must not be a secret. `expectStatus` is `[200]`. The analyst states the path to check
separately; that of `matchedAt` is only a record of what was entered as the target.

### 4.2 nuclei findings

A finding is mapped only if the recipe tests what the finding claims.

| Condition | Recipe and parameters |
|---|---|
| `type` is `tcp`, `template-id` is in §4.7, and `matchedAt` has a port | `tcp.port_open` with that port |
| `type` is `http`, `template-id` is in §4.3, the path of `matchedAt` satisfies that row's path rule, and `matchedAt` had no query and no path parameters and was not cut | `http.path_exposed` with scheme, port and path from `matchedAt`, `expectStatus` `[200]`, and that row's matcher |
| `type` is `ssl`, `template-id` is in §4.4, and `matchedAt` has a port | `tls.certificate` with that port and that row's defect |
| `type` is `dns` and `template-id` is in §4.5 | `dns.dangling_cname` with `{}` |
| anything else | `unverifiable` |

The query matters because no recipe sends one. `phpinfo-files` also requests `/l.php?act=phpinfo`; a check of `/l.php`
would look at something else and could record the exposure as not reproduced. The same holds for a path without its
parameters and for the start of a path.

**Why most `tcp` findings are not mapped.** `tcp.port_open` tests that a port accepts connections. That is the claim of a
template that reports a service as reachable, and of no other. `exposed-redis` claims access without a password: an open
port would confirm that although nobody looked, and switching on authentication, which fixes it, would never close the
case. So a `tcp` finding is mapped only if its template is in the verified table of §4.7. Every other one is `unverifiable` with the
cause `no_mapping`, `exposed-redis` included.

All mapped findings on a port of a host name share one case, whatever service their templates name. Which service
answers is not checked. Whatever shows such a case MUST say that "the port accepts connections" is what was confirmed or
closed, and MUST NOT present the name of the service in the title as confirmed.

**A recipe that is not offered.** A row can lead to a recipe for which no jobs may be created yet, because it is not in
`recipes.All()`. At present that is `tls.certificate` (recipes.md, section 5.3). A finding with such a row is `unverifiable`
with the cause `recipe_not_offered`, and the detail names the recipe. The same holds for a manual finding; its endpoint
SHOULD answer with a validation error instead of creating the case. A missing row or a missing port is reported before
this cause, because offering the recipe would not help there.

Offering the recipe later does not change the table and needs no new mapping version. From then on every finding with such
a row is mapped. An existing case is not mapped again (§4.6): it has the fingerprint of an unverifiable finding, so
the next finding of the same kind creates a second case, with the recipe, beside it. The mapper refuses to start if one of the
other three recipes of the table is missing, because that is a defect of the program.

The recipe validates the parameters and returns their canonical form. If it refuses them, the finding is
`unverifiable`; it is not an error, and the other lines are not affected. Every unverifiable finding has a cause
from a closed list, which is stored on the case:

| Cause | Meaning |
|---|---|
| `declared_unverifiable` | the analyst chose "cannot be checked by Quittance" |
| `no_mapping` | no row for the type or the template |
| `no_port` | a `tcp` or `ssl` finding whose template has a row, without a port |
| `path_too_long` | the path of `matchedAt` was cut |
| `path_mismatch` | the path rule is not satisfied |
| `path_parameters_required` | `matchedAt` had path parameters |
| `query_required` | `matchedAt` had a query |
| `unknown_matcher` | a manual finding names a matcher that does not exist |
| `refused_by_recipe` | the recipe refused a parameter; the detail names it and the rule, not the value |
| `recipe_not_offered` | the finding has a row, but no jobs may be created for its recipe yet; the detail names the recipe |

### 4.3 Named HTTP matchers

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
| `ds-store` | `ds-store-file` | ends with `/.DS_Store` | regex | `Bud1\|DSDB` |

(The `\|` above is a literal `|` escaped for the table.)

### 4.4 Certificate templates

Read on 2026-12-24 from `projectdiscovery/nuclei-templates` (MIT) at commit
`3f130a3796fd5cccfddc640a7177ef9e90a493df`. The templates only name a field; what it means was read in the source
of `projectdiscovery/tlsx` v1.2.2 (`pkg/tlsx/clients`), the version in the `go.mod` of nuclei v3.11.1. For these
templates nuclei writes `ssl` as `type` and `host:port` as `matched-at` (`pkg/protocols/ssl/ssl.go`).

| nuclei `template-id` | Its condition, and what the field means | Watched defect | Where nuclei and the recipe differ |
|---|---|---|---|
| `expired-ssl` | `expired`: the leaf's `notAfter` has passed | `expired` | Within 5 minutes of `notAfter` the recipe is inconclusive |
| `mismatched-ssl-certificate` | `mismatched`: neither the common name nor an alternative name fits the host | `name_mismatch` | The recipe ignores the common name, so it finds a mismatch wherever nuclei does, and in some more cases |
| `self-signed-ssl` | `self_signed`: the leaf has no authority key id, or one that equals its own key id | `untrusted_chain` | See below |
| `untrusted-root-certificate` | `untrusted`: the server sent a self-signed CA certificate that is not in the root list of tlsx | `untrusted_chain` | If the leaf also has a path to a trusted root, clients accept it and so does the recipe. The root lists differ |

`self-signed-ssl` is mapped although no defect has that name. Its field is an indirect sign that no authority
vouches for the certificate, and exactly that is what `untrusted_chain` tests, directly. The case therefore states
an untrusted chain, never "self-signed", unless the fact `selfSigned` says so. A self-signed certificate that the
vantage point trusts is `not_exposed`.

Each finding watches only its own defect. Otherwise a finding "expired" could be confirmed by a wrong name, which
nobody reported.

Not mapped, because the recipe does not test the condition: `revoked-ssl-certificate` (revocation);
`kubernetes-fake-certificate` and `traefik-default-certificate` (names in the certificate, which are not read; such
a certificate usually has a mismatch and an untrusted chain too, for which the templates above report it
separately); `deprecated-tls`, `tls-version`, `weak-cipher-suites` and `insecure-cipher-suite-detect` (protocol
settings); all other templates below `ssl/`.

### 4.5 Alias templates

Same date and commit as §4.4. All three query A records. nuclei writes `dns` as `type` and the host name without
port as `matched-at` (`pkg/protocols/dns`).

| nuclei `template-id` | Its condition | Where nuclei and the recipe differ |
|---|---|---|
| `detect-dangling-cname` | The answer says NXDOMAIN and has a CNAME record | The recipe looks up A and AAAA and is inconclusive if the two contradict each other. It adds the kind of missing name, and gives `not_exposed`, reason `alias_within_domain`, if the target is an alias of a missing name in its own domain |
| `elasticbeanstalk-takeover` | NXDOMAIN and an alias to `<name>.<region>.elasticbeanstalk.com` | The recipe accepts more regions |
| `azure-takeover-detection` | NXDOMAIN and an alias that contains one of 15 Azure suffixes | The recipe confirms that the name does not exist, normally with reason `alias_target_not_found`. It does not confirm the template's claim that the name can be taken over |

If the name exists by the time of the check, the recipe is `inconclusive` (`alias_target_exists`), and the finding is
not dismissed as not reproduced: the name may have been repaired, or taken by a stranger, and nobody can see which
(recipes.md, section 6.6). The case stays `new`. That is also so for a finding that was wrong from the start. If the alias
is removed, the check can decide. Otherwise, once automatic reproduction has ended without a result, an approver or
admin may attest the closure (ARCHITECTURE.md, section 4); that never counts as verified.

The title of a finding ("… Takeover Detection") is the claim of its source. The interface shows the reason of the
observation next to it.

Not mapped, and therefore `unverifiable`:

- `aws-bucket-takeover`, although the recipe knows S3. The template matches a text on the page wherever it comes
  from, and does not look at the DNS. For a target that reaches S3 through an alias record that shows only
  addresses, the recipe would answer `not_exposed` (`no_alias`), and a real finding would be dismissed as not
  reproduced. Through a CDN with an alias of its own it would answer `inconclusive` (`alias_target_exists`), and the
  finding would never be settled. The finding does not say which case it is. An analyst who sees a CNAME to S3 can enter the finding by
  hand (§4.1).
- `github-takeover` and all other templates below `http/takeovers/`: their services are not in recipes.md, section
  6.4. (`github-takeover` also matches pages of sites that exist but lack an index file.)
- `servfail-refused-hosts`, `gcloud-dns-dangling-records`: other conditions.

### 4.6 What a new version means for existing cases

- The mapping version decides only what happens when a finding *creates* a case. A case keeps its recipe, version,
  parameters and `mappingVersion`. Recipe and parameters are in its signed `created` event, and the closure rule
  compares every later observation with those that reproduced the case (evidence-spec.md, sections 4.6 and 7.2). No
  case is mapped again.
- The version is not part of the fingerprint (§5). For findings that two versions map in the same way nothing
  changes: a new one joins the existing case.
- A finding that was left `unverifiable`, and that a later version maps or whose recipe is offered now (§4.2), has a
  different fingerprint now. If the same scan is uploaded again, a new case with a recipe is created beside the old
  one, which stays `unverifiable`. This is intended: the old case may carry a risk acceptance or an attestation that was made without a check. Somebody with
  the permission can end the old case with a closure attestation that names the new one.
- A row is never removed or given a new meaning in place.

### 4.7 Network templates that claim reachability

Same date and commit as §4.4. Each template was read by itself, and each has the type `tcp`. A template is in the table
only if its claim is that the service is reachable or present on the port, and only for services that seldom have a
reason to be on the internet: databases, remote administration and file sharing. The templates give all of them the
severity `info`.

| nuclei `template-id` | What it matches | Why the claim is reachability |
|---|---|---|
| `mysql-detect` | after an empty line, an answer with `mysql` | "MySQL instance was detected." No login is tried |
| `mongodb-detect` | an answer to `isMaster` with `logicalSessionTimeout` or `localTime` | "MongoDB service was detected." No database is read; access without a password is another template, `mongodb-unauth` |
| `redis-detect` | an answer to `info` with `DENIED Redis`, `CONFIG REWRITE` or `NOAUTH Authentication` | "Redis service was detected." These are refusals: the server is there and does not let the scanner in. Access without a password is another template, `exposed-redis` |
| `cql-native-transport` | the error `valid or unsupported protocol` | "CQL Native Transport Detect": the protocol of Cassandra answers on the port. The request is not valid, so nothing but an error can come back |
| `rdp-detection` | one of nine confirmations of an RDP connection request, each known from a version of Windows (see below) | "Windows Remote Desktop Protocol was detected." The exchange is before any login. That the matcher names Windows versions is not part of the claim |
| `vnc-service-detect` | `RFB`, the greeting of the protocol | "A Virtual Network Computing (VNC) service was detected." |
| `telnet-detect` | `Telnet` and `Login authentication` | "Telnet Detection". What it matches is the login prompt |
| `famatech-radmin-detect` | the start of the answer to a Radmin handshake | "Detected the Famatech Radmin service" |
| `mikrotik-routeros-winbox` | an answer of 35 or 51 bytes in the framing of WinBox | "Detected MikroTik WinBox management service" |
| `mikrotik-routeros-api` | the message `not logged in` in the framing of the API | "MikroTik RouterOS API was detected." The message is a refusal |
| `rsyncd-service-detect` | `RSYNCD: ` and `ERROR: protocol startup error` | "Rsyncd service was detected." No module is listed or read |
| `afp-server-detect` | `AFP` and `DHCAST` in the answer to a status request | "AFP Server Detect". The status is what a server tells every client before a login |

Some templates declare words as hexadecimal that are not. nuclei v3.11.1 then looks for the word as it is written
(`pkg/operators/matchers/compile.go`). In `rdp-detection` this concerns the first matcher, whose word has 11 digits: it
looks for these digits as text, which no confirmation contains. The other nine words are valid, and one of them is enough. So the template
misses servers that answer in another way, but its claim, and what is mapped, stay the same.

Not in the table, although they are `tcp` templates on such services:

- Templates that claim more than reachability. `exposed-redis`, `mongodb-unauth`, `unauth-psql`, `clickhouse-unauth` and
  `exposed-zookeeper` claim access without authentication; `mysql-native-password` claims a weak login method, and
  `memcached-stats` that statistics are disclosed. The recipe tests none of this.
- `pgsql-detect`. Its description claims "authentication error messages which could reveal information", not only
  that the server is there.
- `nfs-v3-exposed`. It claims that version 3 of the protocol is served, which can end while the port stays open.
- `ibm-db2-database-server`. Its text claims that a "panel" was detected, which is something else than the database service on the
  port. Its matcher is not the reason: its words are not hexadecimal either, and nuclei looks for them as text.
- `openssh-detect` and `ftp-detect`. The claim would fit, but such servers are often public on purpose.
- Everything else, because it was not verified. An analyst who wants any of these ports checked can enter that by hand
  (§4.1).

## 5. Fingerprint and dedupe

```
mapped:        SHA-256( LP("v1") LP(org_id) LP(hostname) LP(recipe_id) LP(recipe_version) LP(canonical_params) )
unverifiable:  SHA-256( LP("v1u") LP(org_id) LP(hostname) LP(source) LP(source_rule_id) LP(normalised_title) LP(matched_port) )
```

`LP(x)` is the 4-byte big-endian length in bytes of `x` followed by its UTF-8 bytes, so fields cannot run into
each other. `org_id` is the UUID in canonical lowercase text form and `recipe_version` a decimal number. `canonical_params` is the recipe's parameters serialised with members in a fixed order
defined by the recipe (defaults filled in). `normalised_title` is the stored title (§2) lowercased character by
character, with runs of whitespace collapsed to one space and none at the ends. `matched_port` is the port of `matchedAt` as a decimal number, `0` if there is none: another
port is another service, and an attestation or a risk acceptance for one must not cover the other. Scheme and path are not
part of the fingerprint, since one weakness is often reported for many paths; whoever attests or accepts a case MUST be
shown the `matchedAt` of all its findings.

One consequence: the same title entered for `www.example.com` and for `https://www.example.com` gives two cases, because the
first has no port and the second has port 443. `www.example.com:443` and `https://www.example.com/login` belong to the
second. This is accepted. A bare host name does not say which service was meant, and taking it for port 443 would put a
claim into the finding that nobody made. Two cases for one weakness cost a second statement by a person. One case for two
weaknesses would let a statement about one silently cover the other, and that error cannot be seen afterwards.

Test vectors computed without the Go code are in `internal/cases/testdata/fingerprints.json`.

A finding whose fingerprint matches an existing case is attached to it (`finding_added`). If that case
is `not_reproduced` it returns to `new`; if `closed_attested` it returns to the state in which the closure was
attested, `unverifiable` or `new`, and a recurrence is recorded; if `closed_verified` an immediate regression run
is scheduled (the finding itself never reopens a verified case — only an observation does).

In full, with the ledger events in the order in which they are appended:

| Case | Events | Run to start |
|---|---|---|
| none, mapped | `created` to `new` | `reproduce` |
| none, unverifiable | `created` to `unverifiable` | none |
| `not_reproduced` | `finding_added`, `state_changed` to `new` (reason `new_finding`) | `reproduce` |
| `closed_attested`, attested from `unverifiable` | `finding_added`, `recurrence` to `unverifiable` | none |
| `closed_attested`, attested from `new` | `finding_added`, `recurrence` to `new` | `reproduce` |
| `closed_verified` | `finding_added` | `regression` |
| `new`, `confirmed`, `remediating`, `verifying`, `unverifiable`, `risk_accepted` | `finding_added` | none |

Every finding is stored with its case. Once findings have brought an organisation 1,000 entries within 24 hours, one that tells the ledger nothing new gets
no entry of its own: its source and a severity at least as high are recorded for the case, and it neither moves the case nor asks for a check that is
not wanted already. It then refers to the last entry that stated a finding of the case (ADR 0016, section 7).

## 6. Severity

The case takes the highest severity among its findings. `created` records that of the first finding and `finding_added` that of
each further one (evidence-spec.md, section 4.6), so the ledger shows when and by which entry it rose. Severity never affects
verification; it affects the SLA due date and ordering only.

## 7. Required tests

Every row of §3's reason list; every branch of §4.2, including an `ssl` finding without a port, each template id that
§4.4 and §4.5 name as not mapped, and the ids of §4.7 against the code; a recipe that is not offered, and the second case
that appears once it is; a finding of §4.5 whose alias leads to an existing name, which stays `new` and never
becomes `not_reproduced`; each matcher in §4.3 against a fixture body that
should match and one that should not; that discarded nuclei members are absent from the database, logs
and ledger after an upload containing a canary secret in `response`, `request`, `curl-command` and
`extracted-results`; fingerprint stability and field-separation (two inputs that differ only in where a
boundary falls produce different fingerprints); each dedupe branch in §5.
