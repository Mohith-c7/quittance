# ADR 0001 — Product idea: evidence-first exposure closure ("Quittance")

- Status: Accepted (wording of the evidence claims tightened by ADR 0002)
- Date: 2026-12-24
- Deciders: CTO, Product Manager (autonomous engineering organisation, per `docs/MASTER_GUIDELINES.md`)
- Evidence base: every market claim below traces to a file in `docs/research/`. Where the research itself
  marks a figure as vendor-commissioned, secondary, or unverified, that caveat is repeated here.

## Context

The owner asked for a product with "the best of ShadowMap" (later: and CloudSEK), built on open source,
around an idea that is (1) genuinely needed by enterprises, (2) novel, and (3) solved in a smart way.

What the research established:

- **Discovery is a commodity and the category is being absorbed.** Forrester retired its attack-surface
  Wave and merged it into "Proactive Security Platforms"; the Gartner exposure-assessment Leaders are
  Tenable, Qualys and Rapid7 (per vendor announcements; the paywalled reports were not read). Seedless
  discovery, inventory, risk scoring, dark-web and leak monitoring, brand takedown, ratings and even
  shadow-AI/MCP discovery are bundled by most vendors. (`commercial_competitor_landscape.md`)
- **ShadowMap and CloudSEK overlap almost module for module and both stop at a finding or ticket.**
  ShadowMap: outside-in only, read-only API, no remediation, no on-prem; it
  does re-check on demand (corrected, see "Correction" below). CloudSEK's own AI
  Agents page says "No auto-remediation. No auto-closure."; its "validated attack path" claim publishes
  no method or accuracy metric; reviewers complain of alert volume, false positives (especially
  credential alerts) and missing remediation steps. (`shadowmap_product_teardown.md`,
  `cloudsek_product_teardown.md`, `candidate_f_verified_closure.md`)
- **Detection is not what is failing; closure is.**
  - Only 26% of CISA KEV vulnerabilities were fully remediated (38% the year before); median time to
    remediate rose from 32 to 43 days (Verizon DBIR 2026, via secondary coverage).
  - 79% had an incident from a vulnerability already in their inventory; 82% cannot fix a finding inside
    the team that found it; 50% can close a vulnerability without a verified rescan (Vicarius-commissioned
    survey, n=300, July 2026).
  - 51% assign an owner at discovery; 55% track remediation in spreadsheets (Axonius/Ponemon, n=662).
  - 64% of valid secrets leaked in 2022 were still unrevoked in 2026 (GitGuardian, March 2026).
  - 97% report difficulty determining whether exposures are exploitable; analysts spend about 17 hours a
    week on findings that prove low priority or not exploitable (Filigran / Vanson Bourne, 2026).
  - Leaked-credential feeds are mostly noise: 99.5% false positives against live passwords (Push Security).
  (`buyer_pain_and_regulation.md`, `candidate_f_verified_closure.md`)
- **Trust and auditability gate automation.** 52% of CISOs name trust as the top barrier to automated
  remediation and 52% say auditability would raise confidence (Kai, n=500). Every shipped product gates
  actions (off by default, non-production first, dry-run). The Cloud Security Alliance warns that "rescan
  clean" is not "fixed". (`candidate_f_verified_closure.md`)
- **Proof of remediation is demanded in specific regimes.** PCI DSS 11.3.2 requires rescans to confirm
  resolution; CISA BOD 26-04 (June 2026) sets 3/14/60-day tiers with "publicly exposed" as a scoring
  variable and automated remediation-status reporting; a CDSL circular under SEBI CSCRF requires closure
  reports for VAPT findings. FedRAMP 20x wants reproducible, machine-readable evidence; insurers are
  moving off self-attestation. Primary texts were mostly not read by the researchers — treat specifics as
  indicative. (`candidate_f_verified_closure.md`, `candidate_a_verifiable_exposure_evidence.md`)

## Candidates evaluated

Six candidates each received an adversarial prior-art and demand check ("try hard to find this exists").

| # | Candidate | Novelty | Demand | Outcome |
|---|---|---|---|---|
| A | Proof-carrying exposure: signed, replayable evidence objects for external exposure | Whole idea not found; no in-toto predicate for exposure; IETF SCITT became RFC 9943 only in June 2026 | Strong for continuous, reproducible evidence; none found for cryptographic proof as such; nearest product (Attestable) retired Nov 2026, reason unknown | Adopted as the record format, not the headline |
| B | Attacker-attention decoys | Not novel (CounterCraft, Tracebit, MokN, Zscaler) | Core assumption (one customer's decoy hits predict attacks on its real assets) has no published validation | Rejected |
| C | Asset-level vendor blast radius | Mostly not novel (ThingsRecon, Black Kite, Bitsight) | Real third-party incidents ran through credentials and tokens, not outside-in-visible assets | Rejected |
| D | Breach replay: real breaches as machine-checkable chains | Narrow gap; "fix that breaks the most chains" already sold by CloudSEK Nexus AI and Zafran | Regulators ask incident-specific questions on short deadlines; board demand unquantified | Deferred; possible later prioritisation layer |
| E | Counter-agent perimeter: measure and raise cost for AI attack agents | Not novel; Tracebit, Aikido Sidequest, Escape Clewless shipped within weeks of the check | Threat acknowledged by FBI/CISA/Google/Microsoft, but defensive prompt injection is decaying and deception has no budget line | Rejected |
| F | Verified closure for external exposure | Concept shipped in pieces (Xpanse Active Response, CyCognito retest, SpyCloud, IONIX, watchTowr) | Strongest of all candidates (see Context) | Adopted as the product |

**Honest statement on novelty:** no candidate was novel from end to end. This is a mature, crowded market
and pieces of every idea exist. The decision therefore rests on the combination of the strongest demand
evidence with a core that two independent checks (A and F) both failed to find in any product, standard or
open-source project.

## Decision

Build **Quittance**: an evidence-first exposure closure platform.

It does not compete on discovery. It sits on top of whatever produces exposure findings (ShadowMap,
CloudSEK, open-source scanners such as nuclei, AI pentest agents, its own native checks) and owns the part
all of them stop short of:

1. **Prove the asset is the organisation's.** Domain-control validation by DNS TXT challenge, recorded
   as evidence. Active checks run only against assets with a valid ownership proof.
2. **Reproduce the finding.** Every finding is a *claim* until a fixed-method, versioned check recipe
   reproduces it from independent vantage points (quorum). Verdicts are three-valued: reproduced, not
   reproduced, or not verifiable by recipe. A claim without reproducible proof is never shown as verified.
3. **Resolve an accountable owner**, with an explicit unowned queue rather than silent drops.
4. **Gate every action behind policy and approval.** Propose → approve → execute; dry-run by default;
   every action recorded.
5. **Verify closure from outside and keep watching.** Closure requires consecutive clean verifications
   from a quorum of vantage points using the same recipe that reproduced the exposure; regression reopens
   the case.
6. **Record the whole lifecycle as signed evidence in an open format** — in-toto statements in DSSE
   envelopes, Ed25519-signed, on an append-only hash-chained ledger, exportable as an evidence pack that
   can be verified offline, with an open-source verifier, by anyone who holds the organisation's key
   fingerprint from a trusted channel. Each observation records the recipe, version, parameters and
   target, so an authorised party can run the same check again and compare; a past observation is
   attested, not re-creatable.

### What is new (the claims we are entitled to make)

Verified as not found by the prior-art checks, with the searches recorded in the research notes:

- A signed, portable closure record in an open schema. No vendor claims signing or an open schema; the
  in-toto predicate directory has none for network/external exposure, attack surface, pentest or DAST.
- One closure loop that spans external exposure classes. Each class has a specialist today.
- Proof-gating as a product rule: findings from any source, including AI agents, are admitted as verified
  only with reproducible proof. (XBOW-style exploit validators exist; an open evidence format across
  attribution, reproduction, ownership, action and fix does not.)

Not claimed as new: owner resolution, automated remediation, retesting, or "verified closure" as a phrase
(CyCognito uses it in marketing — avoid it in ours).

### The open-source contribution

- The **Exposure Closure Record** specification: a set of in-toto predicate types, the ledger and pack
  format, the verifier algorithm, and the published outcome table of each check recipe.
- A standalone **offline verifier** (CLI) under a permissive licence.
- The platform core, self-hostable, built only on permissively licensed components. ShadowMap has no
  on-prem option; data residency matters to the regulated buyers the research identified.

## Why this is the smart way to solve it

- **Verification is deterministic even when generation is not.** AI agents and scanners produce cheap,
  noisy claims (0.47% of scanner-detected risks verified exploitable in Hadrian's 2026 dataset; rising
  hallucinated reports per HackerOne). Admitting only reproducible claims attacks false positives at the
  root instead of scoring them.
- **External exposure is the one security domain an independent party can re-observe**, so its evidence
  can be made verifiable without trusting the reporter. Multi-vantage corroboration has a deployed
  precedent in certificate-authority domain validation (CA/Browser Forum MPIC).
- **Auditability is the stated unlock for automation**, so the audit trail is built as the product's
  spine rather than bolted on.

## Consequences and risks (from the research, not softened)

1. **Feature risk.** Xpanse, CyCognito, watchTowr and funded remediation-operations vendors (Zafran
   raised $130M) already own parts; adding a signature is easy for them. Defensibility lies in the open
   schema, the verifier ecosystem, breadth across classes, and self-hosting — all slow to build.
2. **Signatures prove who said it, not that the scanner was right.** Mitigation: quorum of independent
   vantage points, re-runnable recipes, and three-valued verdicts.
3. **Liability inversion.** A signed "proof" is a factual claim; a misattributed asset becomes a signed
   false statement. Mitigation: no active checks and no verified status without ownership proof.
4. **Write-path connectors are an integration burden.** Xpanse has four fix methods after years.
   Mitigation: start with approval-gated, generic, reversible actions (webhook/ticket, DNS record removal,
   manual fix with independent verification); never gate product value on connector count.
5. **Enterprises mostly accept "propose and approve" at launch.** Design for that as the default.
6. **Demand for cryptographic verifiability specifically is unproven** and the nearest product was
   retired. Mitigation: sell closure and audit-ready evidence; keep cryptography as plumbing.
7. **A public log of findings would be an attacker roadmap.** Mitigation: the ledger is private to the
   organisation; only selected records are exported.
8. **Remediation agents are prompt-injection targets** (CSA). Mitigation: v1 actions are deterministic
   and approval-gated; any future AI investigator may propose but never execute.

## Scope boundaries for v1

In: organisations, users, roles; asset scope with ownership proof; check engine with fixed-method recipes
(DNS, TCP, HTTP, TLS); vantage agents with quorum; finding ingestion (nuclei JSONL and a generic API);
exposure-case lifecycle; owner rules and unowned queue; SLA policy; approval-gated actions; verification
and regression watch; signed ledger; evidence-pack export; offline verifier; web UI; API.

Out (documented as not built, never faked): dark-web/stealer-log data, takedown execution, vendor ratings,
internet-wide scanning, LLM-driven investigation (no API credentials available in the build environment),
SSO/SAML, and any claim of regulator acceptance of the record format.

## Name

"Quittance" is a working name (an archaic term for a document certifying that an obligation has been
discharged). No trademark or domain search has been done.

## Correction (2026-12-24)

This record first said that ShadowMap has no retest. That was wrong. Its public documentation
(https://docs.shadowmap.com/modules/threats/alerts, read on 2026-12-24) describes a re-check on demand after a fix, for
one alert, up to 100 alerts, or the open alerts of a CVE. An alert closes only on proof, a target that cannot be
reached never counts as fixed, and an exposure that a later scan finds again reopens the alert.

What that page does not state: more than one checking location, several consecutive clean checks, a minimum time over
which the target has to stay clean, or a record that somebody else can verify. One clean result closes the alert.

The decision stands, with a narrower claim. Retesting was never claimed as new (see "What is new"), and closing on
proof is not a difference from ShadowMap either. The difference is how strong the proof is: agreement between vantage
points, repeated over time, recorded as signed evidence that can be checked offline. Product texts must not say
or imply that ShadowMap does not re-check.
