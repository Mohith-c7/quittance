# netguard specification

Status: binding for implementation (entry condition for Phase 3). Package: `internal/recipes/netguard`.

netguard is the only code in the product allowed to open a network connection to a host chosen by data:
check recipes, ownership challenges and connectors all go through it. Its job is to make it impossible
for a user, a finding, a DNS answer or a redirect to steer the platform at an address that is not on the
public internet.

## 1. Rules

1. **One door.** Only netguard may call `net.Dial*`, construct a `net.Dialer`, an `http.Client`, an
   `http.Transport` or a `tls.Dialer`, or use `http.Get`, `http.Post`, `http.DefaultClient` or
   `http.DefaultTransport`. The same holds for sockets that can send without connecting (`net.ListenPacket` and
   its kind, socket calls of `syscall` and `x/sys`) and for every package of `golang.org/x/net` except
   `publicsuffix` and `idna`. Dot imports are not allowed anywhere, because they hide where a name comes from. A test walks the module's Go source and fails on any such use outside
   `internal/recipes/netguard`, `internal/store` (database driver), the server's own listener, test files
   and `internal/testutil`. The vantage client's connection to the Quittance server is created by a
   separate, explicitly named constructor in netguard that is exempt from the address policy because its
   destination comes from operator configuration. Its requests carry the vantage's credential, so it accepts an
   `http://` URL only for `localhost` or a loopback address; every other server needs `https://`.
   `*http.Client` and `*http.Transport` may be mentioned, for example as a parameter, but not as the element of an
   array, slice or map or as the type in a type declaration, because `[]*http.Client{{}}` constructs a client.
   The test reads syntax, not types. It is a guard against mistakes and does not see a client that is constructed
   through a type argument (`list[*http.Client]{{}}`) or through reflection; review has to.
2. **Resolve, validate, then dial the literal.** A name is resolved, every candidate address is
   validated, and the connection is made to the validated IP literal, never to the name again. This
   closes DNS rebinding between check and use. Destinations that come from operator configuration rather
   than from data are exempt from the address policy: the resolvers in `QUITTANCE_DNS_RESOLVERS` and the
   Quittance server that a vantage talks to. The address of an authoritative name server comes from the DNS
   and is validated. So is `QUITTANCE_VANTAGE_CONTROL_ADDR`: reaching a private address would say nothing
   about the path to the internet.
3. **Normalise before judging.** Parse into `netip.Addr`; reject if it has a zone; apply `Unmap()` so
   IPv4-mapped IPv6 is judged as IPv4; then test against the deny table. Textual forms that
   `netip.ParseAddr` rejects (octal, hexadecimal, short forms such as `127.1`) are rejected, not interpreted.
4. **Default deny.** An address is allowed only if it is not in the deny table (§2) and its family is
   IPv4 or IPv6. There is no allow-by-category shortcut such as `IsGlobalUnicast`.
5. **No proxies.** HTTP transports are built with `Proxy: nil`; environment proxy variables are ignored.
6. **No automatic redirects.** HTTP clients return the redirect response to the caller
   (`CheckRedirect` returns `http.ErrUseLastResponse`). A `Location` header that is not a valid URL is
   removed, because `http.Client` would quote it in an error.
7. **Bounded everything.** Every operation takes a context with a deadline. Callers must pass a maximum
   response size; netguard wraps bodies in a limiting reader and, when it decompresses, limits the
   decompressed size. Connection, TLS-handshake and header timeouts are set explicitly.
   A client does not ask for compression; gzip that arrives anyway is decompressed within the limits.
8. **No connection reuse across checks.** Keep-alives are disabled so one check cannot inherit another's connection.
9. **Ports.** Recipes may use any port from 1 to 65535. Connectors may use only 443 unless the operator
   allow-list (§3) names another. An entry of the allow-list is a prefix (`10.1.0.0/16`, port 443) or a
   prefix and a port (`10.1.0.0/16:8443`).
10. **What a target sends stays out of errors and logs.** Errors of `net/http` and `crypto/tls` that may
   quote the peer are replaced by fixed texts. Bytes that a server sends before it has received a request
   are held back, because `http.Transport` would write them to the standard logger.
11. **Certificate verification does not leave the process.** On Windows, Go's system pool delegates to an
   operating-system function that downloads issuers from URLs in the certificate, which a target controls.
   netguard uses its own pool instead: the Mozilla root list (`golang.org/x/crypto/x509roots/fallback/bundle`,
   compiled in) and the certificates in the machine's `ROOT` store, without those in its `Disallowed` store.
   The store alone would not do: Windows installs many public roots only when a chain first needs them. The
   pool is built at start. A public root newer than the compiled-in list and not yet installed is unknown, so
   `chainValidated: false` can then be wrong until Quittance is updated; the module must be kept current. On other
   systems the installed root certificates are used as they are.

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
| `100:0:0:1::/64` | dummy IPv6 prefix |
| `2001::/23` | IETF protocol assignments (includes Teredo `2001::/32`, benchmarking, AMT, AS112, ORCHID) |
| `2001:db8::/32`, `3fff::/20` | documentation |
| `2002::/16` | 6to4 (embeds an IPv4 address) |
| `2620:4f:8000::/48` | AS112 |
| `5f00::/16` | SRv6 SIDs |
| `fc00::/7` | unique local (includes `fd00:ec2::254`) |
| `fe80::/10` | link-local |
| `ff00::/8` | multicast |
| `::/3`, `4000::/2`, `8000::/1` | everything outside `2000::/3`, the only space allocated as global unicast; covers forms the registries do not list, such as `::127.0.0.1` (IPv4-compatible) and `fec0::/10` (site-local) |

## 3. Policies

netguard exposes a `Policy` value passed to its constructors; there is no global switch.

| Policy | Used by | Behaviour |
|---|---|---|
| `Strict` | recipes in `server` and `vantage` mode | deny table enforced, no exceptions |
| `StrictWithAllow(addrs…)` | tests only | deny table enforced except for an explicit list of exact `ip:port` pairs (the fake targets a test started) |
| `Development` | the vantage point inside `quittance dev` when `QUITTANCE_DEV_LAB_DOMAIN` is set, and nothing else (ADR 0014, section 4). No production binary can use it | loopback and private ranges permitted (`127.0.0.0/8`, `::1`, RFC 1918 and `fc00::/7` except the metadata range `fd00:ec2::/32`; nothing else, in particular not `169.254.0.0/16`); every observation made under it carries `netguard: relaxed`; a warning is logged at start-up |
| `Connector(cidrs…)` | connectors | deny table enforced except for operator-configured `QUITTANCE_CONNECTOR_ALLOWED_CIDRS` (empty by default) |

`StrictWithAllow` exists only in `internal/testutil/fakenet`. It needs a hook in netguard, because Go cannot
export something to test code of other packages only. Such hooks have names that end in `ForTest`, and the
source-walk test fails if any code outside test files and `internal/testutil` uses one.

## 4. API shape

```go
func New(policy Policy, resolver *Resolver) (*Guard, error)                          // fails without root certificates
func (g *Guard) Resolve(ctx context.Context, host string) (Resolution, error)        // allowed, denied, status, resolver
func (g *Guard) Judge(addrs []netip.Addr) (allowed, denied []netip.Addr)             // the judgement of Resolve, without a lookup
func (g *Guard) DialTCP(ctx context.Context, addr netip.AddrPort) (net.Conn, error)  // validates addr again
func (g *Guard) RoutedFamilies() (Families, error)                                   // families with a route; sends nothing
func (g *Guard) QueryAuthority(ctx context.Context, server netip.Addr, name string, t RecordType) (Answer, error)
func (g *Guard) HTTPClient(target netip.AddrPort, serverName string, limits Limits, mode CertificateMode) (*http.Client, error)
func (g *Guard) ObserveTLS(ctx context.Context, target netip.AddrPort, serverName string, connect, handshake time.Duration) (tls.ConnectionState, error)
func (g *Guard) VerifyChainAt(certs []*x509.Certificate, at time.Time) (root *x509.Certificate, ok bool)
func NewVantageServerClient(server *url.URL, limits Limits) (*http.Client, error)    // exempt from the policy
func ValidHostname(s string) bool                                                    // is in normal form
func NormaliseHostname(s string) (string, error)                                     // finding-mapping.md, section 3
```

`ObserveTLS` and `VerifyChainAt` are for `tls.certificate` (recipes.md, section 5). `ObserveTLS` dials like
`DialTCP`, completes one handshake in the mode `ObserveCertificate`, closes the connection without sending application data and returns the state of
the handshake; its errors are `*DialError` and `*TLSError`, as for `HTTPClient`. `VerifyChainAt` verifies the first certificate, with the others as intermediates, against the
guard's root pool at the given time, for server authentication and without a host name, and sends nothing. If several roots are possible it returns the one with the lowest SHA-256; the zero time is no time at which a chain is valid. The pool itself is not handed out.

`HTTPClient` returns a client whose transport can connect only to the one validated address it was built
for, so a request cannot be redirected to another address by any means. `DialTCP` re-validates the
address it is given: validation is never the caller's responsibility. If this machine has no usable route for the
family of the address, `DialTCP` says so (`DialNoFamily`) instead of `DialUnreachable`; recipes.md, section 1.1, says how
that is determined. The check, like `RoutedFamilies`, connects UDP sockets, which sends nothing. Two of the addresses
it asks about are fixed in the code and the third has passed the policy.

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
