# ADR 0006 — Notes from implementing netguard and the first three recipes

- Status: Accepted (CTO, phase 3A gate, 2026-12-24). Changing the version 1 tables in place is confirmed: nothing has been released and no evidence exists
- Date: 2026-12-24
- Author: Backend Engineer
- Input: `docs/architecture/netguard.md`, `docs/architecture/recipes.md`, ARCHITECTURE.md section 6

The two specifications were updated in the same change. This records what was corrected or decided, and why.

## Corrections to the deny table

- `100:0:0:1::/64` (dummy IPv6 prefix, RFC 9780) is in the IANA registry and was missing. Added.
- Everything outside `2000::/3` is denied. The registries do not list deprecated forms such as `::127.0.0.1`
  and `fec0::/10`, nor unallocated space, so the table alone would have allowed them.

The registry files are those of 2026-12-24 (IPv4 last modified 2026-12-08, IPv6 2026-10-13).

## Ways past the rules that the specification did not foresee

Each was found in the source of Go 1.27.5 and is covered by a test, except the third.

- `http.Transport` logs the bytes of a server that speaks before it is asked. netguard holds them back.
- `http.Client` quotes an invalid `Location`, and `net/http` a malformed status line, in the error. netguard
  returns errors with fixed texts.
- On Windows, chain verification with the system pool may fetch issuers from URLs in the target's
  certificate. netguard verifies against its own pool: the Mozilla root list plus the root store of the machine,
  which by itself lacks the roots that Windows installs on demand. The list is a new dependency. macOS also verifies in the operating
  system; it is not a supported vantage platform until that is examined.
- Windows reports a refused connection as `WSAECONNREFUSED`, which is not `syscall.ECONNREFUSED`. Without its own
  table every closed port would have been a `vantage_error` there.

## Interpretations

- **Accepted connection, no answer.** The table of `http.path_exposed` says "timeout"; section 1.2 says
  "connection attempt". Only the latter can be `filtered`. A slow server is `protocol_error`, otherwise a tarpit
  could be recorded as closed.
- **Body over the limit.** Section 4 both limits the body and calls an excess an error. A match in the part read
  is an observation; no match proves nothing.
- **One address family unknown.** `not_exposed` is not concluded from half of the addresses.
- **Control endpoint.** It passes the address policy, unlike the resolvers. It counts per address family.
- **Alias at the challenge name.** It is not followed. A wildcard or dangling CNAME to a name of someone else, on
  name servers that serve both zones, would otherwise prove the domain to that person. The cost is that the
  challenge cannot be delegated by CNAME. The architect may decide otherwise, but then the alias must be a fact.
- **Regular expressions.** Go cannot interrupt a match, and 1000 instructions allowed half a minute of one core per
  address. What guarantees the bound is that the matcher reads through a reader that ends with the context of the
  job; the limit of 100 instructions does not, it only keeps the usual cost low. Few matches run at once. Measured for
  one match of 1 MiB of ASCII letters that keep the pattern busy, on the development machine, whose load varies:
  `[ab]{97}c` (100 instructions) 1.2 to 2.8 seconds, `(?:\pL?){47}\d` (97 instructions) 1.1 to 2.5 seconds,
  `(?:\pL?){48}\d` (99 instructions) 1.2 to 5.0 seconds. An earlier version of this note gave 4 to 5 seconds for the
  worst patterns tried, and an independent reviewer measured about 6 seconds for `(?:\pL?){47}\d` and found it
  costlier than `[ab]{97}c`. No claim is made that any of these is the most expensive pattern accepted. Several
  addresses with such a body may use up the job, which gives `inconclusive`.
- **Paths.** Doubly encoded and `..;` parent segments are rejected, as the encoded ones are. A percent sign that
  begins no encoding after the first decoding no longer ends the check: `/a/%252e%252e/%25zz` was accepted.
- **Vantage to server.** Plain HTTP only to the same machine, since requests carry a credential.
- **Connector ports.** Rule 9 lets the allow-list name a port but the variable holds only prefixes. The syntax
  `prefix:port` was added.
- **Result.** `control` and `facts` have the shape in `internal/recipes/recipe.go`. The fact `controlPorts` is new;
  recipes.md asked for the "control result" without naming a member.
- **`netguard.New` returns an error** if the machine has no root certificates, and `HTTPClient` takes a
  certificate mode. A container image without a certificate bundle therefore fails at start.
- **Test hooks** are exported functions named `...ForTest`; see netguard.md, section 3.

## Decisions of the architect after the first review

- **Address family not available at the vantage point.** The result for such an address stays `inconclusive`. It was
  not observed, and a firewall fix for IPv4 only that leaves IPv6 open must never be recorded as closed. It has its own
  reason, `address_family_unavailable`, so that people see the cause and can add a vantage point with IPv6.
  Consequence: a case on a dual-stack name can be verified closed only by vantage points that reach both families.
  IPv6 is therefore not required of vantage points, but one without it cannot close such a case. The reason is
  not derived from the error of the connection, which a remote router can cause too, but from asking the operating
  system for a route (recipes.md, section 1.1). This also covers containers whose attempts fail with "cannot assign
  requested address", which was a `vantage_error` or `protocol_error` before.
  A link-local source address counts as "no usable route" for IPv6 only. For IPv4 it did too at first, but a machine
  whose only address is in `169.254.0.0/16` behind address translation reaches the internet. There every timeout was
  blamed on a missing family, and a filtered port could not be recorded as `filtered`.
- **More addresses than the bound.** The bound is 16 instead of 8, because dual-stack load balancers commonly return
  8 addresses of each family. Beyond it, the number of addresses that were not checked is a fact, and `not_exposed`
  becomes `inconclusive` with reason `too_many_addresses`: it would say nothing about the others.

These change the outcome tables of version 1 rather than adding a version 2, because no version has been released and
no evidence made with the earlier tables exists.

## Consequences to know about

- `QUITTANCE_DNS_RESOLVERS` and the other two variables are parsed by `config.LoadChecks` and
  `config.LoadConnectorAllowedCIDRs`. No subcommand calls them yet; the track that adds the vantage and
  the connectors does, and also logs the start-up warning for the `Development` policy.
