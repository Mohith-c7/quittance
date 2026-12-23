# Candidate B — "Attacker-attention exposure management": prior art, demand evidence, open-source building blocks (state of the world: 23 December 2026)

Researcher note on method and confidence. All claims are dated where the source gave a date. Most vendor facts come from vendor pages or search-result summaries of them and are marked "vendor claim". Where I only saw a search snippet and did not open the page, I say so. Repository licence and activity data were pulled from the GitHub API and raw LICENSE files on 23 December 2026. "Not found" conclusions list the exact queries run.

**Bottom line for the report writer (adversarial verdict).** Every individual ingredient of the idea is already shipped by someone. The *positioning* ("ASM shows what you expose; deception shows what attackers actually target; prioritise on that") is already used verbatim by CounterCraft. What I did **not** find is a product that (a) auto-generates the decoy fabric from an EASM inventory, (b) outputs quantitative per-asset likelihood and organisation-specific time-to-first-probe / time-to-exploit numbers, and (c) attributes which leak sources attackers harvest for that organisation. So the idea is "novel as an integration and as a measurement product", not novel as a concept. The strongest scientific risk is that internet-facing decoy telemetry is dominated by untargeted background scanning, and I found no published evaluation showing customer-specific decoy hits predict attacks on that customer's real assets.

---

## 1. Which vendors already offer external/internet-facing deception tied to an organisation's own attack surface? Does any EASM/CTEM vendor use customer-specific decoy telemetry as a prioritisation input?

### Takeaway
Yes, in part, from at least eight vendors. CounterCraft is the closest on concept (decoys mirroring the customer's internet-facing systems, explicitly pitched as complementing ASM and prioritising remediation on real attacker behaviour); Tracebit Perimeter Sensors, MokN Baits and Zscaler perimeter decoys are the closest on mechanism (decoy services on the customer's own subdomain with valid certificates, plus seeded canary credentials); GreyNoise sells customer-deployed sensors with personas mimicking the customer's software. I found no vendor that publishes a per-asset likelihood or an organisation-specific time-to-probe metric derived from decoys, and no mainstream EASM vendor (CyCognito, Hadrian, Censys, Xpanse) that claims customer-specific decoy telemetry as a ranking input.

### Cited Findings

**CounterCraft (closest conceptual prior art)**
- CounterCraft's pre-breach / external attack surface page states: "By deploying decoys that mirror internet-facing systems, CounterCraft reveals which entry points attackers probe" and "Decoy systems that mirror real external assets generate high-confidence alerts when touched"; its FAQ says teams can "prioritize remediation based on real attacker behavior". The page gives no mechanism, no metrics, and no date (an image filename timestamp suggests about August 2024 — inference from filename only). It does not mention certificate transparency, decoy subdomains, breadcrumbs or leaked credentials. Vendor claim. — [CounterCraft pre-breach use case](https://www.countercraftsec.com/uc-pre-breach.html)
- CounterCraft material surfaced in search says "Attack surface management identifies what you expose to the internet. Deception shows which assets attackers actively target and how they attempt access", and that its "The Edge" offering deploys campaigns "tailored to your specific organization" with campaign types including "External Attack Surface Monitoring", ransomware, VPN attacks and spear phishing (search-snippet level; pages not opened individually). Vendor claim. — [CounterCraft The Edge listing](https://www.itsa365.de/en/exhibitors/countercraft-2419097/countercraft-the-edge-2241798); [CounterCraft site](https://countercraftsec.com/)

**Tracebit — Perimeter Sensors (closest mechanism prior art for decoy subdomains + seeded credentials)**
- Published 2 July 2026, status "currently in Preview". A sensor is "a believable canary service such as a corporate VPN portal, private NPM registry or API endpoint"; Tracebit "hosts it, but it sits on your subdomain" (example given: prodvpn.chicago.acme.com) and "serves a valid TLS certificate". Paired canary credentials (logins, session cookies, API tokens) are pushed to employee devices and repositories and carry the sensor address, so an infostealer that takes the credential also takes the destination. Alerts include source IP, JA4 fingerprint, user agent, request path, timestamp. The page does not mention attack-surface inventory, asset discovery or prioritisation. Vendor claim. — [Tracebit: Introducing Perimeter Sensors](https://tracebit.com/blog/introducing-perimeter-sensors)
- Tracebit raised a $20M Series A led by FirstMark (article dated 17 March 2026), total about $25M; announced "Perimeter Canaries" (later named Perimeter Sensors), Canary Artifacts and Google Cloud support alongside. — [The Next Web](https://thenextweb.com/news/tracebit-20m-series-a-cloud-deception-security); [SecurityWeek](https://www.securityweek.com/tracebit-raises-20m-for-cloud-native-deception-technology/amp/)

**MokN — Baits ("phish-back")**
- Baits are decoy login portals (SSL VPN, webmail, custom) placed on the organisation's external perimeter "with valid certificates and domains"; when an attacker tries a stolen password MokN validates it and alerts only if the credential is real. SaaS, first Bait live in about three minutes (vendor claim). A secondary profile reports "over 300 compromised credentials found that were not known from the dark web" (vendor claim, unverified). — [TrustRadius: MokN Baits](https://www.trustradius.com/products/mokn-baits); [NHIMG profile](https://nhimg.org/understanding-mokn-inc)
- MokN raised a $15M Series A led by GV with Datadog, Moonfire, OVNI Capital (coverage late May / early June 2026); total $18M; decoys "faithfully mirror a company's real environment". — [SecurityWeek](https://www.securityweek.com/mokn-raises-15-million-for-phish-back-platform/amp/); [GV](https://gv.com/news/mokn-active-identity-recovery-for-global-enterprises); [FinTech Global, 29 May 2026](https://fintech.global/2026/05/29/gv-backs-mokns-15m-bid-to-flip-the-script-on-phishing/)

**Zscaler Deception — perimeter / "threat intelligence" decoys**
- Zscaler states "Perimeter threat intelligence decoys detect pre-attack reconnaissance activity against internet-facing architecture"; decoys imitate VPNs, firewalls, email servers and vulnerable applications; one document says the decoys "aren't even hosted in your environment" and require only a DNS A record pointing to the decoy hostname. Vendor claim. — [Zscaler Deception product page](https://www.zscaler.com/products-and-solutions/deception-technology); [Zscaler Deception in Action ebook](https://www.zscaler.com/de/resources/ebooks/zscaler-deception-in-action.pdf)
- Zscaler case material describes an alert for credential stuffing on an internet-facing Citrix decoy with "200+ compromised domain credentials" submitted (anecdotal vendor case study). — [Zscaler Deception in Action ebook](https://www.zscaler.com/de/resources/ebooks/zscaler-deception-in-action.pdf)
- Zscaler reports its internet-facing decoys logged about 152,000 exploit requests from about 9,000 unique IPs over five days, starting within hours of disclosure of the "NemesIIS" vulnerability, and frames this as helping teams "prioritize investigation" (vendor blog; date not captured). — [Zscaler blog: NemesIIS](https://www.zscaler.com/blogs/product-insights/how-deception-helps-defenders-respond-nemesiis-emergencies)

**GreyNoise — customer-deployed sensors, personas, "Targeted Threat Detection"**
- GreyNoise's Plasma product "allows customers to deploy their own GreyNoise sensors inside their perimeters, DMZs, or internal networks"; customers choose a "persona" per sensor (for example an Exchange server); sensors are lightweight and tunnel traffic to GreyNoise via WireGuard. — [Risky Business catalog: GreyNoise](https://www.risky.biz/catalog/greynoise/)
- Self-Hosted Sensor supplemental terms (April 2025 version per search summary) say sensors "may include utilization of honeypot 'profiles' designed to mimic certain of Customer's software systems in a limited capacity", and place vendor-rights and legal-compliance responsibility on the customer. — [GreyNoise Supplemental Terms for Self-Hosted Sensors](https://www.greynoise.io/supplementalterms)
- "Targeted Threat Detection" supplemental terms (last modified 22 June 2026): self-hosted sensor data "shall not be incorporated into GreyNoise's global intelligence dataset or otherwise made available to third parties"; sensor IPs remain Customer Data but GreyNoise takes a perpetual licence to them. The page does not define "targeted" or describe features. — [GreyNoise TTD terms](https://www.greynoise.io/ttd-terms)
- GreyNoise's Edge Intelligence plan offers Custom Personas built on request (search-snippet level; the plan URL returned HTTP 404 when fetched on 23 Dec 2026). — [GreyNoise Edge Intelligence](https://www.greynoise.io/plans/edge-intelligence)
- GreyNoise Project Swarm (2025–2026) invites partners to host sensors and says it helps study "the behavioral patterns that distinguish targeted reconnaissance from opportunistic noise". — [GreyNoise Project Swarm press release](https://www.greynoise.io/press/greynoise-launches-project-swarm-a-call-for-collective-defense-of-the-network-edge)

**Other deception vendors with an external angle**
- Lupovis Snare: "By placing deception assets outside your network, you are able to turn the tables on adversaries"; Prowl is an IP-reputation feed built from its sensors; Snare and Prowl are built on correlation across sensors and deceptive assets. Vendor claim; no independent detail on scoping decoys to a specific attack surface. — [Lupovis](https://www.lupovis.io/?p=2410); [TrustRadius: Lupovis Snare](https://www.trustradius.com/products/lupovis-snare)
- Fortinet FortiDeceptor-as-a-Service: decoys run in Fortinet's private cloud, "leverage only unused IP addresses" in the organisation's address space, and it "enables on-demand creation of deception decoys based on newly discovered vulnerabilities or suspicious activity". Vendor claim. — [Fortinet FortiDeceptor](https://www.fortinet.com/products/fortideceptor)
- Armorer Decoy (Armorer Labs; launched via Y Combinator coverage 18 December 2026): "dynamic decoys that mimic a customer's own systems so any touch triggers an alert with attacker metadata"; "One DNS record to start"; decoys run on Armorer's infrastructure; no pricing, customers or detection rates published; single secondary source. — [Freshweights launch listing](https://freshweights.com/launch/armorer-decoy-honeypot-decoys-that-trap-and-detect-ai-attackers/)
- PollySec AB (Sweden, © 2026): one product combining an External sensor that "starts from your domain: subdomains, open services, certificates, websites and email security" with a Local sensor that "listens and sets out decoys" on the internal network; the page does not say decoy data is used to prioritise real exposures. — [PollySec](https://pollysec.com/)
- Defused: third-party directories describe it as a SaaS deception platform (maker listed as "aves Netsec") for deploying decoys in on-premise and cloud networks, with "exploit detection against emerging & unpatched vulnerabilities". — [SourceForge comparison](https://sourceforge.net/software/compare/Defused-vs-ELLIO); [Slashdot comparison](https://slashdot.org/software/comparison/Defused-vs-Lupovis/)
- DeceptIQ: honeytoken platform with a free "Starter" tier (starter.deceptiq.com) and an enterprise product marketed as "Enterprise-Scale Deception. Remarkably Quiet." — [Korben](https://korben.info/en/deceptiq-starter-hacker-traps-detect-breach.html); [G2](https://www.g2.com/products/deceptiq-enterprise-scale-deception-remarkably-quiet/pricing)
- Trapster: open-source Community edition is a low-interaction honeypot "for internal networks"; Enterprise adds dashboard, SIEM integrations, breadcrumbs and honeytokens. — [Help Net Security, 16 Dec 2024](https://www.helpnetsecurity.com/2024/12/16/trapster-community-open-source-honeypot/); [Trapster docs](https://docs.trapster.cloud/community/)
- Acalvio positions deception as early-stage detection where "any interaction with a honeypot or honeytoken represents confirmed malicious intent" (internal/identity focus on the page surfaced). — [Acalvio](https://www.acalvio.com/preemptive-security/deception-active-defense/)

**EASM / exposure vendors using honeypot telemetry (global, not customer-specific)**
- watchTowr "Attacker Eye" is described by watchTowr as a proprietary global honeypot network of sensors imitating enterprise edge devices, the telemetry core of "watchTowr Intel"; watchTowr says a CrushFTP sensor captured live exploitation of CVE-2025-54309 within hours in August 2025 and the team rebuilt the exploit from attacker requests. Vendor claim. — [watchTowr: Introducing watchTowr Intel](https://watchtowr.com/resources/introducing-watchtowr-intel/)
- Coalition describes its honeypots as machines that "mimic real companies"; its ESS usage score uses honeypot data (secondary source); Coalition reported honeypot activity spiked 1,000% 16 days before Progress issued its MOVEit advisory. — [Business Wire, 21 Feb 2024](https://www.businesswire.com/news/home/20240221205716/en); [TechTarget](https://www.techtarget.com/news/Coalition-Vulnerability-scoring-systems-falling-short/837359/)
- CyCognito's blog describes attacker-centric EASM that validates real-world risk; no mention of honeypots in the material surfaced. — [CyCognito blog](https://www.cycognito.com/blog/tag/risk-aware-prioritization)
- A USPTO patent ("Consolidated domain management with DNS-anchored authority", US 12683966) surfaced describing honeypots that appear as legitimate assets to reconnaissance tools while flagged internally as deception objects — a patent filing, not a product; not read in full. — [USPTO PDF](https://image-ppubs.uspto.gov/dirsearch-public/print/downloadPdf/12683966)

### Inferences
- The concept is occupied; the integration is not. The three sub-capabilities with the strongest existing coverage are: decoy services on customer subdomains with valid certs (Tracebit, MokN, Zscaler, Armorer), canary credentials deliberately exposed to infostealers (Tracebit), and customer-specific sensors mimicking the customer's stack (GreyNoise, CounterCraft, FortiDeceptor). Any pitch that says "nobody puts decoys in your external footprint" is false as of 2026.
- What remains unclaimed in what I read: (1) automatic derivation of the decoy set from a discovered asset inventory ("mirror each real exposed service class in the same region/IP range/naming pattern"), (2) quantitative outputs — per-asset likelihood, organisation-specific time-to-first-probe and time-to-exploit-attempt, (3) leak-source attribution ("which leak sources do attackers harvest for *you*"), (4) decoy telemetry as an explicit ranking input inside an EASM/CTEM finding list.
- Because any decoy on a customer subdomain with a publicly trusted certificate is necessarily logged in certificate transparency, Tracebit/MokN/Zscaler-style decoys already implicitly "announce via CT" even though none markets it that way.
- Well-funded 2026 entrants (Tracebit ~$25M, MokN $18M, plus YC-backed Armorer in December 2026) show the adjacent space is heating up; a fast follower could add an inventory-fusion layer.
- Patent risk is non-zero: at least one issued patent touches "honeypots that look like legitimate assets to recon tools". A freedom-to-operate check is warranted before building.

### Gaps
- **Not found: an EASM/CTEM vendor using customer-specific decoy telemetry as a prioritisation input.** Searches run: "external attack surface management deception decoys prioritization customer-specific honeypot telemetry"; "EASM vendor honeypot network prioritization CyCognito Hadrian Censys Xpanse "honeypot" threat exposure "attacker interest""; "honeypot decoy subdomain mirrors organization attack surface "threat intelligence" "specific to your organization" startup 2026 "adversary attention" OR "attacker attention" OR "attacker interest" exposure prioritization". Nearest existing things: CounterCraft (claims it, no mechanism shown), watchTowr Attacker Eye and Coalition (global honeypots feeding exposure prioritisation), PollySec (EASM + decoys in one product, not fused).
- Hadrian, Palo Alto Xpanse, Censys and Shodan honeypot features: nothing surfaced; vendor docs were not individually opened, so absence is weak evidence.
- SentinelOne Singularity Hologram and Proofpoint/Illusive were not researched individually (no results surfaced); they are historically internal/identity deception — unverified here.
- Thinkst Canary: I could not confirm Thinkst's stance on internet-facing Canaries (searches: "Thinkst Canary outside bird internet-facing Canarytokens credentials leaked GitHub AWS key time to compromise"; "Thinkst Canary "outside bird" internet-facing canary noise recommendation blog"). Unverified recollection only: Thinkst offers an "outside bird" mode for internet-exposed Canaries that suppresses most alerting — needs checking in Thinkst docs.
- Defused: its internet-facing decoy/exploit-intelligence angle and founder could not be confirmed from primary sources (searches: "Defused deception internet-facing decoys attack surface early warning"; "Defused cyber deception platform decoys "Defused" honeypot Fortinet Ivanti exploitation early warning"; "defusedcyber.com Defused decoys deception SaaS internet-facing honeypots Simo Kohonen").
- GreyNoise Targeted Threat Detection: no launch announcement, feature list or pricing found; only its terms page.
- CounterCraft: no dated launch for the external-attack-surface campaign, no customer evidence.

---

## 2. What academic work exists on CT honeypots, decoy subdomains, time-to-first-scan, credential canaries in paste/stealer ecosystems, and LLM-driven honeypots? How quickly and by whom are new assets probed?

### Takeaway
The measurement literature is mature: CT-logged hostnames are queried within seconds to minutes, leaked cloud keys on code platforms are tested within seconds to minutes, and exposed services are compromised within hours — almost entirely by automated, untargeted actors. This makes "time-to-first-probe" easy to measure but also suggests it will be nearly identical for every organisation unless the product isolates the non-background component.

### Cited Findings

**Certificate-transparency honeypots / decoy subdomains**
- Scheitle et al., "The Rise of Certificate Transparency and Its Implications on the Internet Ecosystem" (IMC 2018): CT honeypot with 11 subdomains over 18 days; first DNS queries arrived 73 seconds to about 3 minutes after logging; most networks queried within 12 minutes (DigitalOcean about 2 hours). — [arXiv 1809.08325](https://arxiv.org/html/1809.08325)
- Kondracki et al., CTPOT (USENIX Security 2022): on average the first requests occurred 5.9 minutes after a certificate was registered. — [USENIX Security 2022 PDF](https://www.usenix.org/system/files/sec22-kondracki.pdf)
- "Certifiably Vulnerable: Using Certificate Transparency Logs for Target Reconnaissance" (EuroS&P workshop 2023, UCSB / MPI): web honeypots over 200 days; first DNS query 73–197 s; first HTTPS request ranged 3,540 s to 1,641,600 s (about 1 hour to 19 days). — [UCSB PDF](https://sites.cs.ucsb.edu/~chris/research/doc/eurosnp23_certvuln.pdf)
- "Public by Design, Exposed by Default: Web Application Reconnaissance via CT Logs" (ACM, 2026): scanning of newly logged domains begins within minutes of certificate publication (search-snippet level; ACM page returned HTTP 403). — [ACM DL](https://dl.acm.org/doi/full/10.1145/3846375.3849094)
- "Seconds Against a Day" (Zenodo preprint, 2026, six-arm honeypot): first request reached a CT-logged host 1.2–4.4 s after the log timestamp, whereas an unlogged host was first reached after 23.9 hours by one client. Low-confidence source: non-peer-reviewed, and the author states an LLM wrote much of the code and manuscript. — [Listing](https://globalresearchspace.com/space?star=W7226028654)

**Time-to-first-probe / compromise for newly exposed services**
- Palo Alto Unit 42 (July–August 2021): 320 honeypots (RDP, SSH, SMB, Postgres) across NA/APAC/EU; 80% compromised within 24 hours, all within a week; mean time-to-first-compromise in minutes: SSH 184, Postgres 511, RDP 667, Samba 2,485; one actor compromised 96% of 80 Postgres honeypots in 30 seconds; blocking over 700,000 scanner IPs on a 48-honeypot subgroup made no significant difference to attack counts. — [Unit 42](https://unit42.paloaltonetworks.com/exposed-services-public-clouds/)
- Izhikevich et al., "Cloud Watching: Understanding Attacks Against Cloud-Hosted Services" (IMC 2023): honeypots across 5 cloud providers in 23 countries plus 2 education networks and a telescope; scanners targeting cloud compute are selective, avoid networks with no legitimate services, discriminate between geographic regions, and mine internet-service search engines to find exploitable services; attackers sometimes ignore IANA port assignments so at least 15% of traffic on select ports is misclassified. Search summary adds that only 13% of IPs hitting port 22 on cloud honeypots also hit the telescope. — [arXiv 2309.13471](https://arxiv.org/abs/2309.13471)
- "A Multi-Cloud View of Internet Background Radiation" (arXiv 2609.21790, 2026): separates scanners targeting specific cloud prefixes from random sweeps using per-telescope volume thresholds, and identifies scanners that exclusively targeted cloud prefixes with deep vertical enumeration while bypassing classical telescopes (search-snippet level). — [arXiv 2609.21790](https://arxiv.org/html/2609.21790)

**Credential canaries / honeytokens in public code, paste sites, stealer channels**
- Onaolapo, Mariconti, Stringhini, "What Happens After You Are Pwnd" (IMC 2016): 100 honey Gmail accounts leaked via paste sites, underground forums and infostealer-infected VMs, monitored seven months; most paste-site-leaked accounts were accessed within a few days; malware-channel accesses were only "Curious" and "Gold Digger" types while spammer/hijacker behaviour followed paste and forum leaks. — [IMC 2016 PDF](http://www0.cs.ucl.ac.uk/staff/J.Onaolapo/papers/imc16gmail.pdf)
- Wardle, "How long does it take to get owned?" (Royal Holloway): credentials for eleven fake identities published on paste sites; five unauthorised accesses in six weeks. — [RHUL technical report](https://www.royalholloway.ac.uk/media/9088/techreport-davidwardle.pdf)
- "Honey Sheets: What Happens to Leaked Google Spreadsheets?" — honey documents leaked via paste site and observed for 72 days. — [arXiv 1607.00801](https://arxiv.org/pdf/1607.00801)
- Cybenari canarytoken study (via ThreatDown): leaked access tokens first used after — GitHub 127 seconds; npm under 60 seconds; PyPI 119 seconds; Pastebin 50 minutes; own web server 47 hours; DockerHub 6.9 days. Secondary write-up. — [ThreatDown: Gone in 60 seconds](https://www.threatdown.com/blog/you-have-one-minute-to-save-your-leaked-aws-credentials/)
- Clutch Security test (via Help Net Security): AWS keys leaked on GitHub and DockerHub exploited within minutes; PyPI, Pastebin and Postman Community within several hours. — [Help Net Security](https://www.helpnetsecurity.com/?p=318321)
- Stony Brook (Tsouvalas, Nikiforakis; reported 24 November 2026): 300 honeypot container images across eight public registries over four months, with working AWS, OpenAI and Anthropic keys; fastest AWS key test 7.86 seconds after publication; nearly every bot began with GetCallerIdentity; about half of scanning IPs stopped after validation and about 6% went on to sustained resource use; OpenAI keys sat unused for weeks then were drained in under 24 hours; researchers suggest validated keys were resold. — [Malwarebytes](https://www.malwarebytes.com/blog/ai/2026/11/a-bot-tested-an-aws-key-within-8-seconds-of-exposure)
- SANS ISC guest diary (March 2024) on leaking AWS API keys. — [SANS ISC diary 30730](https://isc.sans.edu/diary/What+happens+when+you+accidentally+leak+your+AWS+API+keys+Guest+Diary/30730/)
- Unit 42: in a public-GitHub test AWS attached the AWSCompromisedKeyQuarantineV3 policy within 10 seconds of access-key exposure. — [Unit 42](https://unit42.paloaltonetworks.com/detecting-exposed-aws-iam-credentials/?lg=en&pdf=print)

**LLM-driven adaptive honeypots**
- "SoK: Honeypots & LLMs, More Than the Sum of Their Parts?" (arXiv 2510.25939, Oct 2025): taxonomy of detection vectors and canonical architecture; argues fundamental limitations will give these systems away to a reasonably intelligent adversary. — [arXiv 2510.25939](https://arxiv.org/html/2510.25939)
- Honeyval (arXiv 2605.29963, May 2026): evaluation framework for LLM HTTP honeypots against an agentic attacker; LLM honeypots "keep attackers engaged for significantly longer" than rule-based API mocks. — [arXiv 2605.29963](https://arxiv.org/html/2605.29963)
- LLM Linux-shell honeypot human study (arXiv 2510.06975, Oct 2025): 89 participants; about 30% believed they were on a real system when assigned an LLM honeypot. — [arXiv 2510.06975](https://arxiv.org/pdf/2510.06975v1)
- Benchmark of eleven LLM back-ends on one hardened SSH honeypot scaffold, focusing on system-prompt leakage (MDPI AI 2026, 7, 287). — [MDPI](https://mdpi-res.com/d_attachment/ai/ai-07-00287/article_deploy/ai-07-00287.pdf)
- HoneyGPT (arXiv 2406.01882, 2024): frames a "trilemma" in terminal honeypots (emulated = high cost/low fidelity; real-system = poor adaptability and overhead). — [arXiv 2406.01882](https://arxiv.org/pdf/2406.01882)
- Tracebit research (December 2026, vendor): in its tests of AI attack agents "no run completed an attack path without triggering at least one canary detection". — [Tracebit](https://tracebit.com/blog)

### Inferences
- CT-announced decoys will be probed within seconds to minutes by generic CT-watching bots regardless of who owns the domain. Raw "time-to-first-probe" on a CT-announced decoy therefore measures the internet, not the organisation. The organisation-specific signal has to come from second-order features: probes that reference non-CT-discoverable names, credential use against the right decoy, follow-on behaviour after validation, or differences against a matched control decoy on a neutral domain.
- The 2026 Zenodo result (logged host: seconds; unlogged host: about a day) — if it holds up — suggests a natural experiment design: pairs of logged and unlogged decoys measure how much of a customer's exposure is CT-driven.
- Leak-source harvesting speed is already well characterised globally (GitHub/npm/PyPI/Docker registries: seconds to minutes; paste sites: minutes to days). The product's incremental value would be organisation-specific attribution, which none of these studies provides.
- The Stony Brook resale observation implies a long, variable lag between "leak harvested" and "leak used", complicating time-to-exploit metrics.

### Gaps
- No 2024–2026 peer-reviewed study found that seeds honey credentials into *stealer-log markets/Telegram channels* specifically and measures uptake (query: "honey credentials stealer logs paste sites study how quickly leaked credentials accessed honeytoken measurement" returned 2016–2018 work). The 2016 IMC study used infostealer-infected VMs, which is the nearest thing.
- No head-to-head evaluation of Beelzebub vs Galah found (query: "LLM honeypot paper 2025 2026 Beelzebub Galah adaptive deception evaluation arXiv").
- Venue for the Stony Brook container-registry paper not captured.
- Full texts of the CT papers were not read; numbers are from abstracts/search summaries.

---

## 3. Can organisation-specific targeting be distinguished from background noise, and does decoy telemetry predict attacks on real assets? Any false-signal evaluation?

### Takeaway
Evidence exists that scanning is non-uniform (it varies by cloud, region, and whether a network hosts real services) and that *global* honeypot spikes precede CVE disclosures; I found no independent evidence that *one customer's* decoy telemetry predicts attacks on that customer's real assets, and no published false-signal rate for such a system. This is the idea's central unproven assumption.

### Cited Findings
- Scanner behaviour is not uniform: attackers on cloud are selective, avoid networks with no legitimate services and discriminate by region (IMC 2023). — [Cloud Watching, arXiv 2309.13471](https://arxiv.org/abs/2309.13471)
- GreyNoise "Early Warning Signals" (2025): of 216 spikes since September 2024, 80% of significant spikes in opportunistic activity against edge technologies were followed by a new CVE in the same technology within six weeks (CVSS ≥ 6). Vendor research; correlation not causation. — [GreyNoise blog](https://www.greynoise.io/blog/greynoise-uncovers-early-warning-signals-emerging-vulnerabilities)
- GreyNoise "Ten Days Before Zero" follow-up: 147.8 million sessions, 18 vendors, 103 days, 68 pre-disclosure surges; about half were followed by a CVE within three weeks — "36% more than would normally occur by chance"; median lead about 11 days (CyberScoop reported nine). Note the weaker effect than the 80% headline. — [GreyNoise: Ten Days Before Zero](https://www.greynoise.io/resources/ten-days-before-zero); [SC World](https://www.scworld.com/news/greynoise-finds-attacker-activity-surges-before-vulnerability-disclosures)
- Coalition: honeypot activity spiked 1,000% 16 days before the MOVEit advisory (vendor claim, single event). — [Business Wire, 21 Feb 2024](https://www.businesswire.com/news/home/20240221205716/en)
- Fidelis: public-facing decoys received Log4j attempts minutes after CVE publication; 15–40% of attacks on HTTP decoys were Log4j-related (vendor claim). — [Fidelis](https://fidelissecurity.com/threatgeek/threat-detection-response/deploy-deception-early-log4j-detection-defense/)
- GreyNoise's long-standing framing: mass opportunistic scanning "isn't a targeted attack on your network"; an IP tagged as a mass scanner means the alert can be deprioritised. — [GreyNoise: Filtering Noise in (Cyber)Space](https://www.greynoise.io/blog/filtering-noise-cyber-space)
- CrowdSec (a competitor with a production-telemetry model) argues honeypots are good at "internet weather" while production telemetry shows what is used against real businesses. Vendor positioning. — [CrowdSec blog](https://crowdsec.net/blog/honeypots-vs-production-telemetry-what-cisos-should-trust)
- Nawrocki et al., SoK (IEEE EuroS&P 2023) on honeypot-based detection of reflective-amplification DDoS: compares honeypots, telescopes and a DDoS-mitigation provider baseline and questions the assumption that "convergence of observations can imply their completeness". Scope is DDoS amplification, not exploitation. — [arXiv 2302.04614](https://arxiv.org/abs/2302.04614)
- Honeypots can be fingerprinted: a multistage framework found Shodan's Honeyscore missed many honeypots it flagged; Honeyscore precision on ICS honeypots measured at 70.3%; Cowrie and other low-interaction honeypots are detectable via protocol-implementation shortcomings (Vetterl & Clayton, "Bitter Harvest", WOOT 2018). — [arXiv 2109.10652](https://arxiv.org/pdf/2109.10652); [arXiv 2412.16430](https://arxiv.org/pdf/2412.16430); [Bitter Harvest](https://www.cl.cam.ac.uk/%7Eamv42/papers/vetterl-clayton-bitter-harvest-woot-18.pdf)
- Palo Alto Networks warns attackers can detect decoys and can poison the signal if deception logs are forwarded to a SIEM unverified. — [Palo Alto cyberpedia: honeypots](https://www.paloaltonetworks.com/cyberpedia/honeypots)
- Zscaler's Citrix-decoy case (200+ real domain credentials submitted to a customer-specific decoy) and MokN's "300 compromised credentials" figure are the only organisation-specific predictive evidence found; both are vendor anecdotes. — [Zscaler ebook](https://www.zscaler.com/de/resources/ebooks/zscaler-deception-in-action.pdf); [NHIMG: MokN](https://nhimg.org/understanding-mokn-inc)

### Inferences
- The best-supported organisation-specific signal is *credential* interaction (a real or seeded credential being tried on the customer's decoy portal): it is inherently tied to that organisation and has near-zero benign base rate. Network-probe telemetry on decoys is the weakest signal because it is dominated by background scanning.
- The Cloud Watching finding that attackers avoid networks without legitimate services cuts both ways: decoys embedded in real customer IP ranges/naming patterns should attract more realistic traffic than isolated honeypots (supports the "weave into the real footprint" design), but it also means decoys hosted on vendor infrastructure behind a DNS record (the Zscaler/Tracebit/Armorer model) may see a different population than the customer's real assets.
- The Unit 42 result that blocking 700k scanner IPs changed nothing implies that IP-level outputs ("who probes") have low remediation value; technology-class and credential-level outputs are more actionable.
- A defensible product claim would need a published validation: for example, across N customers, does decoy-derived ranking beat EPSS/KEV at predicting which real assets later show exploitation attempts in WAF/IDS logs? No one appears to have published this — an opportunity and a risk.

### Gaps
- No study or vendor evaluation found measuring false-signal rate or predictive lift of customer-specific external decoys versus real-asset attack logs (query: "distinguish targeted attacks from internet background noise honeypot organization-specific scanning telescope study", plus the vendor queries in section 1).
- No evidence found on whether sophisticated/targeted intrusion operators touch external decoys at all versus going straight to known-good targets from Shodan/Censys history.
- I did not find a study testing whether attackers actually use honeypot-detection tools (e.g., Honeyscore) operationally.

---

## 4. Per-asset attack-likelihood prediction: what exists beyond CVE-level EPSS, NIST LEV and Coalition ESS? Do insurers or vendors sell asset- or organisation-level likelihood models?

### Takeaway
CVE-level scoring is crowded (EPSS, NIST LEV, Coalition ESS). The nearest organisation/asset-level offering found is Empirical Security's "Radiant" local models trained on a customer's own telemetry; Coalition correlates exposure with claims at policyholder level. None found uses customer-specific decoy telemetry as the training signal.

### Cited Findings
- NIST CSWP 41 (May 2025) proposed LEV: a lower-bound probability that a CVE has *already* been exploited, built from historical EPSS time series and KEV status; NIST notes an unknown margin of error; variants LEV (30-day windows) and LEV2 (daily). — [NIST CSWP 41](https://tsapps.nist.gov/publication/get_pdf.cfm?pub_id=959845); [Infosecurity Magazine](https://www.infosecurity-magazine.com/news/nist-metric-lev-likelihood/)
- A critical review reported LEV achieving 72.9% coverage at a 0.75 threshold (LEV2 72.2%). — [EntryZero](https://entryzero.ai/blog/nist-lev-vulnerability-prioritization/)
- Coalition ESS: two CVE-level probabilities — Exploit Availability Probability and Exploit Usage Probability — produced within about a week of disclosure using ML over advisories, CVSS and KEV; usage scoring reportedly uses honeypot data (secondary source). — [Insurance Business](https://www.insurancebusinessmag.com/us/news/cyber/coalition-launches-cyber-vulnerability-scoring-system-449542.aspx); [TechTarget](https://www.techtarget.com/news/Coalition-Vulnerability-scoring-systems-falling-short/837359/)
- Coalition organisation-level correlations: policyholders with one unpatched critical vulnerability were 33% more likely to experience a claim; businesses using end-of-life software were three times more likely (vendor data). — [TechTarget](https://www.techtarget.com/news/Coalition-Vulnerability-scoring-systems-falling-short/837359/); [Business Wire](https://www.businesswire.com/news/home/20240221205716/en)
- Empirical Security (raised $12M, announced July 2025; co-founder/CEO Michael Roytman): a global "Foundation" model trained on about 2 million exploitation events plus per-customer "Radiant" local models "trained on your own environment's telemetry", ingesting scanner data, CMDB, ticketing, attack data, alerts and SOC data; vendor comparison table claims the local model reaches 76.9% coverage at a 0.968 threshold versus 76.8% at 0.7 for the global model ("results may vary"). Vendor claims. — [Empirical Security: Radiant Models](https://www.empiricalsecurity.com/local); [SiliconANGLE, 17 July 2025](https://siliconangle.com/?p=704149)
- A USPTO patent on predicting which vulnerabilities will be exploited argues thresholds should vary by organisation. — [USPTO 11892897](https://image-ppubs.uspto.gov/dirsearch-public/print/downloadPdf/11892897)

### Inferences
- "Organisation-specific exploitation likelihood" is already a funded category (Empirical Security). The differentiator available to this idea is the *label source*: externally measured attacker behaviour against decoys, which requires no internal telemetry integration and works for assets with no CVE (misconfigurations, exposed panels, leaked credentials).
- Insurers hold the outcome data (claims) needed to validate any likelihood model; Coalition already runs honeypots that "mimic real companies". An insurer is both a plausible buyer/partner and the most credible potential competitor.

### Gaps
- Not found: public asset-level likelihood products from At-Bay, Bitsight, SecurityScorecard, Cytidel or VulnCheck (query: "Empirical Security local model EPSS organization-specific exploitation prediction; NIST LEV; Cytidel; VulnCheck asset-level likelihood 2026" returned only NIST LEV; "Coalition "Exploit Scoring System" Bitsight asset-level exploitation likelihood honeypot data insurer claims prediction organization-level" returned only Coalition). These vendors' sites were not opened individually, so this is weak absence evidence.
- No independent validation of Empirical Security's local-model claims found.

---

## 5. What demand signals exist?

### Takeaway
Analyst tailwind is real — Gartner named preemptive cybersecurity (which includes advanced deception) a top strategic technology trend for 2026 — and venture money flowed into deception in 2026, but the deception market is still small (about $2.4–2.9B by research-firm estimates) and has a long record of adoption friction around operational overhead and skills.

### Cited Findings
- Gartner press release (18 September 2025): in the age of GenAI, "preemptive capabilities, not detection and response, are the future of cybersecurity"; framework includes advanced deception alongside predictive threat intelligence and automated moving target defense. — [Gartner newsroom](https://www.gartner.com/en/newsroom/press-releases/2025-09-18-gartner-says-that-in-the-age-of-genai-preemptive-capabilities-not-detection-and-response-are-the-future-of-cybersecurity)
- Gartner's Top Strategic Technology Trends for 2026 include preemptive cybersecurity (as relayed by a vendor). — [Pentera](https://pentera.io/gartner-top-strategic-technology-trend-for-2026)
- Gartner states preemptive cybersecurity is additive to reactive security, not a replacement. — [Gartner article](https://www.gartner.com/en/articles/preemptive-cybersecurity-solutions)
- A June 2026 Gartner abstract argues vendors offering only technology platforms without integrated managed services will struggle with adoption (abstract only; report paywalled). — [Gartner document 7966273](https://www.gartner.com/en/documents/7966273)
- Conflicting second-hand Gartner spend forecasts: "35% of cybersecurity spend by 2028" (Splunk blog) versus "50% of IT security spending by 2030" (Morphisec); neither verified against the original. — [Splunk](https://www.splunk.com/en_us/blog/learn/preemptive-cybersecurity.html); contradicted by [Morphisec](https://www.morphisec.com/?p=9939)
- Deception market size: Grand View Research — $2.4B (2025), $2.7B (2026), $7.9B by 2033, 16.9% CAGR; Mordor Intelligence — $2.41B (2025), $2.73B (2026), $5.04B by 2031, 13.08% CAGR; Fortune Business Insights — $2.54B (2025), $2.92B (2026), 11% CAGR; IMARC — $2.7B (2025), $7.3B by 2034, 11.43% CAGR. Research-firm estimates; methodologies unverified. — [Grand View Research](https://www.grandviewresearch.com/industry-analysis/deception-technology-market-report); [Mordor Intelligence](https://www.mordorintelligence.com/industry-reports/deception-technology-market); [ResearchAndMarkets/IMARC](https://www.researchandmarkets.com/report/deception-technology)
- 2026 funding: Tracebit $20M Series A (March 2026); MokN $15M Series A led by GV (May 2026); Armorer Decoy YC launch (December 2026). — [SecurityWeek: Tracebit](https://www.securityweek.com/tracebit-raises-20m-for-cloud-native-deception-technology/amp/); [SecurityWeek: MokN](https://www.securityweek.com/mokn-raises-15-million-for-phish-back-platform/amp/); [Freshweights: Armorer](https://freshweights.com/launch/armorer-decoy-honeypot-decoys-that-trap-and-detect-ai-attackers/)
- Historical adoption barriers: honeypots "are not designed for scalability, are operationally intensive, and require skilled security professionals to operate" (Dark Reading commentary); market reports cite skills gaps and perceived complexity outweighing benefits. — [Dark Reading](https://www.darkreading.com/vulnerabilities-threats/deception-why-it-s-not-just-another-honeypot); [TechSci via GII](https://www.giiresearch.com/report/tsci1957171-deception-technology-market-global-industry-size.html); [Value Market Research](https://www.valuemarketresearch.com/report/cyber-deception-market)
- Practitioner-side scepticism about internet-facing honeypots: a SANS ISC diary on running a DShield honeypot describes mostly automated scanner noise; CrowdSec calls honeypot data "internet weather". — [SANS ISC diary 32744](https://isc.sans.edu/diary/32744); [CrowdSec](https://crowdsec.net/blog/honeypots-vs-production-telemetry-what-cisos-should-trust)
- A CSO Online article title (2026) — "AI agents are finding deception technology hard to resist" — signals renewed interest tied to agentic attackers (title only; article not read). — [CSO Online](https://www.csoonline.com/article/4250541/ai-agents-are-finding-deception-technology-hard-to-resist.html)

### Inferences
- The 2026 narrative driving deception funding is "AI/agentic attackers trip canaries", not "prioritise exposures". An exposure-prioritisation pitch would be selling into the EASM/CTEM budget, which is larger than the deception budget but where buyers have not been told to expect decoys.
- Gartner's managed-service caveat matters: a decoy fabric that needs customer DNS changes, certificate issuance and tuning will likely need to be delivered as a managed/SaaS service to sell.
- Success of Thinkst-style "quiet, few alerts" positioning (and DeceptIQ's "Remarkably Quiet" tagline) suggests buyers punish noise; an external-decoy product must aggregate to a few decisions per week, not raw hits.

### Gaps
- No practitioner survey found quantifying whether buyers want decoy-informed prioritisation. No buyer quotes found.
- Gartner numbers are second-hand; original reports are paywalled.
- No revenue or customer-count data found for CounterCraft, Lupovis, Defused, Zscaler Deception or GreyNoise sensors.

---

## 6. Legal, ethical and operational risks

### Takeaway
Passive decoys are legally well-trodden for private operators (entrapment generally does not apply), with real but manageable privacy, interception and downstream-liability issues. The genuinely unsettled parts of this idea are the *active* ones — seeding fake credentials into leak/stealer ecosystems and impersonating third-party products on a customer's brand — for which I found no authoritative guidance.

### Cited Findings
- Entrapment is a defence against government inducement in criminal prosecution and "is not applicable to private security monitoring owners"; honeypot monitoring can implicate the US federal Wiretap Act. — [GIAC/SANS: CyberLaw 101 — US laws related to honeypot deployments](https://www.giac.org/paper/gsec/5423/cyberlaw-101-primer-laws-related-honeypot-deployments/110211)
- EU analysis: honeypot administrators "may have a legal ground of legitimate interest to store and process personal data, such as IP addresses". — [Sokol et al., "Honeypots and honeynets: issues of privacy", EURASIP J. Info. Security 2017](https://link.springer.com/article/10.1186/s13635-017-0057-4)
- Downstream liability: if a honeypot is used to attack other systems, their owners may sue; about 80% of unhardened test honeypots were breached within 24 hours, so isolation and egress control are essential. — [The Stack](https://www.thestack.technology/honeypot-time-to-breach-cloud-services/); [Unit 42](https://unit42.paloaltonetworks.com/exposed-services-public-clouds/)
- Cloud provider terms vary and change; guidance is to review the AWS/Azure AUP before deploying. — [Wiz Academy](https://www.wiz.io/academy/detection-and-response/what-is-a-honeypot-in-cloud-security)
- Vendor-product impersonation: GreyNoise's self-hosted sensor terms put responsibility for vendor rights and legal compliance for honeypot "profiles" that mimic the customer's software on the customer. — [GreyNoise supplemental terms](https://www.greynoise.io/supplementalterms)
- Decoys can be fingerprinted and, without tight containment, "convert a telemetry asset into a liability"; decoy telemetry should be kept separate from the SIEM until validated because attackers can poison it. — [Palo Alto cyberpedia](https://www.paloaltonetworks.com/cyberpedia/honeypots)
- Platform counter-automation: AWS attached a quarantine policy within 10 seconds of a key appearing on public GitHub, so canary keys seeded in public code may be neutralised or flagged by the platform before attackers use them. — [Unit 42](https://unit42.paloaltonetworks.com/detecting-exposed-aws-iam-credentials/?lg=en&pdf=print)
- Fake portals are also an attacker technique (Microsoft reported Storm-2561 using spoofed VPN sites for credential theft, 12 March 2026), so decoy login portals on customer brands sit close to phishing-detection tripwires. — [Microsoft Security blog](https://microsoft.com/en-us/security/blog/2026/03/12/storm-2561-uses-seo-poisoning-to-distribute-fake-vpn-clients-for-credential-theft)

### Inferences
- Decoy subdomains with publicly trusted certificates on the customer's domain are low-risk legally when the customer authorises them (Tracebit, MokN and Zscaler already ship this), but they permanently pollute the customer's CT history and passive-DNS record, will be picked up by third-party security-rating vendors and the customer's *own* EASM tools as "new risky assets", and may be flagged by browser/safe-browsing phishing heuristics. The product must tag decoys for the customer's other tools and auditors.
- Decoys showing "vulnerable" service banners inside a customer's IP ranges can lower the customer's Bitsight/SecurityScorecard-style rating or cyber-insurance scan result — a concrete commercial harm that needs an allow-listing story.
- Seeding credentials into stealer-log markets or criminal forums likely requires interacting with criminal marketplaces (accounts, possibly payment), raising sanctions, terms-of-service and jurisdiction-specific computer-misuse questions; seeding into public code hosts may breach those platforms' terms. Treat as counsel-required; a safer variant is the Tracebit model (plant canary credentials on the customer's own endpoints and repos and let real infostealers carry them out).
- Employees and legitimate third-party scanners (customer's pen-testers, bug-bounty hunters) will hit decoys; bug-bounty reports on decoys are a predictable source of false signals and wasted researcher time — an ethical and brand consideration.

### Gaps
- No authoritative source found on the legality of deliberately seeding fake credentials into leak/stealer ecosystems (query: "honeypot legal risks entrapment liability cloud provider acceptable use policy honeypots AWS Azure seeding fake credentials dark web legality").
- Did not read the actual AWS, Azure or GCP acceptable-use policy text regarding honeypots; did not check GitHub/npm/PyPI/Docker Hub terms on intentionally published fake secrets.
- No source found on CA/Browser Forum or CA policy implications of issuing certificates for decoy hostnames, or on safe-browsing false positives for decoy portals.

---

## 7. Open-source building blocks: licences and maturity (GitHub API and raw LICENSE files queried 23 December 2026)

### Takeaway
All required components exist as active open-source projects, but the honeypot layer is predominantly copyleft (GPL-3.0, GPL-2.0, AGPL-3.0) and Canarytokens carries a custom GPLv3-with-exceptions licence with a broad derivative-work definition and commercial relicensing — material constraints for a commercial SaaS. Permissive options exist for most roles (OpenCanary, Cowrie, Glutton, Galah, honeytrap, certstream servers, Zeek).

### Cited Findings
"Last push" is the repository's most recent push timestamp from the GitHub API; SPDX identifiers are as reported by GitHub and do not distinguish "-only" from "-or-later".

**Decoy services / honeypots**
- OpenCanary (Thinkst) — BSD-3-Clause; 3,253 stars; last push 22 Dec 2026; latest release v0.9.10. — [thinkst/opencanary](https://github.com/thinkst/opencanary)
- Cowrie (SSH/Telnet) — BSD-3-Clause (SPDX header in LICENSE.rst; GitHub API shows "Other"); 6,936 stars; last push 23 Dec 2026; latest release v3.1.13. — [cowrie/cowrie](https://github.com/cowrie/cowrie)
- T-Pot (Deutsche Telekom multi-honeypot platform) — GPL-3.0; 9,900 stars; last push 23 Dec 2026; latest tagged release 24.04.1. — [telekom-security/tpotce](https://github.com/telekom-security/tpotce)
- Dionaea — GPL-2.0; 829 stars; last push 1 Aug 2024 (stale). — [DinoTools/dionaea](https://github.com/DinoTools/dionaea)
- Glutton (generic low-interaction, Go) — MIT; 315 stars; last push 15 Nov 2026. — [mushorg/glutton](https://github.com/mushorg/glutton)
- honeytrap (DutchSec) — Apache License 2.0 (per LICENSE file header; GitHub API shows "Other"); 1,313 stars; last push 9 Oct 2023 (stale). — [honeytrap/honeytrap](https://github.com/honeytrap/honeytrap)
- SNARE / TANNER (web honeypot) — GPL-3.0; last pushes June and August 2024 (stale). — [mushorg/snare](https://github.com/mushorg/snare); [mushorg/tanner](https://github.com/mushorg/tanner)
- qeeqbox/honeypots — AGPL-3.0; 991 stars; last push 3 Dec 2025. — [qeeqbox/honeypots](https://github.com/qeeqbox/honeypots)
- Trapster Community — AGPL-3.0; 175 stars; last push 23 Dec 2026. — [0xBallpoint/trapster-community](https://github.com/0xBallpoint/trapster-community)

**LLM-driven honeypots**
- Beelzebub — GPL-3.0 (LICENSE file is GNU GPL v3; repository now under beelzebub-labs, the old mariocandela path redirects); 2,314 stars; last push 23 Dec 2026; latest release v3.10.3. — [beelzebub-labs/beelzebub](https://github.com/beelzebub-labs/beelzebub)
- Galah (LLM web honeypot) — Apache-2.0; 685 stars; last push 24 Jul 2025; latest release v1.1.1 (low recent activity). — [0x4D31/galah](https://github.com/0x4D31/galah)
- Splunk DECEIVE (proof-of-concept AI SSH honeypot) — MIT (LICENSE file: "MIT License, Copyright (c) 2024 Splunk GitHub"); repository path redirects; activity not retrieved. — [splunk/DECEIVE](https://github.com/splunk/DECEIVE); [Splunk blog](https://www.splunk.com/en_us/blog/security/deceive-ai-honeypot-concept)

**Honeytokens**
- Canarytokens (Thinkst) — custom licence: "GNU General Public License ... Version 3 ('GPL'), BUT ONLY WITH ALL OF THE CLARIFICATIONS AND EXCEPTIONS DESCRIBED HEREIN"; the text defines derivative works broadly (including an application "designed specifically to execute Covered Software and parse the results"), states the covered work "may not be combined (even as part of a larger work) with plain GPL software", and says Thinkst sells alternative licences for embedding in proprietary software. GitHub API reports "Other". 2,355 stars; last push 8 Dec 2026. — [thinkst/canarytokens LICENSE](https://github.com/thinkst/canarytokens/blob/master/LICENSE)

**Certificate transparency tooling**
- certstream-server (CaliDog, Elixir) — MIT; last push 17 Feb 2026. — [CaliDog/certstream-server](https://github.com/CaliDog/certstream-server)
- certstream-python — MIT; last push 25 Jul 2024. — [CaliDog/certstream-python](https://github.com/CaliDog/certstream-python)
- certstream-server-go — MIT; last push 8 Dec 2026. — [d-Rickyy-b/certstream-server-go](https://github.com/d-Rickyy-b/certstream-server-go)
- google/certificate-transparency-go — LICENSE file contains the Apache License 2.0 plus BSD-style terms for the asn1/* and x509/* files (GitHub API shows "Other"); last push 8 Dec 2026. — [google/certificate-transparency-go](https://github.com/google/certificate-transparency-go)

**Network telemetry / detection**
- Suricata — GPL-2.0; last push 21 Dec 2026. — [OISF/suricata](https://github.com/OISF/suricata)
- Zeek — BSD-style 3-clause text in COPYING (GitHub API shows "Other"); last push 23 Dec 2026. — [zeek/zeek](https://github.com/zeek/zeek)
- DShield sensor (SANS ISC) — GPL-2.0; last push 11 Dec 2026. — [DShield-ISC/dshield](https://github.com/DShield-ISC/dshield)
- CrowdSec — MIT; 16,286 stars; last push 23 Dec 2026. — [crowdsecurity/crowdsec](https://github.com/crowdsecurity/crowdsec)

**Asset discovery / secrets (for the inventory side)**
- OWASP Amass — Apache 2.0 (LICENSE header "License: Apache2.0"; API shows "Other"); last push 23 Dec 2026. — [owasp-amass/amass](https://github.com/owasp-amass/amass)
- subfinder — MIT; nuclei — MIT; both pushed 23 Dec 2026. — [projectdiscovery/subfinder](https://github.com/projectdiscovery/subfinder); [projectdiscovery/nuclei](https://github.com/projectdiscovery/nuclei)
- TruffleHog — AGPL-3.0; last push 23 Dec 2026. — [trufflesecurity/trufflehog](https://github.com/trufflesecurity/trufflehog)

**Related academic/OSS orchestration**
- Koney — a cyber-deception orchestration framework for Kubernetes (arXiv 2504.02431, 2025), promoted by Dynatrace. Licence not checked. — [arXiv 2504.02431](https://arxiv.org/pdf/2504.02431)

### Inferences
- A commercially clean core is feasible using only permissive components: OpenCanary + Cowrie (BSD-3-Clause), Glutton (MIT), Galah (Apache-2.0), certstream-server-go (MIT), Zeek (BSD), CrowdSec (MIT), Amass/subfinder/nuclei (Apache-2.0/MIT).
- GPL-3.0 components (T-Pot, Beelzebub) and GPL-2.0 Suricata can be run as separate unmodified services in a SaaS without source-distribution obligations being triggered by network use, but AGPL-3.0 components (Trapster Community, qeeqbox/honeypots, TruffleHog) impose source-offer obligations for modified versions offered over a network — needs legal review before embedding or modifying.
- Canarytokens' custom licence is the riskiest to depend on: its derivative-work clause appears to reach wrapper applications, and Thinkst is a direct competitor that sells commercial licences. Writing an original honeytoken service is the safer path.
- No open-source project found that does the fusion step (inventory → decoy plan → telemetry → per-asset scores). That layer would be original work — and is the natural candidate for the user's own open-source contribution.
- Stock honeypots (Cowrie, Dionaea, T-Pot defaults) are widely fingerprinted (section 3), so off-the-shelf use undermines the "indistinguishable from real assets" requirement; significant customisation or LLM-backed responders are needed.

### Gaps
- HoneyDB: licence/terms and current status not checked.
- GreyNoise Community API/data terms and DShield data-use terms not checked — required before using either as a background-noise baseline in a commercial product.
- GitHub API rate-limited before release dates could be retrieved; release tags were obtained from redirect URLs only (no dates). T-Pot's "24.04.1" tag suggests releases lag active development.
- "-only" vs "-or-later" GPL variants not determined. Koney licence not checked.

---

## 8. Strongest reasons this idea could fail

### Takeaway
The idea is most likely to fail on signal validity (decoy hits reflect internet background, not organisation-specific intent), on differentiation (well-funded vendors already own each ingredient and one owns the positioning), and on buyer friction (decoys on customer domains create operational, reputational and legal work in a category with a history of slow adoption).

### Cited Findings
- New CT-logged hostnames are hit within seconds to minutes by generic scanners irrespective of owner. — [Scheitle et al., IMC 2018](https://arxiv.org/html/1809.08325); [Kondracki et al., USENIX Security 2022](https://www.usenix.org/system/files/sec22-kondracki.pdf)
- Exposed services are compromised by mass automation within hours; blocking 700k+ scanner IPs made no measurable difference. — [Unit 42](https://unit42.paloaltonetworks.com/exposed-services-public-clouds/)
- Leaked keys are tested by bots within seconds on code platforms, everywhere, for everyone. — [Malwarebytes on Stony Brook study, 24 Nov 2026](https://www.malwarebytes.com/blog/ai/2026/11/a-bot-tested-an-aws-key-within-8-seconds-of-exposure)
- Honeypots are detectable; LLM honeypots convinced only about 30% of human attackers, and an SoK argues limitations will expose them to a reasonably intelligent adversary. — [arXiv 2510.06975](https://arxiv.org/pdf/2510.06975v1); [arXiv 2510.25939](https://arxiv.org/html/2510.25939)
- The concept is already marketed: "Attack surface management identifies what you expose to the internet. Deception shows which assets attackers actively target." — [CounterCraft](https://www.countercraftsec.com/uc-pre-breach.html)
- Mechanism competitors are funded and shipping: Tracebit Perimeter Sensors (Preview, July 2026), MokN ($18M total), Zscaler, GreyNoise self-hosted sensors. — [Tracebit](https://tracebit.com/blog/introducing-perimeter-sensors); [SecurityWeek: MokN](https://www.securityweek.com/mokn-raises-15-million-for-phish-back-platform/amp/); [GreyNoise TTD terms](https://www.greynoise.io/ttd-terms)
- Global honeypot networks already feed exposure prioritisation without any customer deployment burden. — [watchTowr](https://watchtowr.com/resources/introducing-watchtowr-intel/); [GreyNoise early warning](https://www.greynoise.io/blog/greynoise-uncovers-early-warning-signals-emerging-vulnerabilities)
- Organisation-specific likelihood modelling is already a funded category using internal telemetry rather than decoys. — [Empirical Security](https://www.empiricalsecurity.com/local)
- Deception has historically been operationally heavy and slow to adopt; Gartner warns platform-only vendors without managed services will struggle. — [Dark Reading](https://www.darkreading.com/vulnerabilities-threats/deception-why-it-s-not-just-another-honeypot); [Gartner document 7966273](https://www.gartner.com/en/documents/7966273)
- Even the best global predictive evidence is modest when measured against chance: about half of surges preceded a CVE within three weeks, "36% more than would normally occur by chance". — [GreyNoise: Ten Days Before Zero](https://www.greynoise.io/resources/ten-days-before-zero)

### Inferences
1. **Signal validity.** If 99% of decoy interactions are the same background bots every organisation sees, "organisation-specific attacker attention" collapses into a re-skinned GreyNoise feed, and a global network (GreyNoise, watchTowr, Coalition) delivers the same insight with zero customer deployment. The product only works if a measurable residual exists after subtracting background — unproven.
2. **Statistical power.** Truly targeted events against one mid-size organisation are rare; per-asset likelihoods estimated from a handful of events per quarter will have wide error bars. Empirical time-to-exploit per organisation may be statistically indistinguishable from the global figure.
3. **Decoy ≠ real asset.** Attackers select targets using historical Shodan/Censys data, real application behaviour and business context; a decoy with no history and no real users may attract a different population than the real asset (consistent with the Cloud Watching selectivity finding), so decoy-derived likelihoods may be biased.
4. **Prioritisation delta may be small.** If decoy data mostly says "your exposed VPN/edge device class is being hammered", that is already what KEV/EPSS/GreyNoise say; the product must show it changes patch order in ways that prevent incidents.
5. **Self-inflicted exposure.** Decoys raise the customer's apparent attack surface in rating/insurance scans and other EASM tools, may attract more attention to the real estate, and create bug-bounty noise.
6. **Competitive squeeze.** Tracebit, MokN, Zscaler or GreyNoise could add inventory fusion and a likelihood score as a feature; CounterCraft already claims it. Defensibility would rest on the validated model and data network effects, not on the decoy mechanics.
7. **Legal/ethical drag on the most novel piece.** Leak-ecosystem seeding — the part with least prior art — is also the part most likely to be vetoed by customer legal teams.
8. **Buyer and budget ambiguity.** It straddles deception (small budget, SOC buyer) and EASM/CTEM (larger budget, vulnerability-management buyer who has not asked for decoys); straddling products are hard to sell.
9. **Adversary adaptation.** Once known, attackers can fingerprint the vendor's decoy fabric across customers (shared hosting ranges, cert issuance patterns, response quirks) and either avoid or deliberately poison it to distort the customer's priorities.

### Gaps
- No documented case of a failed "external deception for prioritisation" product found; failure modes above are inferred from adjacent evidence.
- No data found on how much sophisticated (non-commodity) actors interact with external decoys.
- No pricing data for any comparable product, so willingness-to-pay is unknown.
