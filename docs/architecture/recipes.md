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

### 1.1 Resolution (used by every recipe except `ownership.dns_txt`)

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

A recipe checks every allowed address. The outcome is `exposed` if any address is exposed; `not_exposed`
only if every address is `not_exposed`; otherwise `inconclusive`. Per-address results are recorded in
`facts.perAddress` (address, outcome, reason). The combined reason is that of the first address, in
ascending order, with the combined outcome.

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

## 5. Recipes added in Phase 5

`tls.certificate` and `dns.dangling_cname` get their sections, with outcome tables, before Phase 5 code starts.

## 6. Required tests

For each recipe: one test per row of its outcome table against in-process fake servers (reached through
`netguard.StrictWithAllow`), multi-address cases (one exposed among several; all clean; mixed with
inconclusive), parameter validation (every rejection rule), the 1 MiB cap, and the secret-hygiene test:
a fake server returns a body containing a canary string on a matching path, and the canary appears
nowhere in the observation, the logs or any stored row.
