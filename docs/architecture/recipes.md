# Check recipes

Status: binding for implementation (entry condition for Phase 3). Package: `internal/recipes`.

A recipe is a fixed method for observing one thing about one hostname from one vantage point. It has an
id, an integer version, a parameter schema, and a **closed outcome table**: every observable result maps
to exactly one `outcome` and one `outcomeReason`. Changing a method or a table means a new version; old
versions stay in the code so historical evidence keeps its meaning.

Outcomes:

- `exposed` — the condition the recipe looks for was observed.
- `not_exposed` — the recipe positively determined the condition is absent from this vantage point.
- `inconclusive` — something prevented a determination. Never counts as either.

All network I/O goes through `netguard` (`netguard.md`). A recipe never contacts a host other than its
target (the only exception is `ownership.dns_txt`, which queries DNS servers). A recipe never sends
credentials, never sends a request body, and never follows a redirect.

## 1. Shared steps

### 1.1 Resolution (used by every recipe except `ownership.dns_txt` and `dns.dangling_cname`, which has its own rules in §6.2 and §6.5)

Query the configured resolvers (`QUITTANCE_DNS_RESOLVERS`, tried in order; UDP with TCP fallback on
truncation) for A and AAAA records of the target, following CNAMEs as returned.

| Result | Meaning for the recipe |
|---|---|
| At least one address, at least one allowed by netguard | continue with the allowed addresses, at most 16, recorded in `facts.addresses`; denied ones recorded in `facts.deniedAddresses` |
| Addresses exist but all are denied by netguard | `not_exposed`, reason `non_public_address` |
| NXDOMAIN | `not_exposed`, reason `name_not_found` |
| NOERROR with no A or AAAA | `not_exposed`, reason `no_address` |
| SERVFAIL, REFUSED, timeout or network error from every resolver | `inconclusive`, reason `resolver_failure` |

A and AAAA are two lookups. Addresses from either are checked. NXDOMAIN for either is about the name and
decides, but only if neither lookup gave an address (some broken servers answer one type with addresses and the
other with NXDOMAIN). An IPv4-mapped AAAA record is the same address as the A record and counts once. A chain of
more than 16 CNAMEs, or a loop, is not followed to its end and counts as a failure of that resolver. If one lookup failed and the
other gave addresses, they are checked, but a combined `not_exposed` becomes `inconclusive`, reason
`resolver_failure`: the name may have addresses that nobody looked at. An answer without records from a
server that neither offers recursion nor is authoritative is a referral and counts as a failure.

`control.resolver` records the resolver that answered and `control.resolved` is true when any resolver
returned NOERROR or NXDOMAIN.

A recipe checks every allowed address (the one exception is `dns.dangling_cname`, §6.5). The outcome is `exposed` if any address is exposed; `not_exposed`
only if every address is `not_exposed`; otherwise `inconclusive`. Per-address results are recorded in
`facts.perAddress` (address, outcome, reason). The combined reason is that of the first address, in
ascending order, with the combined outcome (the one exception is `watched_defect_absent`, §5.4).

If a name has more than 16 allowed addresses, 16 are checked, with both families represented, and
`facts.uncheckedAddresses` is the number of the others (it is absent if there are none). An exposed address still
gives `exposed`, but a combined `not_exposed` becomes `inconclusive`, reason `too_many_addresses`: nobody looked at
the rest. If one lookup failed as well, the reason is `resolver_failure`. The bound of 16 covers load balancers that
return 8 addresses of each family. Of the denied addresses at most 16 are recorded. Addresses are checked in
parallel, so their number does not add up connection timeouts, and the limit of the whole job (section 1.2) applies
whatever their number.

**Address family not available.** If the vantage point has no usable route for the family of an address, typically
because it has no IPv6, the address was not observed: its result is `inconclusive`, reason
`address_family_unavailable`. It never counts as closed, because a firewall change for IPv4 only would otherwise
hide an address that is still open over IPv6. If another address is exposed, the outcome is `exposed`.

It is determined as follows, on Linux and Windows alike. The connection is attempted first. If it fails in any way
other than a refusal, netguard asks the operating system for a route to the address itself and to two public
addresses of the same family (the DNS root servers a and k), by connecting a UDP socket to each, which chooses a route
and a source address and sends no packet. The family is unavailable only if all three fail because the system reports no
route, no source address or no such family (`ENETUNREACH`, `EHOSTUNREACH`, `EADDRNOTAVAIL`, `EAFNOSUPPORT`, and on
Windows their Winsock counterparts), or, for IPv6 only, offer just a link-local source address (`fe80::/10`), which
routers do not forward. An IPv4 source address in `169.254.0.0/16` does not count as a missing family: some platforms
give a workload no other address and translate it, so for IPv4 the existence of the route decides. The error
of the connection attempt does not decide, because a router further away can cause the same code: with a route on this
machine, "unreachable" stays `host_unreachable`. If the system fails for another reason, the family is not called
unavailable. A machine that has a route over which packets are lost has the family; the result is then
`host_unreachable`.

Consequence, stated plainly: a case on a name with both A and AAAA records can be verified closed only by vantage
points that can reach both families. A vantage point without IPv6 can still show that such a name is exposed. The
remedy is to add a vantage point with IPv6; `Guard.RoutedFamilies` reports what a machine has.

### 1.2 Path control (when a connection attempt times out)

A timeout alone does not prove a port is filtered: the vantage point's own network may be at fault.
When the connection to the checked port times out, the recipe makes TCP connection attempts to the same
address on the control ports (`controlPorts`, default `[443, 80]`, excluding the checked port). If any
control port answers (connection accepted or refused), the path to the host works and the checked port is
`not_exposed`, reason `filtered`. If none answers and the vantage has a configured control endpoint
(`QUITTANCE_VANTAGE_CONTROL_ADDR`, a `host:port` chosen by the operator) that accepts a connection over the
same address family as the address that timed out, the result is also `not_exposed`, reason `filtered`.
Otherwise the result is `inconclusive`, reason `host_unreachable`. An endpoint reached over IPv4 says nothing
about a vantage point whose IPv6 packets are lost.

All addresses of the control endpoint (at most 16) are tried at once, within one connect timeout.
`control.endpointFamilies` lists the families (`ipv4`, `ipv6`) in which it accepted, and
`control.endpointReachable` is true if it did in every family in which it was needed.

Consequence, stated plainly: a host that silently drops every packet can be verified as closed only by a
vantage with a control endpoint configured, or after its DNS record is removed.

The attempts are recorded in `facts.controlPorts` (address, port, and `accepted`, `refused` or `no_answer`).
Only a timeout of the connection attempt itself leads here. If the connection was accepted and the answer
did not come, the port is not filtered; if the whole job ran out of time or was cancelled, nothing was learnt.

Timeouts: connect 5 s, TLS handshake 5 s, response headers 10 s, whole job 45 s, one DNS attempt 2 s (two attempts over UDP). Fixed; not parameters.

### 1.3 Parameters

Parameters are one JSON object of at most 4 KiB. Unknown members, duplicate members, names in another case
and `null` are rejected. The canonical form has the members in the order shown for each recipe, defaults
filled in, lists sorted and the checked port removed from `controlPorts`, and no white space. An empty
`controlPorts` list means no control ports; an absent one means the default. A port, control port or status
code that is listed twice is rejected. The target is a host name in lowercase A-label form without a trailing
dot, never an IP address.

## 2. `ownership.dns_txt` version 1

Purpose: observe whether the organisation's challenge value is published at `_quittance-challenge.<domain>`.
For this recipe `exposed` means "the value is published" and `not_exposed` means "it is not".

Parameters: `{"domain": "<name>", "expected": "quittance-challenge=<43 base64url characters>"}`.
The expected value is 32 random bytes generated by the server, bound in the database to one organisation
and one domain.

Method (authoritative lookup, so that a recursive resolver's cache or a split-horizon view cannot decide the result):

1. Through the configured resolver, find the closest enclosing zone: query NS for
   `_quittance-challenge.<domain>`, then for each parent in turn, until a NOERROR answer contains NS records.
   Records that belong to the target of a CNAME do not count: they are those of another zone. If the
   resolver fails for a name, the search ends without a zone, because a parent might not be the closest one.
2. Resolve the address of up to 4 of those name servers (A and AAAA); discard addresses netguard denies.
3. Query each remaining authoritative address directly, recursion not requested, for TXT records of
   `_quittance-challenge.<domain>` (UDP, TCP fallback on truncation).
   Only an answer with the AA bit counts as authoritative.
4. A TXT record matches when its character-strings, concatenated, equal `expected` exactly.
   Only records of the name itself count. If the server answers that the name is an alias (CNAME), the records
   behind it are not looked at and the answer is one without a matching record: they belong to another name, and
   with a wildcard or dangling CNAME someone else may control it. The challenge cannot be delegated by CNAME.

| Observable | Outcome | Reason |
|---|---|---|
| At least one authoritative server returns a matching TXT record and none returns an authoritative answer without it | `exposed` | `value_published` |
| Authoritative servers answer (NOERROR or NXDOMAIN) and none has a matching record | `not_exposed` | `value_absent` |
| Authoritative servers disagree (some match, some answer without a match) | `inconclusive` | `authoritative_disagreement` |
| No zone or name server found, no usable name-server address, or no authoritative server answers | `inconclusive` | `resolver_failure` |

Facts: zone, name servers queried (name and address), per-server result (`match`, `no_match`, `alias`,
`not_authoritative` or `no_answer`), number of TXT records seen at the name itself.
The TXT values themselves are not recorded except the fact of a match.

## 3. `tcp.port_open` version 1

Purpose: observe whether a TCP port on the hostname accepts connections from the internet.

Parameters: `{"port": 1..65535, "controlPorts": [..]}` (`controlPorts` optional, at most 4).

Method: resolution (§1.1); for each allowed address, one TCP connection attempt to `port`. On success the
connection is closed immediately; nothing is sent or read.

| Observable (per address) | Outcome | Reason |
|---|---|---|
| Connection established | `exposed` | `connection_accepted` |
| Connection refused | `not_exposed` | `connection_refused` |
| Timeout, and path control (§1.2) succeeds | `not_exposed` | `filtered` |
| Timeout, and path control fails | `inconclusive` | `host_unreachable` |
| No usable route for the address family at the vantage point (§1.1) | `inconclusive` | `address_family_unavailable` |
| Network or host unreachable error otherwise | `inconclusive` | `host_unreachable` |
| Any other local error | `inconclusive` | `vantage_error` |

Facts: addresses, per-address result, control result.

## 4. `http.path_exposed` version 1

Purpose: observe whether a specific path on the hostname returns a specific kind of content to an
unauthenticated request.

Parameters:

```json
{"scheme": "https | http", "port": 443, "path": "/.git/config",
 "expectStatus": [200],
 "matcher": {"id": "git-config", "kind": "contains | regex", "pattern": "[core]"},
 "controlPorts": []}
```

- `path` starts with `/`, is at most 512 bytes, and contains no `?`, `#`, control characters or `..` segment.
  An invalid percent-encoding is rejected. The other rules hold for the percent-decoded path too, and for the
  result of decoding it again until nothing changes, so `%3F` and `%252e%252e` are rejected. Decoding can give a
  percent sign that begins no valid encoding, as in `/100%25`. That is allowed; it stays as it is while the valid
  encodings around it are decoded and judged, so `/a/%252e%252e/%25zz` is rejected. A segment that is
  `..` before a `;` counts as `..`, because some servers drop what follows. Such paths are ways around the
  access rules of a server, not places where content is published.
- `expectStatus` has 1 to 5 codes from 200–299. A matcher is mandatory: a status code alone is never
  enough, because many sites answer 200 to every path.
- `matcher.pattern` has 1 to 256 bytes; `regex` uses Go's RE2 syntax (linear time). A regular expression that
  matches empty content, or compiles to more than 100 instructions, is rejected. That limit keeps the usual cost
  low and guarantees nothing: accepted patterns differ widely in cost. What bounds the time is that matching ends
  with the time of the job; a body that was not searched to its end is `protocol_error`. A process matches at most as many
  regular expressions at once as half its processors, and at least one.
- `matcher.id` has 1 to 64 lowercase letters, digits, dots, hyphens or underscores.
- `port` defaults to 443 for `https` and 80 for `http`.

Method: resolution (§1.1); for each allowed address, one `GET` with `Host` set to the target, a fixed
`User-Agent` identifying Quittance and its version, `Accept: */*`, no cookies, no body. For `https`, the
certificate is not validated for the purpose of the observation (an exposure behind an invalid
certificate is still an exposure); whether the chain validated and the leaf certificate's SHA-256
fingerprint are recorded. At most 1 MiB of the body is read and matched in memory, then discarded.

The body is read only if the status is in `expectStatus`; otherwise the status decides. A gzip-encoded body
is decompressed first, within the same limit. If the body is longer than the limit and the matcher matches the
part that was read, the result is `content_matched`; if it does not match, the marker may be in the rest, and
the result is `protocol_error`. The same holds for a body in an encoding that is not decoded: any other than
gzip, and any combination of several. All `Content-Encoding` lines count; `identity` is ignored.

| Observable (per address) | Outcome | Reason |
|---|---|---|
| Status in `expectStatus` and the matcher matches | `exposed` | `content_matched` |
| Status in `expectStatus` and the matcher does not match | `not_exposed` | `marker_absent` |
| Status 401 or 403 | `not_exposed` | `access_denied` |
| Status 404 or 410 | `not_exposed` | `not_found` |
| Any 3xx | `not_exposed` | `redirect` |
| Any other 2xx or 4xx not listed | `not_exposed` | `status_mismatch` |
| Status 429 | `inconclusive` | `rate_limited` |
| Any 5xx | `inconclusive` | `server_error` |
| Connection refused | `not_exposed` | `connection_refused` |
| Timeout, path control succeeds | `not_exposed` | `filtered` |
| No usable route for the address family at the vantage point (§1.1) | `inconclusive` | `address_family_unavailable` |
| Timeout, path control fails; or host unreachable otherwise | `inconclusive` | `host_unreachable` |
| TLS handshake failure | `inconclusive` | `tls_error` |
| Response exceeds limits, malformed response, no complete response in time, any other error | `inconclusive` | `protocol_error` |

Facts (and nothing else from the response): status code; the headers `content-type`, `content-length`,
`server` (each truncated to 200 bytes); for a redirect, the scheme and host of `Location` with path and
query removed; body length read; SHA-256 of the bytes read; whether the body was truncated at the limit;
`matcher.id` and whether it matched; TLS version, leaf certificate fingerprint and whether the chain
validated. The body, any excerpt of it, and all other headers are never stored, logged or returned.

Limit, stated plainly: `access_denied` and `filtered` mean "not observable from this vantage point". A
control that blocks only the vantage points while leaving the content public elsewhere would be recorded
as closed. Using several vantage points in different networks reduces that risk; it cannot remove it.

## 5. `tls.certificate` version 1

Purpose: observe whether the certificate that the target serves on a port has one of the defects named in the
parameters. A client that verifies certificates refuses such a server, and people who are told to ignore the
warning can no longer tell the real server from an impostor.

Parameters:

```json
{"port": 443, "defects": ["expired", "name_mismatch", "not_yet_valid", "untrusted_chain"], "controlPorts": []}
```

- `port` is 1 to 65535 and defaults to 443. The port must speak TLS from the first byte. Protocols that switch to
  TLS later (STARTTLS in SMTP, IMAP, PostgreSQL) are not supported.
- `defects` is required and has 1 to 4 different names from the table below. The canonical form lists them in
  alphabetical order, which is the order of the table. An empty list, an unknown name and a name listed twice are
  rejected. These are the *watched* defects.
- `controlPorts` as in §1.3.

### 5.1 The defects

The list is closed. `t` is the instant at which the certificate is judged (§5.3); the *leaf* is the first
certificate that the server sends.

| Defect | Present when | Reason code |
|---|---|---|
| `expired` | `t` is after the leaf's `notAfter` | `certificate_expired` |
| `name_mismatch` | the leaf is not valid for the target name: `VerifyHostname` of Go's `crypto/x509` fails. Only DNS names in the subject alternative names count, a wildcard covers exactly one whole label, and the common name is ignored (RFC 9525 forbids its use) | `certificate_name_mismatch` |
| `not_yet_valid` | `t` is before the leaf's `notBefore` | `certificate_not_yet_valid` |
| `untrusted_chain` | no chain from the leaf to a trusted root is acceptable (§5.2) | `certificate_untrusted` |

These four are included because each can be decided from the handshake alone, each makes ordinary clients refuse
the connection, and each is ended by a change that the owner can make. Not included, and never implied by a result:

- *Revoked.* Finding out means asking the certificate authority, a host other than the target.
- *Self-signed* is no separate defect. What is wrong with a self-signed certificate is that no trusted root vouches
  for it, which is `untrusted_chain`. A separate defect would count as fixed when the owner changes to another
  untrusted certificate. That the leaf is self-signed is recorded as a fact.
- *Expires soon* is a forecast, not an exposure.
- *Weak keys, old protocol versions, missing certificate transparency, wildcard use* are policy judgements or
  belong to another recipe.

### 5.2 How trust is judged

A chain is acceptable if Go's `crypto/x509` verifies it with netguard's root pool (`netguard.md`, rule 11), with
only the certificates that the server sent as intermediates, for server authentication, and without a host name.
The name is judged separately, so a wrong name never appears as a trust problem. Everything that verification
refuses counts as `untrusted_chain`: an unknown root, a missing or expired intermediate, a signature that Go does
not accept (for example with SHA-1), a violated constraint, a certificate that is not meant for servers.

- The chain is judged at `t`, except that `t` is moved to the nearest instant at which the leaf itself is valid. Go
  checks the leaf's dates first and would otherwise report every expired certificate as untrusted too. If an
  intermediate has expired while the leaf has not, the chain is untrusted. A leaf whose `notAfter` lies before its
  `notBefore` is valid at no instant, so it is always `untrusted_chain`, besides at least one of `expired` and
  `not_yet_valid`.
- Missing intermediates are not fetched from the addresses in the certificate: that would contact another host,
  chosen by the target. Some browsers do fetch them, so a site that works in a browser can be `untrusted_chain`.
  The finding is still right: the server has to send them, and only the root may be left out (RFC 8446, section
  4.4.2).
- Trust means "trusted by this vantage point". The pool holds the roots of the machine, so a private authority that
  the operator installed there is trusted, although the public does not trust it. A pool that is out of date errs
  in both directions. The fact `rootSha256` names the root, so that a reader can tell. Vantage points whose pools
  differ disagree, and the quorum then gives no verdict.

### 5.3 When the clock of the vantage point may be wrong

`expired`, `not_yet_valid` and the validity of the chain depend on the vantage point's clock. The recipe has no
trustworthy second source of time: a time stated by the target would let the target decide the result. Therefore:

1. The clock is read once per address, when the handshake has completed. That reading is the fact `judgedAt`. The
   dates of the certificate are facts too, so anyone can repeat the comparison.
2. The four defects are determined twice, for `t` = `judgedAt` − 5 minutes and `t` = `judgedAt` + 5 minutes. A
   defect present both times is *certain*. One that is present only once is *uncertain*: a small error of the clock
   could have decided it. A watched defect that is uncertain never gives `exposed` or `not_exposed`; it gives
   `validity_boundary`.
3. A clock that is wrong by more than 5 minutes cannot be noticed by the recipe. The server can. It MUST NOT accept
   an observation of this recipe whose `startedAt` is more than 5 minutes before the server leased the job, or
   whose `finishedAt` is more than 5 minutes after the server received the result. The job then counts as not
   answered. A clock that runs behind stays undetected by at most 5 minutes plus the time for which a lease can be
   held; one that runs ahead by at most 5 minutes plus the duration of the run and its delivery.

   **Condition for whoever builds `internal/checks`:** this rule belongs there. Until it is in place, with its test
   (§8), `recipes.All()` leaves `tls.certificate` out, so that no jobs are created for it, and
   `TestCertificateRecipeIsNotOfferedForJobs` holds it there. The change that brings the rule and its test adds the
   recipe to `recipes.All()` and reverses that test.
4. Several vantage points with independent clocks reduce the remaining risk; the quorum decides.

A certificate that was issued within the last 5 minutes, by an authority that does not backdate it, is uncertain
until the margin has passed. That can delay a closure and prevents none, because inconclusive runs neither count
nor reset.

### 5.4 Method

Resolution (§1.1); for each allowed address, one TCP connection to `port` and one TLS handshake with the target as
server name (SNI), TLS 1.0 or later, no client certificate. Verification failures do not end the handshake. When it
has completed, the connection is closed. No application data is sent or read. A handshake that does not complete
gives no certificate to judge, even if the server had already sent one.

For each address: if a watched defect is certain, the outcome is `exposed` with the reason of the first one in the
order of the table in §5.1. Otherwise, if a watched defect is uncertain, it is `inconclusive`. Otherwise it is
`not_exposed`.

| Observable (per address) | Outcome | Reason |
|---|---|---|
| Handshake completed, `expired` is watched and certain | `exposed` | `certificate_expired` |
| Handshake completed, `name_mismatch` is watched and certain, none above | `exposed` | `certificate_name_mismatch` |
| Handshake completed, `not_yet_valid` is watched and certain, none above | `exposed` | `certificate_not_yet_valid` |
| Handshake completed, `untrusted_chain` is watched and certain, none above | `exposed` | `certificate_untrusted` |
| Handshake completed, no watched defect is certain, at least one is uncertain | `inconclusive` | `validity_boundary` |
| Handshake completed, none of the four defects is certain or uncertain | `not_exposed` | `certificate_valid` |
| Handshake completed, no watched defect, but a defect that is not watched is certain or uncertain | `not_exposed` | `watched_defect_absent` |
| Connection refused | `not_exposed` | `connection_refused` |
| Timeout of the connection attempt, path control (§1.2) succeeds | `not_exposed` | `filtered` |
| Timeout of the connection attempt, path control fails; or host unreachable otherwise | `inconclusive` | `host_unreachable` |
| No usable route for the address family at the vantage point (§1.1) | `inconclusive` | `address_family_unavailable` |
| Connected, but the handshake failed or did not complete in time | `inconclusive` | `tls_error` |
| The job ran out of time or was cancelled, or any other local error | `inconclusive` | `vantage_error` |

The rows of §1.1 apply before these, and its rule for several addresses after them, with one addition: if the
combined outcome is `not_exposed` and any address has `watched_defect_absent`, that is the combined reason, whatever
the order of the addresses. Otherwise the run could say `certificate_valid` while one address serves a certificate
with another defect. The defects themselves are those of the addresses with this reason in `facts.perAddress`.

**What counts as positively fixed.** One of: every address serves a certificate without the watched defects; the
port is refused or filtered; the name does not exist, has no address or has only non-public ones. In the last cases
nobody is offered the bad certificate any more. `watched_defect_absent` ends the exposure that the case is about,
and no more: an expired certificate that was replaced by an untrusted one is no longer expired. The interface must
show the other defects with this reason. A case that is to close only on a good certificate watches all four
defects.

A server that stopped speaking TLS on the port, or that refuses the server name, gives `tls_error`, which is not a
fix: an overloaded or broken server looks the same.

Facts per address, in `facts.perAddress[].certificate`, present if the handshake completed:

| Member | Meaning |
|---|---|
| `judgedAt` | clock reading of the vantage point |
| `tlsVersion` | negotiated version |
| `leafSha256` | SHA-256 of the leaf certificate |
| `notBefore`, `notAfter` | dates of the leaf in UTC. One outside the years 1 to 9999, which a JSON date cannot express, is recorded as the nearest that is inside |
| `selfSigned` | issuer and subject of the leaf are equal and its signature verifies with its own key |
| `sentCertificates` | number of certificates that the server sent |
| `rootSha256` | SHA-256 of the root that the chain ends in; if several roots are possible at an instant, the lowest value. Absent if the chain is not acceptable at both instants, or if the two give different roots |
| `defects` | certain defects, watched or not, in the order of §5.1 |
| `uncertainDefects` | uncertain ones, likewise |

Names, issuers and serial numbers are not recorded. They are text chosen by whoever made the certificate, and the
names often reveal other hosts. The fact that a name does not match is enough.

### 5.5 Limits, stated plainly

- One handshake sees one certificate. A server that has several for the same name (RSA and ECDSA) chooses by what
  the client offers, so a defect in the other one is not seen.
- A result says nothing about revocation, nor about who holds the key.
- Go does not offer some old cipher suites and refuses to parse some malformed certificates. Servers that need them
  give `tls_error`, although another client may show their defect. So does a server that ends the handshake because
  no client certificate is offered.
- A load balancer may serve different certificates from behind one address.
- `filtered` has the limit stated in §4.

## 6. `dns.dangling_cname` version 1

Purpose: observe whether the target is an alias (CNAME) that leads to a name that does not exist, or to a hosting
service that says it has no such site. Whoever creates the missing name or site then controls what the target
shows, and can obtain a valid certificate for it.

The recipe observes that something is missing. It does not try whether the missing thing can be claimed, and it
never says that it can: only the attempt would show that, and Quittance never makes it.

Parameters: `{}`. Every member is rejected. The canonical form is `{}`.

### 6.1 What is contacted

- The configured resolvers, for DNS. No name server is queried directly, and no registrar, registry service (WHOIS,
  RDAP) or provider interface is contacted.
- The target itself, with at most one HTTP request, and only if the alias leads to a service in §6.4 whose sign is
  an HTTP answer. The request goes to the target's name, as any visitor's would.

### 6.2 Method

*Look up a name* means one A and one AAAA query through the configured resolvers.

- The name **exists** if either answer has an address, or if both say NOERROR.
- It **does not exist** if both say NXDOMAIN.
- Otherwise the look-up **failed**. This includes NXDOMAIN for one type and NOERROR without an address for the other.
  The two contradict each other, and neither may win: some resolvers answer every AAAA query with an empty NOERROR to
  switch IPv6 off, so the empty answer proves nothing, and some servers wrongly answer NXDOMAIN for a type that they
  do not have. §1.1 lets NXDOMAIN decide, which is safe there, because it closes nothing that has an address. Here it
  would decide for `exposed`. An empty NOERROR for one type while the other query failed proves nothing either.

1. Look up the target. Both answers count: an alias that one of them shows is never passed over because the other
   lacks it or shows another.
   - Neither shows an alias: `name_not_found` if the target does not exist, `no_alias` if it does, `resolver_failure`
     if the look-up failed.
   - Otherwise steps 2 to 5 judge the chain. The last name in it is the **end** `E`. If the two answers show different
     chains, as weighted, rotating or geographic aliases can, each chain is judged. The result is `exposed` if one of
     them is, `not_exposed` only if both are, otherwise `inconclusive`. The reason and the facts are those of the
     chain that decided. If both have the same outcome, whatever it is, a chain whose service was asked in step 4 goes
     first, because the facts of the request belong to it, then that of the A answer.
   - If one of the two queries failed, a `not_exposed` of any kind becomes `inconclusive`, reason
     `resolver_failure`: the missing answer may have shown another alias.
2. If no answer has an address at the end of a chain that ends in `E`, look up `E` directly. In a chain the response code belongs to the last name (RFC
   6604), but RFC 2308 reports servers that do otherwise, so the code of the first answer does not decide. If the
   look-up fails, or shows that `E` is itself an alias, which means that the records changed meanwhile, the result
   is `resolver_failure`.
3. If `E` does not exist, classify it by §6.3. No HTTP request is sent.
4. If `E` exists and a name in the chain belongs to a service in §6.4 whose sign is an HTTP answer, ask the target
   by §6.5. No request is sent if another chain is already `exposed`. One request answers for both chains if both lead
   to the service, because the service goes by the host name.
5. Otherwise the result is `alias_target_exists`, which is `inconclusive`: who created the name cannot be seen
   (§6.6).

### 6.3 Which kind of missing name

Two situations look alike in the DNS and differ in severity. If a whole *domain* is missing from its registry's
zone, anybody who can register it controls every name in it, without needing an account with any provider. If a
name is missing inside a domain that exists, only the operator of that domain can create it, or a customer to whom
the operator gives it.

The **registrable domain** `R` of a name is the label below its public suffix, together with that suffix, using
only the suffixes that the Public Suffix List marks as ICANN ones. Suffixes in its private section, such as
`github.io`, are domains that belong to somebody. With `golang.org/x/net/publicsuffix`: apply `PublicSuffix` to the
name, and then to the suffix it returned; while the second call says `icann == false`, start again with the parent
of that suffix. If there is no parent left, ask once more about a made-up name below the last suffix. If that is
`icann == true`, the list has rules only below this top-level domain, and the suffix counts: `ck` for `www.ck`, which
the list names as an exception to `*.ck`. The `icann` of the first call must not be used: for `dualstack.us-east-1.amazonaws.com`, v0.63.0
returns the private suffix `us-east-1.amazonaws.com` with `icann == true`. Otherwise the top-level domain is not on
the list, and `R` does not exist as a concept (`.internal`, `.local`). The same holds if
`E` is itself a suffix, or if `R` is not a valid host name.

The first row that applies decides:

| Condition | Outcome | Reason | What is claimed |
|---|---|---|---|
| `E` has the form of a service in §6.4 whose sign is NXDOMAIN | `exposed` | `service_name_not_found` | The service has no such name, and its documentation says that names given up can be taken by other customers |
| `E` is in the target's own domain, and the target is an alias of `E` itself | `not_exposed` | `alias_within_domain` | The alias is broken, but the missing name lies in the target's own registrable domain, where only the operator of that domain creates names. §6.7 has the exception |
| `E` is in the target's own domain, and the alias reaches it through other names | `inconclusive` | `alias_target_exists` | The first name that the alias leads to exists, and who created it is not known. If a stranger took it, he can point it at a missing name in the target's domain, so this result must not clear anything |
| `R` is defined, and an NS query for its public suffix or for `R` fails | `inconclusive` | `resolver_failure` | Nothing |
| `R` is defined, the NS query for its public suffix says NOERROR (with or without records), and the one for `R` says NXDOMAIN | `exposed` | `alias_domain_not_found` | The domain `R` is not in the DNS. Possibly nobody has registered it |
| Any other | `exposed` | `alias_target_not_found` | The name does not exist. Whether a stranger could create it is not known |

- The NS queries are sent only if the first three rows do not apply.
- NXDOMAIN for `R` means that neither `R` nor any name below it exists (RFC 8020). It counts, for `R` and for the
  suffix, only if the answer shows no alias. With one, the code is about the last name of that chain (RFC 6604), and
  the name asked for exists. The NS query for the suffix
  rules out top-level domains that are on the list but not in the root zone, such as `.onion`.
- `alias_domain_not_found` does not claim that the domain is free. A registered domain can also be missing from the
  zone: without name servers, on hold, or in the period between expiry and release. Some suffixes accept only
  certain registrants. The way to know is to ask a registrar, which is left to the owner of the case.
- A dot inside a label (`a\.example.com` in the presentation format) separates nothing. Where this section and §6.4
  compare names, only the labels after the last one with an escaped byte count as host name labels.
- "The target's own domain" is the result of `EffectiveTLDPlusOne` for the target, which counts the private
  suffixes too. `E` is in it if it equals that domain or ends with a dot and that domain. Two customers below one
  private suffix are therefore strangers to each other. If the target has none, the row does not apply.

### 6.4 Supported services

A service is in this table only if the provider's own documentation, opened on the date given, says that somebody
else can take the name, and the sign is documented by the provider or follows from what it documents. All pages
were opened on 2026-12-24.

| Id | Forms of the alias (`<region>` is `[a-z]{2}(-[a-z]+)+-[0-9]+`; one label for each other part) | Sign that the name is not claimed | Documentation of the provider |
|---|---|---|---|
| `aws-s3` | `s3.amazonaws.com`, `s3.<region>.amazonaws.com`, `s3.dualstack.<region>.amazonaws.com`, `s3-<region>.amazonaws.com`, `s3-website-<region>.amazonaws.com`, `s3-website.<region>.amazonaws.com`, and any name below one of these | HTTP status 404 and error code `NoSuchBucket` (§6.5) | Takeover, "any AWS user can create that bucket": `https://docs.aws.amazon.com/AmazonS3/latest/userguide/VirtualHosting.html`. Error code: `https://docs.aws.amazon.com/AmazonS3/latest/API/API_Error.html`. Endpoints: `https://docs.aws.amazon.com/general/latest/gr/s3.html` and `https://docs.aws.amazon.com/AmazonS3/latest/userguide/WebsiteEndpoints.html` |
| `aws-elastic-beanstalk` | `<name>.<region>.elasticbeanstalk.com` | NXDOMAIN | The service registers the name in the DNS for the environment, and other customers can reuse it: `https://docs.aws.amazon.com/elasticbeanstalk/latest/dg/customdomains.html`. On termination it is freed for anyone: `https://docs.aws.amazon.com/elasticbeanstalk/latest/dg/using-features.terminating.html` |
| `azure-app-service` | `<name>.azurewebsites.net` | NXDOMAIN | Takeover of exactly this form after deletion: `https://learn.microsoft.com/azure/security/fundamentals/subdomain-takeover` (source `MicrosoftDocs/azure-docs`, commit `c6fb58171891`). Reservation for the former tenant, and the forms that cannot be taken: `https://learn.microsoft.com/azure/app-service/reference-dangling-subdomain-prevention` (commit `b256ce8fc505`) |

How sure the signs are:

- `aws-s3`: code and status are in the provider's list of errors. S3 takes the bucket's name from the `Host`
  header, so the bucket that is missing is the one named like the target, whatever bucket the alias names. The two
  forms of the answer in §6.5 were also observed on 2026-12-24 with a made-up bucket name.
- `aws-elastic-beanstalk` and `azure-app-service`: the documentation says that the name belongs to the resource and
  is released with it. It does not spell out "NXDOMAIN". That follows, and was observed on 2026-12-24 for made-up
  names in both zones.
- Only the forms above. Elastic Beanstalk names without a region, or with a generated label before the region, and
  the App Service form `<name>-<hash>.<region>.azurewebsites.net`, which Microsoft says nobody else can create,
  fall under `alias_target_not_found`.
- Microsoft reserves a deleted name for the former tenant for a time that it does not state, and an `asuid` TXT
  record protects a name further. `service_name_not_found` can therefore be true while nobody can take the name
  yet.

Considered and left out, because a row would claim more than was verified:

| Service | Why not |
|---|---|
| GitHub Pages | GitHub documents the takeover, but not the sign. The page "There isn't a GitHub Pages site here." was observed on 2026-12-24 for made-up names, and no page of `docs.github.com` that was found states it. It would also not show whether the domain is verified, in which case nobody else can take it. First candidate for version 2 |
| Heroku | Its documentation warns of takeovers. The answer "No such app" is also given for archived apps, which still have an owner |
| Azure Traffic Manager | Microsoft documents that an existing profile can answer NXDOMAIN too, so the sign is ambiguous |
| Other Azure services (public IP addresses, storage, CDN, API Management, container instances) | It was not verified that NXDOMAIN occurs only for names that were given up. They fall under `alias_target_not_found` |
| Other hosting services | No documentation of the provider was read that gives both the sign and the possibility of a takeover |

The project `EdOverflow/can-i-take-over-xyz` (CC BY 4.0, commit `f16132c2e09b`) was read for candidates. Nothing
was copied from it. A row is added or changed only in a new version of the recipe.

### 6.5 The HTTP request

One `GET /` over plain HTTP to port 80, with `Host` set to the target and otherwise as in §4: the same `User-Agent`
and `Accept` headers, no cookies, no body. Plain HTTP, because S3 website endpoints offer nothing else. Redirects
are not followed.

The target is looked up again for this. Only addresses at the end of a chain that leads through a name of the service
found in step 1 are used: any other address of the target, such as one in an answer without an alias, belongs to
another host, whose answer would say nothing about the service. What follows the name of the service in the chain is
the provider's business and may differ. If an answer shows a chain that was not judged in step 1 and does not lead
through that name, the records have changed meanwhile: no request is sent and the result is `resolver_failure`. The
addresses are judged, limited and recorded as in §1.1. Unlike in the other recipes, **one** address is asked, not all: the
service chooses the site by the host name and not by the address, and one request is all that the question needs.
The addresses are tried one after another, IPv4 before IPv6 and each in ascending order, until a connection is
established, at most 4 of them. The request is sent on that connection. It is never repeated, whatever the answer.

The body is read only if the status is 404, at most 64 KiB, and it is decoded as in §4. The sign of `aws-s3` is
present if the body contains `<Code>NoSuchBucket</Code>` or `<li>Code: NoSuchBucket</li>`. It says that a bucket
exists if it contains one of the same two forms with `NoSuchKey`. Other codes, such as `NoSuchWebsiteConfiguration`,
decide nothing, because no page of the provider was found that defines them. A body with both
kinds shows neither, since a site can put any text on its own error page. Of a body that is longer than the limit
the part that was read decides. A body that ends before its announced length, does not arrive in time or is not the
gzip it claims to be is no complete, well-formed answer.

| Observable | Outcome | Reason |
|---|---|---|
| Status 404 with the sign and without a code that says the bucket exists | `exposed` | `service_says_unclaimed` |
| Status 2xx, 3xx, 401 or 403; or 404 with a code that says the bucket exists and without the sign | `inconclusive` | `service_name_in_use` |
| Any other 4xx except 429; 404 with both or with neither, whether or not the body was read to its end or could be decoded | `inconclusive` | `service_answer_unclear` |
| Status 429 | `inconclusive` | `rate_limited` |
| Any 5xx | `inconclusive` | `server_error` |
| The records changed since step 1, as described above | `inconclusive` | `resolver_failure` |
| No allowed address of the service, no connection to any address tried (refused, timed out or unreachable), a status outside 200 to 599, or no complete, well-formed answer in time | `inconclusive` | `service_unreachable` |

If every attempt to connect failed by an error of this machine, the reason is `vantage_error`.

A refused or filtered connection is not `not_exposed` here: the exposure is the alias, not the port. For the same
reason there is no path control, and no `controlPorts` parameter.

### 6.6 Outcome table

Complete, in the order in which the method decides:

| Observable | Outcome | Reason | Could a stranger who took the missing name or site produce this? |
|---|---|---|---|
| The look-up of the target (§6.2: also if its two answers contradict each other) or of `E`, or an NS query that is needed, fails; the chain has no end within 16 aliases | `inconclusive` | `resolver_failure` | Yes, and it clears nothing |
| The target does not exist and is not an alias | `not_exposed` | `name_not_found` | No. The alias is a record in the target's own zone. Whoever takes the name it leads to cannot remove it there, and an answer that shows the alias never gets this row |
| The target exists and is not an alias | `not_exposed` | `no_alias` | No, for the same reason. The owner can hide the alias, though (§6.7, "Aliases that the DNS does not show") |
| `E` does not exist and has the form of a service whose sign is NXDOMAIN | `exposed` | `service_name_not_found` | Does not matter |
| `E` does not exist, is in the target's own domain, and the target is an alias of `E` itself | `not_exposed` | `alias_within_domain` | No. `E` does not exist, so nobody has taken it, and no other name lies between the target and `E` that somebody could have taken. §6.7 has the limit |
| `E` does not exist, is in the target's own domain, and the alias reaches it through other names | `inconclusive` | `alias_target_exists` | Yes: with the name taken, by making it an alias to a missing name in the target's domain |
| `E` does not exist and its registrable domain is not in the DNS | `exposed` | `alias_domain_not_found` | Does not matter |
| `E` does not exist, any other | `exposed` | `alias_target_not_found` | Does not matter |
| `E` exists, the alias leads to `aws-s3` | as in §6.5, never `not_exposed` | as in §6.5 | Yes: by creating the bucket |
| `E` exists, any other | `inconclusive` | `alias_target_exists` | Yes: by creating the name |
| The job ran out of time or was cancelled, or any other local error | `inconclusive` | `vantage_error` | Yes, and it clears nothing |

With two different chains, each has a row, and step 1 of §6.2 combines them. If one query for the target failed, every
`not_exposed` in this table becomes `inconclusive`, reason `resolver_failure`.

**The rule behind the last column.** A completed takeover must never be recorded as a fix. A row may therefore be
`not_exposed` only if a stranger who took what the alias leads to could not produce it.

The last row comes first in one case: a step that failed when the job had already ended gives `vantage_error`,
whatever row its failure would otherwise be in. It says nothing about the resolver or the service.

**What counts as positively fixed.** The alias is gone (`name_not_found`, `no_alias`), or the target is now an alias
of a missing name in its own domain (`alias_within_domain`), which is broken but not an exposure, with the limit in §6.7. That what the alias leads to
exists again (`alias_target_exists`, `service_name_in_use`) is **not** proof of a fix: the recipe cannot see *who* created the name
or site. If a stranger did, the exposure has become a takeover, and the observation looks the same as a repair.

The cost, stated plainly: version 1 cannot verify the repair if the owner creates the missing resource again, or
points the alias to another service that works. Only removing the alias, or replacing it by address records, can be
verified. A person who wants the case closed does that at their own DNS and checks again.

**Effect on a case.** The state machine is in ARCHITECTURE.md, section 4.

- *Reproduction.* If the name that the alias leads to exists, the verdict is `inconclusive` and the case stays `new`.
  It is never dismissed as `not_reproduced`: the finding may have been right, and the name taken since. The
  interface must show the plain words of §7 with the `reproduce_status`. When the retries are exhausted, an approver or
  admin may attest the closure. That is a statement by a person and never counts as verified.
- *Verification.* If the owner claims a fix and the alias still leads to something, no run counts. The case returns
  to `confirmed` when the verification window ends. It can leave that state by removal of the alias, or by a risk
  acceptance.
- *Regression.* An alias that returns after the closure and leads to an existing name does not reopen the case, since
  only `exposed` does.

`control.resolver` is the resolver that showed the chain that decided, not one that showed no alias or another. Without
an alias it is the one that gave the first answer.

Facts: `aliases` (the chain after the target that decided, at most 16 names); `otherAliases` (the chain in the other
answer, only if it is a different one); `missingName` (`E`, if it does not exist);
`missingDomain` (`R`, only with `alias_domain_not_found`); `service` (id from §6.4, if a name in the chain matched;
if several did, the one that decided, otherwise the first); `addresses`, `uncheckedAddresses`
and `deniedAddresses` as in §1.1, only if step 4 was reached; and one entry in `facts.perAddress` for the address
that was asked, with `http` as in §4. In its `body`, `matcherId` is the id of the service and `matched` says
whether the sign was present. If no connection was made, `perAddress` has the addresses tried, each with
`service_unreachable`, or `vantage_error` for an error of this machine. The root of the DNS is written as `.`. Alias names are public DNS data and are recorded in the presentation format of the DNS, in
which unprintable bytes are escaped.

### 6.7 Limits, stated plainly

False negatives, where an exposure exists and the recipe does not say `exposed`:

- **Aliases that the DNS does not show.** Some DNS providers replace an alias by addresses (ALIAS, ANAME,
  "flattening", Route 53 alias records, proxied Cloudflare records). The result is `no_alias`, although the hosting
  service behind it may have no such site, or that of a stranger. A stranger cannot bring this about, but an owner who
  switches such a feature on hides a visible alias without removing it, and the case can then close. The alias has to
  be removed at the DNS provider, not only from the answers.
- **Aliases that are not always shown.** With weighted, rotating or geographic records the target can be an alias in one
  answer and have addresses of its own in the next. A look-up that does not show the alias gives `no_alias`.
- **Services that are not in §6.4.** If the name exists, the result is `alias_target_exists`, which is inconclusive,
  although the page may say that there is no such site. This includes a CDN in front of a missing bucket.
- **A domain that is registered but whose name servers are gone**, or whose zone was deleted at a DNS host where
  anyone can create it again, gives `resolver_failure`.
- **Domains whose operator gives names to customers** without being on the Public Suffix List. If the target is
  `www.a.provider.example` and its alias leads to a name `b.provider.example` that a former customer gave up, the
  result is `alias_within_domain`, although the next customer may get that name. The recipe does not know which part
  of the domain the organisation has proven. Giving it that as a parameter is a change for version 2.
- Only the target's CNAME is examined, not its MX, NS, SRV or TXT records. If a part of the target's domain is
  delegated to name servers that a stranger controls, he decides what exists there, and can also answer that `E` does
  not exist. That exposure is the delegation, and this recipe does not look for it.
- A name that has already been taken over is `alias_target_exists` or `service_name_in_use`. The recipe does not say
  `exposed`, but it does not clear the name either.

Repairs that cannot be verified:

- **Creating the missing resource again**, which providers recommend, and **pointing the alias to another service that
  works.** Both are inconclusive for good, because each looks like a takeover. Only removing the alias can be verified.
  The first candidate for version 2 is a parameter that records the name that was missing (ADR 0009): an alias that
  leads to a different name could then be told apart from the same name existing again.
- For the same reason a finding about an alias that was never broken cannot be dismissed by a check as long as the alias
  is there. The case stays `new` until somebody attests its closure.

False positives, where the recipe says `exposed` and nobody could claim the name: reservations, verified domains
and other protections by the provider; a domain that is registered but not in the DNS; a name that its operator
gives to nobody.

The resolvers decide what exists. A resolver that filters malicious or unwanted domains and answers NXDOMAIN for
them makes a working alias look dangling; one that replaces NXDOMAIN by an address of its own hides every dangling
alias. One that answers every AAAA query with an empty NOERROR, as dnscrypt-proxy does with `block_ipv6`, leaves
only contradictions for names that do not exist: the result is then `resolver_failure`, and such a vantage point can
neither reproduce a dangling alias nor confirm that a name is gone. Vantage points must use resolvers that do none of
this, and different ones where possible. Changes become visible
only when the resolver's cache expires. The Public Suffix List is the copy compiled into the binary.

## 7. Reasons of sections 5 and 6 in plain words

For the interface: `docs/design/DESIGN.md` does not exist on the branch where these recipes were specified. Its
owner takes these over into the section on reasons. The codes that sections 1 to 4 already define keep their
wording. `{…}` is filled from the facts. With `alias_target_exists` and `service_name_in_use` the interface must not
suggest that pointing the alias to another service, or creating the resource again, will close the case.

| Reason code | Outcome | Plain words |
|---|---|---|
| `certificate_expired` | `exposed` | The certificate expired on {notAfter}. |
| `certificate_name_mismatch` | `exposed` | The certificate was not issued for this host name. |
| `certificate_not_yet_valid` | `exposed` | The certificate is not valid before {notBefore}. |
| `certificate_untrusted` | `exposed` | The certificate does not lead to a certificate authority that this vantage point trusts. If `selfSigned`: The certificate is self-signed. |
| `certificate_valid` | `not_exposed` | The certificate is in date, matches the host name and is trusted by this vantage point. |
| `watched_defect_absent` | `not_exposed` | The problem this case is about is gone, but the certificate has another one: {defects, uncertainDefects}. |
| `validity_boundary` | `inconclusive` | The certificate starts or stops being valid within minutes of this check. The clock is not exact enough to decide. |
| `no_alias` | `not_exposed` | The name is no longer an alias, or never was. |
| `alias_target_exists` | `inconclusive` | The alias leads to {first of aliases}, which exists. Quittance cannot see who created it: you, or a stranger who has taken over this name. Check now that it is yours. To have the fix verified, remove the alias at your own DNS or change it to address records, then check again. If `missingName`: From there the alias leads on to {missingName}, which does not exist. |
| `alias_within_domain` | `not_exposed` | The alias is broken: {missingName} does not exist. It is in the same registrable domain as this name, so only the operator of that domain can create it. If the operator gives names there to customers, one of them could. |
| `service_name_in_use` | `inconclusive` | The hosting service has a site under this name. Quittance cannot see who created it: you, or a stranger who has taken over this name. Check now that it is yours. To have the fix verified, remove the alias at your own DNS or change it to address records, then check again. |
| `alias_domain_not_found` | `exposed` | The alias leads into {missingDomain}, a domain that is not in the DNS. If it is unregistered, anyone who registers it controls this name. Check with a registrar now. |
| `service_name_not_found` | `exposed` | The alias leads to {missingName}, which no longer exists at the hosting service. The provider says other customers can take such names. |
| `service_says_unclaimed` | `exposed` | The hosting service says that it has no site for this name. The provider says any of its customers can create one. |
| `alias_target_not_found` | `exposed` | The alias leads to {missingName}, which does not exist. Whether a stranger could create it is not known. |
| `service_answer_unclear` | `inconclusive` | The hosting service answered, but not in a way that shows whether the site exists. |
| `service_unreachable` | `inconclusive` | The hosting service gave no usable answer, so it is not known whether the site exists. |

`tls_error` and `vantage_error` can now come from `tls.certificate` too, and `rate_limited`, `server_error`,
`resolver_failure` and `vantage_error` from `dns.dangling_cname`. Their wording must not mention a path or a port
only.

## 8. Required tests

For each recipe: one test per row of its outcome table against in-process fake servers (reached through
`netguard.StrictWithAllow`), multi-address cases (one exposed among several; all clean; mixed with inconclusive;
not for `dns.dangling_cname`, which asks one address),
parameter validation (every rejection rule), the cap on the body where one is read, and the secret-hygiene test: a fake server returns a
body containing a canary string on a matching path, and the canary appears nowhere in the observation, the logs or
any stored row.

In addition, for `tls.certificate`, with an injected clock and test roots:

- each defect alone and all pairs that can occur together; every defect while not watched; each certificate
  boundary at exactly 5 minutes, just inside and just outside, on both sides;
- an expired leaf from a trusted root is `expired` and not `untrusted_chain`; an expired intermediate below a leaf
  that is in date is `untrusted_chain`; a missing intermediate is `untrusted_chain`, and no connection is made to
  the issuer address in the certificate;
- a certificate with the target only in its common name is `name_mismatch`; a wildcard covers one label and not
  two;
- plain HTTP on the port, a handshake that hangs, and a server that demands a client certificate under TLS 1.2 are
  `tls_error`;
- a canary string in the subject, the issuer and the alternative names appears nowhere in the observation or the
  logs;
- several addresses, of which one has only a defect that is not watched: the reason is `watched_defect_absent` in any
  order of the addresses;
- `recipes.All()` does not contain the recipe as long as the next test does not exist;
- the server refuses observations outside the limits of §5.3, point 3, in `internal/checks`. This test comes with the
  rule, before the recipe is added to `recipes.All()`.

In addition, for `dns.dangling_cname`, with a fake resolver and a fake service:

- each row of §6.3, with a two-label public suffix, a private suffix, a top-level domain that is not on the list
  and one that is on the list but not in the root zone; an NXDOMAIN in the first answer that the direct look-up of
  the end contradicts; chains of several aliases and a loop;
- NXDOMAIN for one type and an empty NOERROR for the other, for the target and for the end, in both orders; one type
  that fails while the other is empty or has an address; two different chains, with the broken one in either answer,
  and with the same outcome, where the one whose service was asked goes first in either answer;
- a completed takeover is never `not_exposed`: the missing name exists with and without an address, or has become an
  alias to a missing name in the target's own domain; the removal of the alias is `not_exposed`;
- the outcome and the reason in every row of §6.3, §6.5, §6.6 and §7 are those of the code, also where several rows have
  the same reason;
- an address of the target that does not belong to the alias, and an alias that changes before the request: the other
  host gets no request;
- each form of §6.4, and near misses: `s3.amazonaws.com.example.net`, `xs3.amazonaws.com`, two labels before the
  region or before `azurewebsites.net`;
- the fake service counts requests: none unless the alias leads to a service that needs one, and exactly one then,
  also after an error answer;
- the resolver's query log contains only the target, the end, and, only where §6.3 needs them, its registrable
  domain and its public suffix;
- the sign with status 200, the sign in the part of the body beyond the limit, and a gzip-encoded body.
