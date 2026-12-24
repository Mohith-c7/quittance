# ADR 0009: The recipes `tls.certificate` and `dns.dangling_cname`

- Status: Accepted (CTO, phase 5A gate, 2026-12-24)
- Date: 2026-12-24
- Author: Principal Software Architect (security checks)
- Specification: `docs/architecture/recipes.md`, sections 5 to 8; `docs/architecture/finding-mapping.md`, sections 4.4 and 4.5; `docs/architecture/netguard.md`, section 4
- Requirements: E4.1 to E4.4, product rules 1, 5, 6 and 7

## Context

Both recipes make statements that are easy to overstate. "The certificate is bad" depends on a clock and on a list
of trusted roots. "This name can be taken over" cannot be shown without doing it.

## Decisions on `tls.certificate`

1. **Four defects: expired, wrong name, not yet valid, untrusted chain.** Each follows from one handshake and stops
   ordinary clients.
2. **The case names the defects it watches.** `exposed` needs a watched one. If it is gone and another is there,
   the result is `not_exposed` with its own reason, `watched_defect_absent`, and the others are facts.
3. **The defects are independent.** The chain is judged at an instant at which the leaf is valid, and without the
   name. Go's verifier stops at the first problem, so an expired certificate would otherwise always count as
   untrusted as well.
4. **Trust is netguard's root pool.** The root that was used is recorded by its hash.
5. **Clock.** Everything that depends on time is judged at 5 minutes before and after the reading. If the two
   differ, the result is inconclusive. Larger errors are the server's to refuse, by comparing the times in the
   observation with the lease and the receipt.
6. **No names from the certificate are recorded.**

| Rejected | Why |
|---|---|
| Any defect gives `exposed`, no parameter | A finding "expired" would be confirmed by an untrusted issuer, which nobody claimed |
| `inconclusive` if another defect remains | The condition was determined. "Inconclusive" would say that the check failed, and the case could never close although its claim is settled. A case that needs a good certificate watches all four |
| A defect `self_signed` | It would close when one untrusted certificate replaces another |
| Checking revocation | It contacts a host other than the target, named by the target's certificate |
| Fetching missing intermediates | The same |
| Taking the time from the target (`Date` header) or from an NTP server | The target would decide its own result; NTP is a new outbound protocol and dependency for something that the server can check |
| A margin of hours | It would not catch a clock that is wrong by a day either, and would leave certificates that last days undecided for much of their life |
| Accepting a certificate from a handshake that did not complete | Under TLS 1.2 the server has not always shown that it holds the key by then. The cost is that servers that require a client certificate may give `tls_error` |

## Decisions on `dns.dangling_cname`

1. **Only the configured resolvers are asked, and at most one request goes to the target.** The task for this
   recipe forbids contacting the provider directly. That is read here to include their name servers, unlike in
   `ownership.dns_txt`. The cost is dependence on an honest resolver.
2. **Four different positive reasons** for what is missing: a whole domain, a name at a known service, a site
   according to the service, or just a name. Each claims only what was seen. A missing domain is recognised by an
   NS query for the registrable domain, with the ICANN part of the Public Suffix List.
3. **Three services**: Amazon S3, Elastic Beanstalk and Azure App Service. For these the provider's documentation
   says that others can take the name.
4. **An alias to a missing name inside the target's own domain is not an exposure**, because only the operator of that
   domain creates names in it. This does not exclude every stranger: an operator may give names to customers, and the
   recipe cannot see that (recipes.md, section 6.7). It applies only if the target is an alias of the missing name
   itself. If other names lie between, they exist, and point 6 applies.
5. **One address is asked, not all.** A hosting service selects the site by host name, so one address answers for all,
   and one request is all that the question needs. This is an exception to "every resolved address is checked" in
   ARCHITECTURE.md, section 6, and is stated there.
6. **A name that exists again is not proof of a fix.** The owner may have repaired it or a stranger may have taken it,
   and no observation from outside tells the two apart. Recording a completed takeover as verified closed is the worst
   error this product could make. The reasons `alias_target_exists` and `service_name_in_use` are therefore
   `inconclusive`. They neither close a case nor dismiss a finding as not reproduced. The same question was put to every
   other `not_exposed` reason: could a stranger who took the name produce it? The answers are in the table in
   recipes.md, section 6.6.

   **The cost:** version 1 cannot verify a fix in which the alias is pointed to another working service, or the missing
   resource is created again, although Microsoft recommends the latter. Only removing the alias (or replacing it by
   address records) can be verified. A finding on an alias that works stays open as long as the alias is there.

| Rejected | Why |
|---|---|
| `not_exposed` with a warning if the name exists again, as first proposed | More repairs could be verified. But a completed takeover would be recorded as a verified fix, and a warning beside a verdict does not make the verdict right |
| Asking the provider or a registrar whether the name is free | Contacts third parties about the customer's weakness, and the answer is not proof either |
| Asking authoritative name servers | They belong to the provider or to a stranger |
| A parameter for the expected service | The chain already shows it |
| `inconclusive` for a missing name at an unknown operator | The dangling alias itself was observed. The reason says that nothing more is known |
| Copying the fingerprints of `can-i-take-over-xyz` or of nuclei | They are not primary sources, the first needs attribution, and at least one of the second, `github-takeover`, also matches sites that exist |
| Including GitHub Pages now | The takeover is documented, the text of the page was only observed. It is the first candidate for version 2 |
| Mapping `aws-bucket-takeover` | A real finding behind a flattened alias would be dismissed as not reproduced, and one behind a CDN would never be settled |

## Corrections made during implementation

The specification was changed in the same change as the code. Each point has a test.

- **`publicsuffix` can call a private suffix one of ICANN.** The package returns the flag of the last node it
  visited, not that of the rule that matched. With the algorithm as first written, an alias to a missing
  `….s3.dualstack.us-east-1.amazonaws.com` made `dualstack.us-east-1.amazonaws.com` a registrable domain, and the
  recipe could have claimed that anybody may register it. The flag is now read by asking about the suffix itself.
- **An alias in only one of two answers.** If the A answer showed no alias and the AAAA answer showed a broken
  one, the first version said `name_not_found` or `no_alias`, both `not_exposed`. The alias that was seen now counts.
  An address counts for the end of the chain only if it belongs to that end. (Extended after the review, see below.)
- **Escaped dots.** `a\.example.com` is one label below `com`, not a name in `example.com`.
- **A job that ended** is `vantage_error` in every step of `dns.dangling_cname`. The table named two reasons for it.
- **Incomplete 404 answers.** Two rows of section 6.5 claimed them. A transfer that broke off, or broken gzip, is
  `service_unreachable`; a body over the limit or in another encoding is judged by what was read.
- **Smaller gaps**: a status outside 200 to 599; errors of the vantage point while connecting to the service; which
  service is recorded if several match; a certificate that ends before it begins; two instants with different roots;
  dates that JSON cannot express, which a target could otherwise use to make the result unusable.

## Corrections after the independent reviews

- **An empty NOERROR no longer outweighs NXDOMAIN.** A resolver that empties AAAA answers made every alias that is
  dangling by NXDOMAIN `alias_target_exists`. Contradicting answers are now `resolver_failure`, and so is an empty
  answer beside a failed query. Letting NXDOMAIN decide, as recipes.md, section 1.1, does for addresses, was rejected:
  here it would give `exposed` on the word of a server that contradicts itself.
- **Two different chains are both judged**, and `otherAliases` records the second. Before, only that of the A answer
  was, so a broken alias in the AAAA answer went unnoticed. If one query for the target failed, nothing is
  `not_exposed`.
- **The request goes only to addresses behind the alias to the service**, and to none if the alias has changed.
- **`tls.certificate` is not in `recipes.All()`** until `checks` refuses observations with impossible times. (Done in phase 3B: ADR 0013.)
- `control.resolver` names the resolver that showed the deciding chain. NXDOMAIN behind an alias of the registrable
  domain no longer makes that domain "missing". `www.ck` has a registrable domain. `watched_defect_absent` at one address is the reason of
  the run. `NoSuchWebsiteConfiguration` decides nothing, for lack of a source: it is not in the provider's list of
  error codes, and `CustomErrorDocSupport.html` describes the situation without naming the code.
- `alias_within_domain` claims less, and its limit is in recipes.md, section 6.7.

## Decided at the gate of phase 5A

- **Point 5 of the decisions on `dns.dangling_cname` is confirmed**, and ARCHITECTURE.md, section 6, has the exception.
- **Point 6 is decided the other way than proposed**: `alias_target_exists` and `service_name_in_use` were `not_exposed`
  with a warning and are `inconclusive`.
- **`alias_within_domain` was narrowed** by the question in point 6. A stranger who holds a name in the middle of the
  chain can make it an alias to a missing name in the target's own domain. That gave `not_exposed`. It is
  `alias_target_exists` now, unless the target is an alias of the missing name itself.
- **Which of two chains is shown.** If both have the same outcome, the one whose service was asked goes first. The
  code did this for `not_exposed` only, so an inconclusive answer of the service could be hidden behind a chain that
  could not be looked up.

## Candidates for version 2 of `dns.dangling_cname`

Not built. In this order:

1. **A parameter that records the dangling name of the case.** An alias that now leads to a *different* name could then
   be told apart from the *same* name existing again. The first is a change that only the owner of the zone can make.
   This would make moving the alias to another working service verifiable. Creating the same resource again would stay
   inconclusive. The design has to settle where the name comes from, and what a chain that still passes through the
   recorded name gives.
2. GitHub Pages (see the table above), and a parameter for the part of the domain that the organisation has proven
   (recipes.md, section 6.7).

## Consequences

- netguard gets three functions, `ObserveTLS`, `VerifyChainAt` and `Judge`. The rule that only netguard dials stays as it is.
- `golang.org/x/net/publicsuffix` is imported by `internal/recipes`. The module was in `go.mod` as an indirect
  requirement at v0.63.0 (BSD-3-Clause) and is a direct one now. No new module is needed.
- `internal/checks` has to refuse observations with impossible times (recipes.md, section 5.3, point 3) before
  `tls.certificate` is registered for jobs. The change that brings the rule and its test adds the recipe to
  `recipes.All()`.
- Operators need resolvers that neither filter nor rewrite NXDOMAIN, nor empty AAAA answers. `.env.example` says so. The deployment guide has to say so when the
  recipe ships.
- The rows for both recipes were first written as version 2 of the finding mapping. No version had been released and no
  case existed, so versions 1 and 2 were merged into version 1 (ADR 0011, finding-mapping.md). As long as `tls.certificate` is
  not offered, its findings are `unverifiable` with the cause `recipe_not_offered`; offering it needs no new mapping version.
- ARCHITECTURE.md, section 6, names `dns.dangling_cname` as the exception to checking every resolved address.
- A case on an alias that leads to an existing name can stay `new`, or return from `verifying` to `confirmed`, until the
  alias is removed. The interface has to say what to do (recipes.md, section 7). For a case that stays `new` there is
  now a way out: once automatic reproduction has ended without a result, an approver or admin may attest the closure
  (ADR 0011, "Decided at the gate"). A confirmed case can be ended by a risk acceptance as before.

## Sources

Opened on 2026-12-24: the provider pages listed in recipes.md, section 6.4; for the services left out,
`docs.github.com` (source `github/docs`), `devcenter.heroku.com/articles/custom-domains`, `…/error-pages` and
`…/app-archiving`, and `learn.microsoft.com/azure/traffic-manager/traffic-manager-faqs`; RFC 6604, 8020 and 8446;
Go 1.27.5 `crypto/x509` and `crypto/tls`; the nuclei, nuclei-templates and tlsx sources at the versions named in
finding-mapping.md. `EdOverflow/can-i-take-over-xyz` (CC BY 4.0, commit `f16132c2e09b`) was read for candidates
only. The signs of S3, Elastic Beanstalk, App Service and GitHub Pages were also observed with a made-up name:
ordinary web requests to the public endpoints and DNS queries. Nothing was created or claimed.
