# netguard specification

Status: binding for implementation (entry condition for Phase 3). Package: `internal/recipes/netguard`.

netguard is the only code in the product allowed to open a network connection to a host chosen by data:
check recipes, ownership challenges and connectors all go through it. Its job is to make it impossible
for a user, a finding, a DNS answer or a redirect to steer the platform at an address that is not on the
public internet.

## 1. Rules

1. **One door.** Only netguard may call `net.Dial*`, construct a `net.Dialer`, an `http.Client`, an
   `http.Transport` or a `tls.Dialer`, or use `http.Get`, `http.Post`, `http.DefaultClient` or
   `http.DefaultTransport`. A test walks the module's Go source and fails on any such use outside
   `internal/recipes/netguard`, `internal/store` (database driver), the server's own listener, test files
   and `internal/testutil`. The vantage client's connection to the Quittance server is created by a
   separate, explicitly named constructor in netguard that is exempt from the address policy because its
   destination comes from operator configuration.
2. **Resolve, validate, then dial the literal.** A name is resolved, every candidate address is
   validated, and the connection is made to the validated IP literal, never to the name again. This
   closes DNS rebinding between check and use.
3. **Normalise before judging.** Parse into `netip.Addr`; reject if it has a zone; apply `Unmap()` so
   IPv4-mapped IPv6 is judged as IPv4; then test against the deny table. Textual forms that
   `netip.ParseAddr` rejects (octal, hexadecimal, short forms such as `127.1`) are rejected, not interpreted.
4. **Default deny.** An address is allowed only if it is not in the deny table (§2) and its family is
   IPv4 or IPv6. There is no allow-by-category shortcut such as `IsGlobalUnicast`.
5. **No proxies.** HTTP transports are built with `Proxy: nil`; environment proxy variables are ignored.
6. **No automatic redirects.** HTTP clients return the redirect response to the caller
   (`CheckRedirect` returns `http.ErrUseLastResponse`).
7. **Bounded everything.** Every operation takes a context with a deadline. Callers must pass a maximum
   response size; netguard wraps bodies in a limiting reader and, when it decompresses, limits the
   decompressed size. Connection, TLS-handshake and header timeouts are set explicitly.
8. **No connection reuse across checks.** Keep-alives are disabled so one check cannot inherit another's connection.
9. **Ports.** Recipes may use any port from 1 to 65535. Connectors may use only 443 unless the operator
   allow-list (§3) names another.

## 2. Deny table

Derived from the IANA IPv4 and IPv6 Special-Purpose Address Registries plus multicast and known
cloud-metadata addresses. The implementer MUST check this table against the current registries
(`https://www.iana.org/assignments/iana-ipv4-special-registry/` and
`https://www.iana.org/assignments/iana-ipv6-special-registry/`), keep a dated copy of the registry CSV
files under `internal/recipes/netguard/testdata/`, and add a test that every registry prefix is denied.
If the registries contain a prefix missing here, the registry wins and this table is corrected.

IPv4:

| Prefix | What it is |
|---|---|
| `0.0.0.0/8` | "this network" (includes the unspecified address) |
| `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` | private use |
| `100.64.0.0/10` | shared address space (carrier-grade NAT; also some cloud metadata services) |
| `127.0.0.0/8` | loopback |
| `169.254.0.0/16` | link-local (includes the common cloud metadata address `169.254.169.254`) |
| `192.0.0.0/24` | IETF protocol assignments |
| `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24` | documentation |
| `192.31.196.0/24`, `192.175.48.0/24` | AS112 |
| `192.52.193.0/24` | AMT |
| `192.88.99.0/24` | deprecated 6to4 relay anycast |
| `198.18.0.0/15` | benchmarking |
| `224.0.0.0/4` | multicast |
| `240.0.0.0/4` | reserved (includes limited broadcast `255.255.255.255`) |
| `168.63.129.16/32` | Azure platform endpoint reachable only from inside Azure |

IPv6:

| Prefix | What it is |
|---|---|
| `::/128`, `::1/128` | unspecified, loopback |
| `::ffff:0:0/96` | IPv4-mapped (judged as IPv4 after `Unmap`; a mapped address that survives is denied) |
| `64:ff9b::/96`, `64:ff9b:1::/48` | NAT64 (embeds an IPv4 address) |
| `100::/64` | discard-only |
| `2001::/23` | IETF protocol assignments (includes Teredo `2001::/32`, benchmarking, AMT, AS112, ORCHID) |
| `2001:db8::/32`, `3fff::/20` | documentation |
| `2002::/16` | 6to4 (embeds an IPv4 address) |
| `2620:4f:8000::/48` | AS112 |
| `5f00::/16` | SRv6 SIDs |
| `fc00::/7` | unique local (includes `fd00:ec2::254`) |
| `fe80::/10` | link-local |
| `ff00::/8` | multicast |

## 3. Policies

netguard exposes a `Policy` value passed to its constructors; there is no global switch.

| Policy | Used by | Behaviour |
|---|---|---|
| `Strict` | recipes in `server` and `vantage` mode | deny table enforced, no exceptions |
| `StrictWithAllow(addrs…)` | tests only | deny table enforced except for an explicit list of exact `ip:port` pairs (the fake targets a test started) |
| `Development` | recipes only when `QUITTANCE_ENV=development` | loopback and private ranges permitted; every observation made under it carries `netguard: relaxed`; a warning is logged at start-up |
| `Connector(cidrs…)` | connectors | deny table enforced except for operator-configured `QUITTANCE_CONNECTOR_ALLOWED_CIDRS` (empty by default) |

`StrictWithAllow` exists only in a file with the `_test.go` suffix or in `internal/testutil`, so it cannot
be reached from production code.

## 4. API shape (indicative)

```go
type Guard struct{ /* policy, resolver, clock */ }

func New(policy Policy, resolver Resolver) *Guard
func (g *Guard) Resolve(ctx context.Context, host string) (allowed []netip.Addr, denied []netip.Addr, err error)
func (g *Guard) DialTCP(ctx context.Context, addr netip.AddrPort) (net.Conn, error)        // validates addr again
func (g *Guard) HTTPClient(target netip.AddrPort, serverName string, limits Limits) *http.Client  // pinned to one address
```

`HTTPClient` returns a client whose transport can connect only to the one validated address it was built
for, so a request cannot be redirected to another address by any means. `DialTCP` re-validates the
address it is given: validation is never the caller's responsibility.

## 5. Required tests

- Every prefix in §2, at its first, last and a middle address, is refused; neighbouring public addresses are allowed.
- IPv4-mapped IPv6 forms of denied IPv4 addresses are refused.
- Zoned addresses, and textual forms outside `netip.ParseAddr`, are refused.
- A name that resolves to a public and a private address yields only the public one as allowed and
  records the other as denied; a name resolving only to denied addresses yields no allowed address.
- Rebinding: a resolver that answers public on the first query and private on the second cannot cause a
  connection to the private address.
- An HTTP 3xx response to a denied or a different host is returned, not followed.
- `HTTP_PROXY`, `HTTPS_PROXY` and `ALL_PROXY` set in the environment have no effect.
- A response larger than the limit, and a small compressed response that expands beyond the limit, are cut off with an error.
- The source-walk test in rule 1 fails when a forbidden call is added outside netguard (prove it with a fixture).
