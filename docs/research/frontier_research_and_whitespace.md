# Frontier research and whitespace in EASM / DRP / exposure management (state of the world: 23 December 2026)

Method note for the report writer: about 45 web searches and 7 page fetches were run on 23 Dec 2026. Most findings below come from search-result summaries of the cited pages; only the FDD zero-knowledge memo, the arXiv abstracts for 2608.00150 and 2606.03453, the Help Net Security GTIG article and the "Exposure Window" essay were read directly. Vendor claims are labelled as such. "Not found" always means "not found in these searches", never "does not exist". arXiv IDs encode the submission month (e.g. 2611.xxxxx = November 2026); where a search summary guessed a different date I have used the ID.

---

## 1. Attacker-perspective prioritisation, exploit prediction beyond EPSS, outside-in attack paths, asset attribution, org-specific deception telemetry, measuring reconnaissance

### Takeaway
Exploit prediction is still CVE-level (EPSS v4, NIST LEV, Coalition ESS) and the newest research mostly criticises or supplements it; nobody was found publishing a calibrated per-asset "will this exposed thing be attacked" model. Reconnaissance measurement exists globally (GreyNoise, Team Cymru) and as academic honeypot studies, but not as an organisation-specific signal fused with that organisation's asset inventory.

### Cited Findings
**Exploit prediction**
- NIST published CSWP 41 "Likely Exploited Vulnerabilities" (LEV) on 19 May 2025 (Mell & Spring): equations estimating the probability a CVE has already been exploited; positioned as a complement to EPSS and KEV, a proposal rather than an adopted standard — [NIST CSWP 41](https://nvlpubs.nist.gov/nistpubs/CSWP/NIST.CSWP.41.pdf); [NIST CSRC news](https://csrc.nist.gov/news/2025/nist-publishes-cybersecurity-white-paper-41)
- EPSS v4 was released March 2025 — [CrowdStrike EPSS explainer](https://www.crowdstrike.com/en-us/cybersecurity-101/exposure-management/exploit-prediction-scoring-system-epss/)
- Coalition ESS (insurer-run) scores CVEs on disclosure day with two probabilities (exploit availability, exploit usage); vendor's own test on CVEs published April–August 2025 claims patching the top 9% by ESS covers half of future exploited CVEs (vendor-run, not independent) — [Coalition Security Labs](https://www.coalitioninc.com/blog/security-labs/predicting-real-world-exploitation-with-coalition-ess)
- KRI framework vs EPSS (arXiv, March 2026): EPSS alone AUPRC 0.365 vs full KRI model 0.223, but KRI captured more impact-weighted remediation value at k=500 (92.3% vs 82.6%) — [arXiv 2603.12450](https://arxiv.org/abs/2603.12450)
- FORGE (arXiv 2 June 2026, AgentCy workshop at ARES 2026): five-agent pipeline that builds vulnerable apps from CVE metadata and attempts exploitation; 67.8% end-to-end exploitation on 603 CVEs at about USD 1.50 per CVE; exploitation rate stayed near 68% across EPSS and CVSS bands, i.e. metadata scores did not track practical exploitability in that setup. Code release not confirmed on the abstract page — [arXiv 2606.03453](https://arxiv.org/abs/2606.03453)
- ISSRE 2026 paper: at publication only 29.8% of CVEs carry the metadata prediction models need; exploitation intelligence is fragmented across sources — [City University repository PDF](https://openaccess.city.ac.uk/id/eprint/38379/1/ISSREFinal.pdf)
- CIRCL paper on forecasting CVE activity across open intelligence sources notes most prior work assesses rather than predicts — [arXiv 2604.16038](https://arxiv.org/pdf/2604.16038)
- A Purdue-based critique (summarised by a vendor) calls EPSS closer to a trailing indicator than a predictor — [ReversingLabs blog](https://reversinglabs.com/blog/epss-is-not-foolproof-shift-your-appsec-beyond-vulnerabilities) (secondary, vendor-written)

**Reconnaissance as a leading indicator**
- GreyNoise "Ten Days Before Zero" (April 2026): 147.8M sessions over 103 days, 18 edge vendors, 276 tags; roughly half of activity surges were followed by a CVE from the same vendor within three weeks (about 36% above chance), median lead time 11 days; lead times ranged from one day to weeks — [CyberScoop](https://cyberscoop.com/greynoise-traffic-surge-early-warning-system-network-edge-device-vulnerabilities/); [GreyNoise press](https://www.greynoise.io/press/report-how-cyber-threat-activity-precedes-vulnerability-disclosure)
- Earlier GreyNoise study (2025, eight vendors): 80% of spikes were followed by a new CVE for the same technology within six weeks — [Cybersecurity Dive](https://www.cybersecuritydive.com/news/vulnerability-disclosure-surges-warnings-greynoise/817952/)
- GreyNoise cites Mandiant M-Trends 2026 as finding mean time-to-exploit of minus seven days (exploitation before disclosure) — [GreyNoise 2026 State of the Edge](https://www.greynoise.io/blog/2026-greynoise-state-of-the-edge-report-where-attacks-concentrate-defenses-fall-short) (secondary citation of Mandiant)
- GreyNoise's own guidance on "am I being targeted": compare your traffic with what GreyNoise sees; source IPs GreyNoise has never observed may indicate targeting; targeted traffic often falls outside its sensors — [GreyNoise blog](https://www.greynoise.io/blog/how-to-know-if-i-am-being-targeted)
- Team Cymru markets raw NetFlow for spotting scanning, probing, staging and callback activity aimed at a customer's infrastructure — [Team Cymru use case](https://www.team-cymru.com/solutions/raw-netflow-threat-reconnaissance)

**Honeypot / deception research and products**
- Scheitle et al. (IMC 2018) CT honeypot: CT log data is used to pick scan targets minutes after certificate issuance — [arXiv 1809.08325](https://arxiv.org/pdf/1809.08325)
- "Certifiably Vulnerable" (EuroS&P 2023): honeypot web servers over 200 days; CT logging led to probes within seconds — [UCSB PDF](https://sites.cs.ucsb.edu/%7Evigna/publications/2023_EuroSP_Certified.pdf)
- "Uninvited Guests" (USENIX Security 2022): CTPOT advertised non-existent domains via new certificates and identified 105 malicious campaigns — [USENIX](https://www.usenix.org/conference/usenixsecurity22/presentation/kondracki)
- "Decoy Databases" (IMC 2025): 278 database honeypots over 20 days — [TU Delft repository](https://repository.tudelft.nl/file/File_77f74985-85f0-47aa-acd0-6d9c1005eadc)
- HoneyOrg (NDSS 2025 poster): ICS honeypot tied to a fictitious organisation; no adversary completed authentication during the study — [NDSS poster](https://www.ndss-symposium.org/wp-content/uploads/2025-poster-10.pdf)
- Unit 42 (2021 data): 320 cloud honeypots; mean time to first compromise 184 min (SSH), 511 (Postgres), 667 (RDP), 2,485 (Samba) — [Unit 42](https://unit42.paloaltonetworks.com/exposed-services-public-clouds/)
- A US patent describes generating honeypots from organisation-specific telemetry so they blend with real assets (patent, not a product or paper) — [USPTO 12621346](https://image-ppubs.uspto.gov/dirsearch-public/print/downloadPdf/12621346)
- Zscaler sells internet-facing "threat intelligence" decoys to detect pre-breach activity aimed at a specific organisation — [Zscaler Deception](https://www.zscaler.com/products-and-solutions/deception-technology)
- Tracebit (cloud decoys/canaries) closed a Series A led by FirstMark, reported 17 March 2026 — [The Next Web](https://thenextweb.com/news/tracebit-20m-series-a-cloud-deception-security)
- An opinion piece says NIST SP 800-172 Rev. 3 (May 2026) gives deception its own requirement and names honeypots — [Aikido blog](https://www.aikido.dev/blog/deception-technology-history-honeypots) (opinion; not checked against NIST text)

**Asset attribution (internet measurement)**
- ASINT (arXiv Aug 2025, v3 Nov 2025): LLM + RAG pipeline mapping 112,172 ASNs into 82,840 organisation families — [arXiv 2508.02571](https://arxiv.org/abs/2508.02571v1)
- Prefix2Org (IMC 2025): maps BGP prefixes to organisations; notes ownership ambiguity from multi-level delegation — [Georgia Tech PDF](https://faculty.cc.gatech.edu/~ctestart8/publications/Prefix2Org.pdf)
- Borges (IMC 2025): open-source LLM framework over PeeringDB to find sibling ASNs — [Internet Society Pulse](https://pulse.internetsociety.org/en/blog/mapping-who-really-runs-the-internet-introducing-borges/)
- APNIC published an IP-address-to-organisation-name map write-up (Jan 2026) — [APNIC blog](https://blog.apnic.net/2026/01/28/ip-address-to-organization-name-map/)

**Outside-in attack paths**
- Automation-Exploit (arXiv April 2026): multi-agent LLM framework chaining OSINT reconnaissance to exploitation — [arXiv 2604.22427](https://arxiv.org/html/2604.22427)
- Neuro-symbolic attack-graph construction for agentic pentesting from scanner evidence (MulVAL + ATT&CK), evaluated on 54 Cybench web tasks — [arXiv 2609.15523](https://arxiv.org/pdf/2609.15523)
- Commercial: Astelia raised $35M (seed + A, Feb 2026) to rank vulnerabilities by reachability and attack paths; A Security emerged June 2026 with $37M for continuous attack-path discovery and remediation; XM Cyber links EASM findings to internal attack graphs — [SecurityWeek (Astelia)](https://www.securityweek.com/astelia-raises-35-million-for-exposure-management/); [SecurityWeek (A Security)](https://www.securityweek.com/a-security-raises-37-million-for-autonomous-offensive-security-platform/); [XM Cyber](https://xmcyber.com/blog/external-attack-surface-management-is-just-the-beginning-its-time-to-connect-the-dots/)

### Inferences
- The unit of prediction in everything found is the CVE (or the vendor/technology, for GreyNoise surges). A per-asset, per-organisation attack-likelihood estimate was not found in public research; insurers (Coalition) plausibly hold proprietary versions.
- FORGE's result that exploitation success is flat across EPSS bands supports "validate, don't predict" — which is where the money has gone (see section 2).
- The CT-honeypot literature (2018–2023) shows org-specific canary assets are technically easy and produce signal within seconds to minutes; this has not visibly been turned into an ASM feature.
- LLM-based attribution (ASINT, Borges) is open research that an EASM builder can reuse for the hardest discovery problem (who owns what).

### Gaps
- No 2025–2026 paper was found that predicts which newly exposed assets attackers target first. Searches: "which exposed services do attackers target first… predicting attacker targeting newly exposed services 2025"; "honeypot telemetry organisation-specific exposed assets attacker reconnaissance measurement paper IMC 2025".
- I did not confirm whether GreyNoise, Censys or Team Cymru sell a named per-organisation "who is reconning you" product; only use-case pages were found.
- The mapping of the two GreyNoise URLs to the 2025 vs 2026 studies comes from search summaries and was not individually verified.
- No Censys time-to-exploit or targeting-prediction study was found.

---

## 2. Autonomous / agentic security: recon, exploit validation, remediation, benchmarks, open vs closed

### Takeaway
This is the most crowded and best-funded area of 2025–2026: autonomous pentest/validation is shipped by many vendors and by high-traction open-source projects, and threat actors are already running the open-source frameworks in real intrusions. It is not whitespace.

### Cited Findings
**Benchmarks and results**
- DARPA AIxCC final (DEF CON 33, Aug 2025): Team Atlanta first ($4M), Trail of Bits second, Theori third; systems found 54 of 63 synthetic vulnerabilities and patched 43, plus 18 real vulnerabilities, across 54M lines of code; all seven finalist CRSs to be open-sourced — [DARPA](https://darpa.mil/news/2025/aixcc-results); [ARPA-H](https://arpa-h.gov/news-and-events/arpa-h-darpa-challenge-showcases-ais-power-secure-americas-health-care)
- Team Atlanta released ATLANTIS as open source and launched OSS-CRS with the Linux Foundation/OpenSSF; the team has since disbanded — [Georgia Tech](https://www.cc.gatech.edu/news/where-are-they-now-team-atlanta-takes-ai-cybersecurity-beyond-competition)
- XBOW (vendor blog, 2 March 2026): over 1,060 vulnerabilities submitted to HackerOne, #1 on the global leaderboard — [XBOW](https://xbow.com/blog/we-ran-1060-autonomous-attacks) (vendor-reported; leaderboard rank reflects volume/reputation)
- CVE-Bench (40 critical web CVEs): agents solved about 13% zero-day and up to 25% one-day, per a secondary roundup — [Stingrai roundup](https://www.stingrai.io/blog/ai-pentest-benchmark-results-2026)
- CyberGym (Berkeley): top agent/model combinations about 20% reproduction success; 34–35 zero-days found (count differs between versions) — [arXiv 2506.02548](https://arxiv.org/html/2506.02548v2)
- CyberGym-E2E (June 2026): GPT-5.2-Codex and Gemini 3 Pro stronger at discovery, Opus 4.5 strongest patcher; weak discovery caps end-to-end score — [Berkeley RDI](https://rdi.berkeley.edu/blog/cybergym-e2e)
- ExploitGym (May 2026): Claude Mythos Preview exploited 157 of 898 instances, GPT-5.5 exploited 120; success dropped sharply with mitigations enabled but not to zero — [Berkeley RDI](https://rdi.berkeley.edu/blog/exploitgym/)
- OpenAI (Nov 2026): autonomous Linux-kernel pipeline reproduced 1,724 vulnerabilities and produced working local privilege-escalation exploits for 948 (company-reported) — [OpenAI](https://openai.com/index/a-thousand-fewer-paths-to-root/)
- CAI (open-source "Cybersecurity AI", arXiv April 2025) and CAIBench meta-benchmark (Oct 2025) — [arXiv 2504.06017](https://arxiv.org/html/2504.06017v2); [arXiv 2510.24317](https://arxiv.org/html/2510.24317)
- Google Big Sleep is credited with finding SQLite CVE-2025-6965, per a secondary roundup — [AppSec Santa roundup](https://appsecsanta.com/research/ai-pentesting-agents-2026) (secondary; attribution of this fact to this page is from a search summary)

**Open source**
- Star counts per secondary comparisons: Strix (Apache-2.0) 75,209 on 13 Nov 2026; Shannon (AGPL-3.0, Keygraph) 51,799, self-reported 100/104 on the XBOW benchmark in source-aware mode; PentAGI (MIT) 34,048 — [Stingrai comparison](https://www.stingrai.io/blog/open-source-ai-pentest-agents-compared-2026); [Aikido list, 7 Dec 2026](https://aikido.dev/blog/top-open-source-ai-pentesting-tools)
- A secondary roundup counts at least 39 open-source AI pentest projects as of April 2026 — [DEV field guide](https://dev.to/darkmoonx/open-source-autonomous-ai-pentesting-tools-in-2026-an-honest-field-guide-3ad0) (I did not pin down which roundup originated the figure)
- Google GTIG/Mandiant (reported 17 Nov 2026, covering Q3 2026): open-source agentic frameworks CAIRN and PentAGI seen in live intrusions, CyberStrikeAI and HexStrike AI in experimentation; FBI FLASH on ARTEX (13 Nov 2026), in use since at least Aug 2026; first observed "no human in the loop" vulnerability discovery and exploitation, evidenced by one exposed staging server running a patch-diffing exploit agent; frameworks "trade stealth for velocity" — [Help Net Security](https://www.helpnetsecurity.com/2026/11/17/ai-powered-cyberattacks-gtig-report/); [The Hacker News](https://thehackernews.com/2026/11/google-finds-hackers-using-ai-agents-to.html); [Cybersecurity Dive](https://www.cybersecuritydive.com/news/ai-agentic-frameworks-artex-google-fbi/874753/)

**Closed / commercial**
- ProjectDiscovery (2025 RSAC Innovation Sandbox winner) launched Neo, an autonomous pentest platform, at RSAC March 2026; GA with pay-as-you-go 4 Aug 2026; Neo Triage (exploitability confirmation) 26 Oct 2026. Neo is commercial; Nuclei, Subfinder, httpx, Naabu remain open source — [Security Boulevard](https://securityboulevard.com/2026/03/projectdiscovery-launches-neo-an-autonomous-pentesting-platform-at-rsac-2026/); [VMblog](https://vmblog.com/news/projectdiscovery-makes-neo-generally-available-with-pay-as-you-go-pricing/); [SiliconANGLE](https://siliconangle.com/2026/10/26/projectdiscovery-adds-neo-triage-to-confirm-which-vulnerabilities-are-exploitable/)
- Funding: Tenzai $75M seed; Armadin (Kevin Mandia) $189.9M; Novee $51.5M; A Security $37M (June 2026); RemoteThreat $7M — [SecurityWeek Tenzai](https://www.securityweek.com/tenzai-raises-75-million-in-seed-funding-to-build-ai-powered-pentesting-platform/); [SecurityWeek Armadin](https://www.securityweek.com/kevin-mandias-armadin-launches-with-189-9-million-in-funding/); [SecurityWeek Novee](https://www.securityweek.com/novee-emerges-from-stealth-with-51-5-million-in-funding/); [SecurityWeek RemoteThreat](https://www.securityweek.com/remotethreat-launches-with-7-million-for-offensive-operations-platform/)

**Automated remediation**
- Mondoo launched agentic remediation that includes external attack-surface scanning (TLS, DNS, HTTP, email) and delivers fixes as GitHub pull requests with configurable autonomy and re-verification — [VMblog](https://vmblog.com/news/mondoo-launches-agentic-remediation-exposure-management-that-fixes/)
- Reclaim Security closed a $20M Series A (March 2026) for autonomous remediation; ArmorCode raised $16M the same week — [SiliconANGLE](https://siliconangle.com/2026/03/04/reclaim-security-armorcode-raise-funding-automate-exposure-management/)
- Snyk Evo Remediation Agent in open preview (Oct 2026); Tenable advocates agent-authored IaC fixes delivered as PRs with human review — [Snyk](https://snyk.io/blog/evo-remediation-agent-open-preview/); [Tenable](https://tenable.com/blog/share-agentic-ai-skills-remediation-cyberagents-exchange)
- HackerOne launched H1 Remediation on 29 July 2026 (source-code-informed fix plans) — [HackerOne press releases](https://www.hackerone.com/company/press-releases)

### Inferences
- Recon → exploit validation → PR-based fix is now a commodity pattern with open-source implementations at tens of thousands of GitHub stars and nine-figure startup rounds. A new product whose core claim is "AI agents validate and fix exposures" would enter a saturated field.
- Because the same open-source frameworks are used by attackers, a defender-side question that is not obviously answered is: "what would those exact frameworks achieve against my external surface, and at what cost?" (see whitespace W7).
- Benchmark numbers on hard real-world tasks remain modest (about 13–25% on CVE-Bench, about 20% on CyberGym, 157/898 on ExploitGym), so "autonomous" claims need human review; GTIG also reports floods of non-working LLM-generated PoCs.

### Gaps
- No primary Cybench leaderboard numbers for 2026 were retrieved; BountyBench results were not found.
- Star counts and the "39 projects" figure are from secondary blogs; not verified on GitHub.
- I did not confirm which AIxCC CRSs beyond ATLANTIS are actually public today.

---

## 3. The AI attack surface: exposed LLM endpoints, MCP servers, agent frameworks, vector DBs, AI-generated code leaks, shadow AI from outside

### Takeaway
Internet-wide measurement of exposed AI infrastructure became routine in 2026 (Censys, Rapid7, Trend Micro, academic papers) and open-source scanners exist (AIMap, Corvus, mcpsweep, Cisco a2a-scanner). What was not found is organisation-attributed discovery of this surface — especially employee-built "vibe-coded" apps on third-party platforms and brand-impersonating agents — as a mature product.

### Cited Findings
**Measurements**
- Censys: 12,520 internet-accessible MCP services on 8,758 unique IPs as of 28 April 2026; the MCP spec does not require authentication — [Censys](https://censys.com/blog/mcp-servers-on-the-internet/)
- arXiv (31 July 2026) "Exposed by Design": cites more than 21,000 detectable MCP instances; confirmed 640 production servers, dynamically audited 414; 91.8% lack OAuth; 687 tool instances expose shell execution without access control; 41.6% of confirmed servers disappeared within three days; releases the Corvus framework as open source (34 test modules) — [arXiv 2608.00150](https://arxiv.org/abs/2608.00150) (note: a search summary called the tool "Petrel"; the abstract page says "Corvus")
- Trend Micro reported 1,467 exposed MCP servers (date unclear, likely earlier) — [Trend Micro](https://www.trendmicro.com/vinfo/tr/security/news/vulnerabilities-and-exploits/update-on-exposed-mcp-servers-the-threat-widens-to-the-cloud)
- Rapid7: 7,627 internet-facing hosts with unauthenticated AI or notebook APIs; more than half of exposed Ollama servers already touched by a non-owner; 79% list at least one cloud model — [Rapid7](https://rapid7.com/blog/post/tr-self-hosted-ai-renting-compute-exposed-servers)
- CSA research note (15 Sept 2026) citing a Mysterium VPN study: 36,769 self-hosted AI endpoints; 920 exposed vector databases, mostly Milvus via the Attu console — [CSA Labs PDF](https://labs.cloudsecurityalliance.org/wp-content/uploads/2026/09/CSA_research_note_exposed_ai_endpoints_20260915-csa-styled.pdf)
- SentinelLABS/Censys (Jan 2026) identified 175,000 internet-exposed Ollama instances, as cited by GreyNoise — [GreyNoise 2026 State of the Edge](https://greynoise.io/resources/2026-state-of-the-edge-report) (secondary)
- SANS ISC (13 July 2026): opportunistic internet-wide scanning now targets MCP servers, AI-assistant credential files and local LLM endpoints — [SANS ISC diary 33150](https://isc.sans.edu/diary/33150)
- A2A: an arXiv paper (ID 2611.18887, i.e. November 2026) probed 36.1M domains and collected 310 deployed Agent Cards; A2A v0.3+ supports but does not enforce card signing and has no central registry, so spoofing is cheap — [paper summary](https://www.opentrain.ai/papers/we-have-all-the-cards-securing-agent-cards-at-the-operational-trust-boundary-of--arxiv-2611.18887/); [Semgrep guide](https://semgrep.dev/blog/2025/a-security-engineers-guide-to-the-a2a-protocol)
- Keysight documented "Agent Card Poisoning" (12 March 2026) — [Keysight](https://www.keysight.com/blogs/en/tech/nwvs/2026/03/12/agent-card-poisoning)
- GTIG (Nov 2026): LLMjacking of stolen cloud LLM access with fraudulent charges sometimes above $100,000 per day, resold via "LLM mixers" — [Help Net Security](https://www.helpnetsecurity.com/2026/11/17/ai-powered-cyberattacks-gtig-report/)

**AI-generated ("vibe-coded") app exposure**
- Escape.tech (Oct 2025) scanned 5,600 public vibe-coded apps: more than 2,000 high-impact vulnerabilities, over 400 exposed secrets, 175 personal-data exposures — [Escape methodology](https://escape.tech/blog/methodology-how-we-discovered-vulnerabilities-apps-built-with-vibe-coding/)
- May 2026: researchers (RedAccess) found thousands of exposed vibe-coded apps via ordinary search-engine queries on platform domains; coverage frames it as corporate data leaking through employee-built apps — [Axios, 7 May 2026](https://www.axios.com/2026/05/07/loveable-replit-vibe-coding-privacy); [VentureBeat](https://venturebeat.com/security/vibe-coded-apps-shadow-ai-s3-bucket-crisis-ciso-audit-framework)
- A Lovable-hosted app exposed 18K users (reported 27 Feb 2026) — [The Register](https://www.theregister.com/2026/02/27/lovable_app_vulnerabilities)

**Prompt-injection and "AI answer" surface**
- Google scanned Common Crawl for indirect prompt injections; malicious category up 32% between Nov 2025 and Feb 2026; some sites inject instructions to make AI assistants promote them — [Google security blog](https://blog.google/security/prompt-injections-web/?hl=en)
- Netcraft (mid-2025): asking GPT-4.1-family models for login URLs of 50 brands gave 131 hostnames; 34% were not brand-owned (29% unregistered/parked, 5% unrelated businesses); smaller brands fared worse — [Netcraft](https://www.netcraft.com/blog/large-language-models-are-falling-for-phishing-scams)
- Products already exist: Tracer "Protect for ChatGPT" (July 2025) monitors ChatGPT output for brand fraud; BrandShield markets AI-platform protection across ChatGPT, Gemini, Perplexity, Grok — [Help Net Security](https://www.helpnetsecurity.com/2025/07/01/tracer-ai-combats-fraud-counterfeits-and-narrative-attacks-in-chatgpt/); [BrandShield](https://www.brandshield.com/who-we-serve/use-case/ai-search-results/)
- Attackers seed and optimise web content to poison ChatGPT, Gemini and AI Overview answers — [Dark Reading](https://darkreading.com/threat-intelligence/attackers-manipulate-ai-chatbots-mass-disinformation-phishing-campaign)

**Tools**
- AIMap (Bishop Fox, reported 6 May 2026): open-source, Shodan-driven discovery and fingerprinting of MCP, Ollama, vLLM etc., exposure scoring, opt-in attack modules — [Help Net Security](https://www.helpnetsecurity.com/2026/05/06/aimap-ai-attack-surface-discovery/)
- mcpsweep: small dependency-free MCP-over-HTTP scanner — [PyPI](https://pypi.org/project/mcpsweep/)
- Cisco open-source a2a-scanner for agent endpoints and card files — [Cisco blog](https://blogs.cisco.com/ai/securing-ai-agents-with-ciscos-open-source-a2a-scanner)
- MCPGuard paper describes MCP-Scan and related tooling — [arXiv 2510.23673](https://arxiv.org/pdf/2510.23673)
- RSAC Innovation Sandbox 2026 winner: Geordie AI (security and governance for agentic AI); finalists were ZeroPath, Token Security, Realm Labs, Humanix, Glide Identity, Geordie AI, Fig Security, Crash Override, Clearly AI, Charm Security — [RSAC winner release](https://www.rsaconference.com/library/press-release/2026-isb-winner); [RSAC finalists](https://www.rsaconference.com/library/press-release/finalists-announced-for-rsac-innovation-sandbox-contest-2026)

### Inferences
- "Scan the internet for exposed MCP/Ollama/vector DB" is solved at research and OSS level; incumbents can add fingerprints quickly. Differentiation would have to come from attribution to an organisation and from surfaces that IP/port scanning does not reach (apps on lovable.app/replit-style hosts, agent cards, AI answers).
- The churn figure (41.6% of MCP servers gone within three days) means point-in-time scanning under-reports; temporal tracking matters for this surface.
- Agent identity is weak by design (unsigned agent cards, no registry), which makes brand-impersonating agents a plausible next DRP category; no product for that was found.

### Gaps
- I did not verify whether major EASM vendors (Palo Alto Xpanse, CrowdStrike, Censys ASM, Microsoft) already ship AI-service fingerprints or shadow-AI discovery; it is likely but unconfirmed.
- No product was found that attributes vibe-coded apps on third-party platforms to a specific enterprise; searches surfaced only one-off research scans.
- No internet-wide Shodan/Censys-style A2A census beyond the 36.1M-domain paper was found.

---

## 4. Verifiable / shared security evidence: attestations, zero-knowledge, federated exposure sharing, machine-readable proof for regulators and insurers

### Takeaway
The building blocks exist (in-toto/Sigstore vulnerability predicates, VEX/CSAF, OSCAL, FedRAMP 20x machine-readable evidence, zero-knowledge proofs, MPC) and one credible 2026 pilot proved ZK aggregation of scan results across three operators, but nothing was found that applies any of them to external attack-surface findings as a shipped product or standard.

### Cited Findings
**Zero-knowledge / privacy-preserving**
- FDD Transformative Cyber Innovation Lab technical note (PDF path dated July 2026; Shea, Smith, Snyder): pilot with VIA in which three oil-and-gas "providers" (anonymised real scan data from VIA customers) generated ZK proofs locally for 38 real CVEs; the notional government observatory received only proof objects and yes/no indicators, then aggregated. Affirmative attestations: 24, 22 and 21 of 38; four libraries unpatched in all three — [FDD memo](https://www.fdd.org/wp-content/uploads/2026/07/fdd-memo-zero-knowledge-proofs.pdf)
- The same memo states the limits: without governance "ZKP-based attestation amounts to cryptographically certified self-attestation"; a proof cannot show the scan was complete, honest or run with an approved tool. It lists five prerequisites: circuit auditing, scope-definition standards, scan-input authentication (scanner-signed outputs), trusted-setup governance, FIPS validation; it says no NIST/CISA governance requirements exist yet — [FDD memo](https://www.fdd.org/wp-content/uploads/2026/07/fdd-memo-zero-knowledge-proofs.pdf)
- The memo names three further scenarios: vendor proves absence of a CVE from its SBOM in procurement; rapid "who is affected" after a Log4j-style disclosure; compliance reporting without handing over architecture. Recommends CISA/NERC pilots and procurement requirements — [FDD memo](https://www.fdd.org/wp-content/uploads/2026/07/fdd-memo-zero-knowledge-proofs.pdf)
- MIT Lincoln Laboratory proposed secure multiparty computation for cooperative cyber risk assessment — [DTIC AD1033617](https://apps.dtic.mil/sti/pdfs/AD1033617.pdf)
- Federated learning + homomorphic encryption for threat-intelligence sharing — [arXiv 2209.02676](https://arxiv.org/pdf/2209.02676.pdf)
- A 2025–2026 Leiden bachelor thesis applies MPC to collaborative vulnerability assessment; scalability and protocol choice are the limits — [Leiden thesis](https://theses.liacs.nl/pdf/2025-2026-CordovaNiewoldRRafael.pdf)
- TNO reports a proof of concept for privacy-friendly analysis of multi-party incident data — [TNO](https://tno.nl/en/safe/social-resilience/safe-data-sharing)
- zkTLS/TLSNotary can prove what a server returned in a TLS session without revealing the full transcript, but proves one interaction, not the surrounding trust story — [zkSecurity notes](https://blog.zksecurity.xyz/posts/zktls/index.html); [ethereum.org](https://ethereum.org/developers/tools/zktls-tlsnotary/)

**Attestation formats**
- Cosign defines a vulnerability-scan attestation predicate (scanner, DB version, scan start/finish) at `https://cosign.sigstore.dev/attestation/vuln/v1`; an in-toto vuln predicate derived from it is used by GUAC. Both are scoped to software artefacts such as container images — [Cosign spec](https://sources.debian.org/src/cosign/2.6.2-1/specs/COSIGN_VULN_ATTESTATION_SPEC.md); [GUAC docs](https://beta.pkg.go.dev/github.com/guacsec/guac/pkg/certifier/attestation/vuln)
- VEX is used at scale for software (e.g. MSRC machine-readable VEX for Azure Linux, Oct 2025) — [MSRC](https://www.microsoft.com/en-us/msrc/blog/2025/10/toward-greater-transparency-machine-readable-vulnerability-exploitability-xchange-for-azure-linux)
- A December 2026 arXiv study ("Not Affected, Says Who?") finds VEX claims are machine-readable but mostly unexplained and hard to verify — [arXiv 2612.06042](https://arxiv.org/pdf/2612.06042)
- OSCAL's assessment-results model can carry findings, risks and remediation — [NIST OSCAL slides](https://csrc.nist.gov/csrc/media/projects/open-security-controls-assessment-language/images-media/11.06.2024_COBALT.pdf)

**Regulators**
- FedRAMP 20x: authorisation packages built on Key Security Indicators must be machine-readable and evidence-backed, with automated validation where possible; FedRAMP Machine-Readable (FRMR) JSON is the source of truth; a third-party write-up says the Phase 2 pilot required automated validation for at least 70% of KSIs — [FedRAMP KSIs](https://www.fedramp.gov/2026/providers/20x/b/key-security-indicators/); [FedRAMP RFC-0006](https://www.fedramp.gov/rfcs/0006/); [AWS blog](https://aws.amazon.com/blogs/publicsector/deep-dive-into-fedramp-20x-key-security-indicators-decoding-the-63-ksis/)
- EU: 2026 activity centres on standardised incident reporting (single entry point, common template), not exposure evidence — [CSA note on ENISA Nov 2026 report](https://labs.cloudsecurityalliance.org/wp-content/uploads/2026/11/CSA_research_note_enisa_state_of_cybersecurity_union_2026_20261116-csa-styled.pdf)

**Insurers and third parties**
- Underwriters are moving from self-attestation to evidence (screenshots, dashboards, logs); some seek continuous monitoring feeds, third-party attestation and continuous underwriting tied to posture scans — [TechTarget](https://www.techtarget.com/it-strategy/feature/What-CIOs-need-to-know-about-cyber-risk-insurance-issues)
- ACORD published enhanced cyber-insurance data standards (reported 18 Dec 2026) covering cyber assets, coverages, risk assessments and claims — [Insurance Edge](https://insurance-edge.net/2026/12/18/enhanced-data-standards-published-by-acord/)
- Other insurance data efforts: Cambridge cyber exposure data schema v1.0 (2020, accumulation-focused); Verisk Cyber Data Exchange (proprietary pooled data) — [Cambridge CRS schema](https://www.jbs.cam.ac.uk/wp-content/uploads/2020/08/crs-cyber-data-schema-v1.0.pdf); [Verisk](https://www.verisk.com/siteassets/media/downloads/emerging-issues/cyber-data-exchange.pdf)
- Strike Graph "Trust Chain TPRM" (July 2026) evaluates vendor-submitted evidence instead of self-reported posture; no cryptographic proofs indicated — [Help Net Security](https://www.helpnetsecurity.com/2026/07/15/product-showcase-strike-graph-trust-chain-tprm/)

**Existing cleartext sharing**
- Shadowserver sends free daily per-network exposure and attack-surface reports to more than 10,000 vetted subscribers including 201 national CSIRTs — [Shadowserver](https://www.shadowserver.org/what-we-do/network-reporting/)

### Inferences
- External (outside-in) scanning sidesteps two of the FDD memo's five unsolved prerequisites: the scan is run by an independent party rather than the attesting operator, and scope can be defined by attributed public footprint rather than self-declared. That makes "attested external exposure" a more tractable first application of verifiable evidence than internal scan attestation. This is my inference; no source proposes it.
- Demand signals converge: FedRAMP wants machine-readable reproducible evidence, insurers want continuous third-party evidence, and the VEX literature shows unexplained self-assertions are not trusted. No artefact format for "state of organisation X's internet-facing surface at time T, signed by scanner Y" was found.
- The risk is adoption, not technology: the FDD memo itself predicts thin participation until evidentiary status is clarified.

### Gaps
- Searches that returned no external-exposure-specific result: "cryptographic attestation external attack surface scan results zero-knowledge proof"; "signed attestation vulnerability scan sigstore in-toto predicate network scan 'exposure attestation'"; "OSCAL OR VEX OR CSAF OR in-toto external attack surface findings machine-readable"; "zkTLS… 'proof of patch' OR 'proof of remediation' vendor risk"; "'VEX' for network exposure… security.txt extension posture declaration"; "open standard cyber insurance underwriting… machine-readable security posture API"; "NIS2 DORA regulator machine-readable evidence external attack surface".
- I did not read the ACORD cyber standard itself, so cannot say whether it carries scan-level evidence.
- I did not check whether security-ratings vendors expose signed or machine-readable dispute/annotation records.
- VIA's commercial offering was not investigated.

---

## 5. Supply-chain / nth-party exposure propagation beyond ratings scores

### Takeaway
Nth-party work found is either empirical counting (how many downstream victims, how concentrated dependencies are) or vendor marketing about "cascading risk"; no model was found that maps a specific exposed vendor asset to a specific customer's risk.

### Cited Findings
- Cyentia/RiskRecon "Risk to the Nth-Party Degree" (2023) traced 50,000+ business relationships beyond the third-party tier — [Cyentia](https://www.cyentia.com/publication/risk-to-the-nth-party-degree/)
- Black Kite 2026 Third-Party Breach Report: 136 verified third-party breach events in 2025, 719 named victims, about 26,000 additional firms disclosed only in aggregate, average 5.28 downstream victims per event; among the 50 vendors most shared by the Forbes Global 2000, 70% carry unpatched known-exploited issues (vendor report) — [Black Kite report](https://blackkite.com/reports/third-party-breach-report-2026); [Black Kite blog](https://blackkite.com/blog/key-takeaways-from-the-2026-third-party-breach-report-200000-reasons-to-rethink-your-tprm-strategy)
- Black Kite frames propagation as concentration: how many of your vendors share a common nth party — [Black Kite cascading risk](https://blackkite.com/knowledge-centers/cascading-risk)
- Web-measurement baseline: third-party service dependencies of websites (2018) — [arXiv 1806.08420](https://arxiv.org/pdf/1806.08420)
- Software-package propagation research is active (dependency amplification across 10 ecosystems, Dec 2025; cross-level risk formula, July 2026) but concerns packages, not vendors' internet-facing assets — [arXiv 2512.14739](https://arxiv.org/html/2512.14739v1); [arXiv 2607.05894](https://arxiv.org/abs/2607.05894)
- A 2026 Panorays survey (via secondary article): 77% of CISOs see third-party risk as a major threat; 21% have tested crisis response plans — [HackerNoon](https://hackernoon.com/third-party-risks-in-2026-outlook-and-security-strategies)
- The FDD ZK memo proposes vendors proving presence/absence of a CVE from an SBOM without revealing inventory, for procurement and Log4j-style events — [FDD memo](https://www.fdd.org/wp-content/uploads/2026/07/fdd-memo-zero-knowledge-proofs.pdf)

### Inferences
- The propagation question customers actually have — "this vendor has an exposed, exploitable system; does it touch my data or my integration?" — requires knowing which vendor assets serve which customer. Outside-in data alone cannot answer it; it needs vendor cooperation, which is where privacy-preserving proofs (section 4) could supply the missing link.
- Ratings vendors own the distribution channel here; a newcomer would need a different data source (vendor-attested or customer-observed integration endpoints) rather than another score.

### Gaps
- No 2025–2026 internet-measurement paper inferring vendor→customer exposure propagation was found. Searches: "nth-party fourth-party risk propagation model vendor exposed asset customer risk graph 2025 paper startup"; "measuring third-party dependency risk propagation internet measurement paper 2025 2026… DNS SaaS dependencies graph"; "SecurityScorecard supply chain detection response Bitsight Black Kite 2026 asset-level vendor exposure 'blast radius'".
- Current SecurityScorecard and Bitsight supply-chain product capabilities were not retrieved, so I cannot rule out that one of them does asset-level mapping.

---

## 6. Economics-based approaches: attacker cost, exposure pricing, bug-bounty-linked ASM, insurance-linked scanning, remediation marketplaces

### Takeaway
Insurance-linked external scanning is established (Coalition, At-Bay) and bug-bounty platforms have absorbed ASM; attacker-cost modelling remains academic, and no pay-per-fix marketplace or published validation of external signals against claims was found.

### Cited Findings
**Attacker cost**
- Academic work: attack trees with repetition-dependent cumulative cost curves (KIT); adversary cost decomposed into time, finance and risk (Lancaster PhD, 2022); Stackelberg attacker–defender economics (Journal of Cybersecurity, 2024); simulation-based attack cost (WEIS 2024); quantitative model of AI uplift on attacker numbers, frequency and success (arXiv Dec 2025) — [KIT](https://publikationen.bibliothek.kit.edu/1000194155/183103692); [Lancaster thesis](https://eprints.lancs.ac.uk/172697/2/2022derbyshirephd.pdf); [J. Cybersecurity](https://academic.oup.com/cybersecurity/article/10/1/tyae019/7900094); [WEIS 2024](https://weis.utdallas.edu/files/2024/04/Sokol-et-al-WEIS-2024-dcb05051cd454be3.pdf); [arXiv 2512.08864](https://arxiv.org/html/2512.08864)
- An empirical cost datapoint: FORGE reports about USD 1.50 of model spend per CVE exploitation attempt at 67.8% success — [arXiv 2606.03453](https://arxiv.org/abs/2606.03453)

**Bug bounty and ASM**
- Bugcrowd has an EASM product (ex-Informer) and "Asset View"; it also acquired Mayhem Security and offers agentic pentesting ("Savant Pathseeker") — [MSSP Alert](https://www.msspalert.com/news/bugcrowd-launches-ai-connect-and-asset-view-to-accelerate-vulnerability-response-and-improve-attack-surface-coverage); [Bugcrowd](https://www.bugcrowd.com/products/bug-bounty/)
- Praetorian imports HackerOne program scopes as discovery seeds (changelog 13 Feb 2026) — [Praetorian changelog](https://portal.praetorian.com/changelog/hackerone-integration)
- Terra routes validated HackerOne/Bugcrowd findings into fix guidance, ticketing and retest (vendor blog) — [Terra](https://www.terra.security/blog/terra-bug-bounty-integrations)
- HackerOne H1 Remediation launched 29 July 2026 — [HackerOne press releases](https://www.hackerone.com/company/press-releases)

**Insurance**
- Allianz is passing management of its commercial cyber book to Coalition under a ten-year partnership and taking an equity stake — [The Stack](https://www.thestack.technology/allianz-hands-cyber-insurance-off-to-san-francisco-based-specialist-coalition/)
- At-Bay Stance Exposure Manager combines internal control data with At-Bay's external scans — [CSO Online](https://www.csoonline.com/article/3694088/cyber-insurer-launches-insursec-solution-to-help-smbs-improve-security-risk-management.html)
- Chaucer's Vanguard cyber offering includes continuous threat emulation from BreachBits (Oct 2025); Markel offers policyholders Upfort tooling (Feb 2026); Cytora partnered with VulnCheck for underwriting — [Insurance Journal](https://amp.insurancejournal.com/news/international/2025/10/06/842728.htm); [FinTech Global (Markel)](https://fintech.global/2026/02/20/markel-partners-with-upfort-to-strengthen-cyber-protection-for-us-firms/); [FinTech Global (Cytora)](https://fintech.global/?p=237478)
- A 2026 survey in the International Journal of Information Security argues continuous assurance findings could enable dynamic pricing but notes GDPR limits on sharing telemetry with insurers — [Kloukinas 2026](https://openaccess.city.ac.uk/id/eprint/38055/1/s10207-026-01275-5.pdf)
- Trade press asks whether cyber insurance needs a "telematics moment" — [Insurance Times](https://www.insurancetimes.co.uk/analysis/briefing-does-cyber-insurance-need-its-telematics-moment/1456016.article?adredir=1)
- Bitsight asserts mean time to patch and exposure decay predict loss (vendor claim) — [Bitsight blog](https://www.bitsight.com/blog/how-frontier-ai-is-reshaping-cyber-insurance-risk)

### Inferences
- Agent benchmarks now produce a measurable "cost to exploit" in dollars and minutes. Turning that into a per-asset prioritisation metric is technically within reach and was not found as a product claim.
- Insurers that already scan (Coalition, At-Bay) are vertically integrated; an independent vendor's opening is the insurers and brokers that are not, plus a neutral evidence format (links to section 4).

### Gaps
- No pay-per-fix or remediation marketplace was found. Search: "bug bounty attack surface management integration HackerOne Bugcrowd EASM 2026 'remediation marketplace' OR 'pay per fix'". The nearest hit, a "pay-for-impact" ASM pricing claim attributed to Criminal IP, came from a software-directory listing and is unverified.
- No explicit premium discount tied to continuous attack-surface monitoring was found. Search: "cyber warranty OR 'insurance-backed' exposure management vendor 2026 premium discount…".
- No peer-reviewed study validating security ratings or external scan signals against actual claims was found. Search: "dynamic cyber insurance pricing real-time attack surface telemetry research paper… predictive validity incidents claims study".

---

## 7. Pre-emptive / predictive approaches

### Takeaway
"Preemptive" is a Gartner-endorsed, already-commercial category (Silent Push, BforeAI, GreyNoise early warning, Doppel) and Gartner itself warns of rebranding; the residual open problem is prediction before registration, where only older academic work was found.

### Cited Findings
- Gartner (18 Sept 2025) projects preemptive cybersecurity will be 50% of IT security spending by 2030, up from under 5% in 2024, and named it a top strategic technology trend for 2026 — [Gartner press release](https://www.gartner.com/en/newsroom/press-releases/2025-09-18-gartner-says-that-in-the-age-of-genai-preemptive-capabilities-not-detection-and-response-are-the-future-of-cybersecurity); [Gartner article](https://www.gartner.com/en/articles/preemptive-cybersecurity-solutions)
- Silent Push sells "Indicators of Future Attack" from registration/hosting patterns; $10M Series B on 12 Sept 2025 — [Silent Push](https://www.silentpush.com/press-releases/series-b-funding-announcement/); [SecurityWeek](https://www.securityweek.com/silent-push-raises-10-million-for-preemptive-threat-intelligence-platform/amp/)
- BforeAI ("predictive attack intelligence") raised a $15M Series A (April 2024) and a $10M Series B, over $30M total — [SecurityWeek A](https://www.securityweek.com/predictive-security-startup-bforeai-raises-15-million/amp/); [SecurityWeek B](https://www.securityweek.com/bforeai-raises-10-million-for-predictive-attack-intelligence/amp/)
- Doppel raised a $150M Series D at $1.25B valuation on 15 Dec 2026 (DRP with automated takedowns, email security, human-risk; 300+ customers) — [SiliconANGLE](https://siliconangle.com/2026/12/15/doppel-raises-150m-at-1-25b-valuation-to-protect-people-and-ai-agents-from-phishing/); [SecurityWeek](https://securityweek.com/doppel-hits-1-25-billion-valuation-with-150-million-series-d-round)
- DomainLynx (2025): LLM-based squatting detection; 94.7% accuracy on 1,649 curated domains; 34,359 squatting domains found among 2.09M new domains in a month (detection after registration) — [arXiv 2410.02095](https://arxiv.org/html/2410.02095v3)
- PhishReplicant (2023): language model to find generated squatting domains similar to known phishing names, arguing collection before use is possible — [arXiv 2310.11763](https://ar5iv.labs.arxiv.org/html/2310.11763)
- IFIP Networking 2025 measurement of 2.3M potential typosquats — [IFIP paper](https://networking.ifip.org/2025/images/Net25_papers/1571125759.pdf)
- A patent covers LLM generation of visually/phonetically/semantically similar squatting candidates — [USPTO 12706951](https://image-ppubs.uspto.gov/dirsearch-public/print/downloadPdf/12706951)
- watchTowr positions as continuous automated red teaming for the external surface ($19M Series A) — [SecurityWeek](https://www.securityweek.com/attack-surface-management-startup-watchtowr-raises-19-million/)
- GreyNoise pre-disclosure surge research (see section 1) is the clearest quantified "pre-emptive" signal — [CyberScoop](https://cyberscoop.com/greynoise-traffic-surge-early-warning-system-network-edge-device-vulnerabilities/)

### Inferences
- Staging detection (post-registration, pre-use) is productised. True pre-registration prediction is harder to monetise because defensive registration does not scale; Netcraft's LLM-hallucinated-URL finding (section 3) gives a new, finite candidate list where it might.
- Entering "preemptive" as a label alone would be read as rebranding.

### Gaps
- Gartner's sample-vendor lists and its August/September 2026 notes (including a reported warning that vendors rebrand existing products as "preemptive") are paywalled; I saw them only as search-summary text and could not pin the exact document URL.
- Nothing was found on phishing-kit fingerprinting or C2-staging detection research from 2025–2026 specifically. Search: "predict typosquatting domain before registration generative model phishing kit fingerprinting pre-weaponization detection 2025 paper".
- No 2026 funding round for Silent Push or BforeAI was found.

---

## 8. Digital twins / simulation of the external footprint, and temporal ("time-travel") attack-surface history

### Takeaway
Digital twins are marketed for internal/hybrid attack-path simulation (XM Cyber) and Gartner published on "simulation twins" in March 2026; historical views exist as features in Censys, ZeroFox, NetSPI and Splunk. Neither a what-if simulator for the external footprint nor an evidence-grade, duration-aware exposure timeline was found as a product.

### Cited Findings
- XM Cyber builds a virtual model of systems, configurations and identities and now links EASM findings to it — [XM Cyber digital twin](https://xmcyber.com/platform/digital-twin/)
- Gartner published "Simulation Twins Will Separate the Competition in Exposure Management Services" on 10 March 2026 (title and date from search listing; page returned HTTP 403) — [Gartner document 7574133](https://www.gartner.com/en/documents/7574133)
- Averlon Precog scores infrastructure changes in pull requests for how they alter reachable services and attack surface before merge — [Averlon](https://www.averlon.ai/blog/averlon-precog-preventing-exposure-before-backlog)
- Microsoft Defender for Cloud computes internet exposure from control-plane configuration (post-deployment) — [Microsoft Learn](https://learn.microsoft.com/en-us/azure/defender-for-cloud/internet-exposure-analysis)
- Censys offers historical search of the internet as observed at a past point in time and point-to-point comparison — [Censys](https://censys.com/back-to-the-future-how-historical-data-can-enhance-your-cyber-defenses)
- ZeroFox asset inventory has a per-asset reverse-chronological History section; NetSPI ASM has a history view; Splunk ES entity attack-surface explorer has historical and current modes — [ZeroFox](https://www.zerofox.com/blog/7-ways-historical-data-improves-external-attack-surface-management-easm/); [NetSPI ASM](https://asm.netspi.com/guide/exploring/history/); [Splunk docs](https://help.splunk.com/en/splunk-enterprise-security-8/user-guide/8.9/analytics/exposure-analytics-dashboards/entity-analysis/visualize-the-entity-attack-surface)
- SurrealDB blog (15 July 2026) shows asset inventory as a graph with a `VERSION` clause for point-in-time queries (a database feature, not a security product) — [SurrealDB](https://surrealdb.com/blog/your-asset-inventory-is-a-graph-query-it-like-one.md)
- "The Dimension That Wasn't Measured" (Richard La Bella, 3 May 2026) argues tools ask what is exposed but not for how long, and names the missing measure the "exposure window"; no metric, standard or product is defined — [Exposure Window essay](https://exposurewindow.substack.com/p/the-dimension-that-wasnt-measured)

### Inferences
- History is a feature incumbents have; what is missing is treating duration as a first-class, standardised metric (exposure-window per finding) and making the timeline trustworthy enough for third parties. Combined with section 4, a signed, append-only exposure timeline is a distinct idea from "we keep history".
- An external-footprint what-if simulator (M&A target, new domain/SaaS, vendor onboarding) was not found, but Gartner coverage suggests service providers are heading towards simulation; expect competition.

### Gaps
- No vendor was found marketing temporal-graph "time-travel" queries over external exposure. Search: "historical attack surface 'time travel' temporal graph asset history query past state external exposure product".
- The Gartner simulation-twins note could not be read; its content is unknown.
- External-only digital twin search ("attack surface digital twin external footprint simulation") returned only XM Cyber and generic listicles.

---

## 9. Notable new open-source projects and seed/Series-A startups (2025–2026)

### Takeaway
Open-source traction in 2025–2026 went overwhelmingly to AI pentest agents and AI-infrastructure scanners, not to new ASM platforms; venture money went to agentic offensive security, reachability-based exposure prioritisation, agentic remediation, agentic-AI governance and DRP against impersonation.

### Cited Findings
**Open source**
- AI pentest agents: Strix, Shannon, PentAGI (tens of thousands of stars each by Nov 2026, secondary counts); CAI; ATLANTIS and OSS-CRS from AIxCC — [Stingrai comparison](https://www.stingrai.io/blog/open-source-ai-pentest-agents-compared-2026); [arXiv 2504.06017](https://arxiv.org/html/2504.06017v2); [Georgia Tech](https://www.cc.gatech.edu/news/where-are-they-now-team-atlanta-takes-ai-cybersecurity-beyond-competition)
- OpenHack open-sourced a locally run AI pentester — [Dealroom note](https://app.dealroom.co/news/note/openhack-open-sources-an-ai-pentester-that-runs-on-your-machine)
- AI attack-surface tools: AIMap (Bishop Fox, May 2026), Corvus (July 2026), mcpsweep, Cisco a2a-scanner — [Help Net Security](https://www.helpnetsecurity.com/2026/05/06/aimap-ai-attack-surface-discovery/); [arXiv 2608.00150](https://arxiv.org/abs/2608.00150); [PyPI](https://pypi.org/project/mcpsweep/); [Cisco](https://blogs.cisco.com/ai/securing-ai-agents-with-ciscos-open-source-a2a-scanner)
- Recon/ASM staples continue: BBOT (Black Lantern Security) describes itself as a recursive scanner for recon, bug bounties and ASM; ProjectDiscovery's Nuclei, Subfinder, httpx, Naabu remain open — [BBOT GitHub](https://github.com/blacklanternsecurity/bbot/); [ProjectDiscovery blog categories](https://projectdiscovery.io/blog/categories)
- Attribution research code: Borges (open source) — [Internet Society Pulse](https://pulse.internetsociety.org/en/blog/mapping-who-really-runs-the-internet-introducing-borges/)
- Black Hat USA 2026 Arsenal had a strong AI focus with offensive/OSINT tools as its core — [Help Net Security photos](https://www.helpnetsecurity.com/2026/08/06/black-hat-usa-2026-arsenal-photos/); [Decryption Digest preview](https://www.decryptiondigest.com/blog/black-hat-2026-arsenal-tools-to-watch)

**Startups (angle; round; date where known)**
- Astelia — reachability/attack-path prioritisation; $35M seed + A; Feb 2026 — [Index Ventures](https://www.indexventures.com/perspectives/astelia-raises-35m-to-turn-exposure-management-from-guesswork-into-ai-powered-precision/)
- A Security — autonomous offensive security + remediation; $37M; June 2026 — [FinTech Global](https://fintech.global/2026/06/09/a-securitys-37m-bet-on-stopping-weaponised-ai-threats/)
- Tenzai ($75M seed), Armadin ($189.9M), Novee ($51.5M), RemoteThreat ($7M) — AI pentesting / offensive operations — [SecurityWeek Tenzai](https://www.securityweek.com/tenzai-raises-75-million-in-seed-funding-to-build-ai-powered-pentesting-platform/amp/); [SecurityWeek Armadin](https://www.securityweek.com/kevin-mandias-armadin-launches-with-189-9-million-in-funding/amp/); [SecurityWeek Novee](https://www.securityweek.com/novee-emerges-from-stealth-with-51-5-million-in-funding/amp/); [SecurityWeek RemoteThreat](https://www.securityweek.com/remotethreat-launches-with-7-million-for-offensive-operations-platform/amp/)
- Dux — agentic exposure management "only what is exploitable"; $9M seed — [SecurityWeek](https://www.securityweek.com/dux-emerges-from-stealth-mode-with-9-million-in-funding/amp/)
- Reclaim Security — autonomous remediation; $20M Series A; March 2026 — [SiliconANGLE](https://siliconangle.com/2026/03/04/reclaim-security-armorcode-raise-funding-automate-exposure-management/)
- Tracebit — cloud canaries/deception; Series A; March 2026 — [The Next Web](https://thenextweb.com/news/tracebit-20m-series-a-cloud-deception-security)
- Silent Push — pre-emptive infrastructure intelligence; Series B Sept 2025 — [Silent Push](https://www.silentpush.com/press-releases/series-b-funding-announcement/)
- Doppel — AI-native DRP/social-engineering defence; Series D Dec 2026 — [SiliconANGLE](https://siliconangle.com/2026/12/15/doppel-raises-150m-at-1-25b-valuation-to-protect-people-and-ai-agents-from-phishing/)
- Geordie AI — agentic-AI security/governance; RSAC Innovation Sandbox winner 23 March 2026 — [RSAC](https://www.rsaconference.com/library/press-release/2026-isb-winner)
- ThreatMate — ASM for MSPs; $3.2M seed — [SecurityWeek](https://www.securityweek.com/threatmate-raises-3-2-million-for-attack-surface-management-platform/amp/)

### Inferences
- No newly launched 2025–2026 open-source project positioned as a full EASM/DRP platform with traction was found; the open-source ASM layer is still toolkits (BBOT, ProjectDiscovery, Amass) plus AI agents on top. An open-core platform that integrates them is a packaging opportunity, not a novel idea.
- None of the funded startups found is built on verifiable evidence, cross-organisation sharing, org-specific recon telemetry or attacker-cost metrics.

### Gaps
- No YC-batch or Crunchbase sweep was done; seed-stage companies without press coverage are invisible to this search.
- Dates for the Tenzai, Armadin, Novee, Dux and ThreatMate rounds were not confirmed.
- Black Hat Arsenal 2026's actual tool list was not retrieved.
- Search "open source attack surface management new project 2025 2026 GitHub launched…" returned only generic listicles.

---

## 10. Candidate whitespace areas (no shipped product or mature OSS found)

### Takeaway
Twelve candidates follow; the strongest are those where demand signals are documented but no artefact exists (W1 attested external exposure, W2 privacy-preserving cross-organisation exposure queries, W4 organisation-specific reconnaissance telemetry, W5 per-asset attack likelihood, W7 attacker-cost metric). Several others are thin or closing fast and are labelled so.

### Cited Findings
Each entry: what is missing; searches run; closest existing thing; honesty rating.

**W1. Signed, third-party-verifiable external-exposure attestations** (a portable artefact stating "scanner Y observed footprint F of organisation X at time T with findings/negative findings Z", logged in a transparency log, consumable by customers, insurers, regulators).
- Searches: "cryptographic attestation external attack surface scan results zero-knowledge proof vulnerability scan verifiable"; "signed attestation 'vulnerability scan' sigstore in-toto predicate network scan results 'exposure attestation'…"; "OSCAL OR VEX OR CSAF OR in-toto external attack surface findings machine-readable exposure evidence standard scan attestation".
- Closest: Cosign/in-toto vulnerability predicate, scoped to software artefacts — [Cosign spec](https://sources.debian.org/src/cosign/2.6.2-1/specs/COSIGN_VULN_ATTESTATION_SPEC.md); FedRAMP 20x machine-readable KSI evidence for cloud providers — [FedRAMP](https://www.fedramp.gov/2026/providers/20x/b/key-security-indicators/); FDD/VIA ZK pilot on internal scans — [FDD memo](https://www.fdd.org/wp-content/uploads/2026/07/fdd-memo-zero-knowledge-proofs.pdf); Strike Graph Trust Chain — [Help Net Security](https://www.helpnetsecurity.com/2026/07/15/product-showcase-strike-graph-trust-chain-tprm/)
- Rating: strong whitespace on evidence found; adoption risk is the main unknown.

**W2. Privacy-preserving cross-organisation exposure queries** (a sector, a supply chain or an insurer's book answers "who is exposed to X" without anyone disclosing inventories).
- Searches: "privacy-preserving sharing attack surface data between organisations supply chain federated exposure intelligence secure multiparty computation paper"; the ZK searches above.
- Closest: FDD/VIA pilot (three providers, 38 CVEs, several weeks of dedicated engineering, explicitly "not experimental" but not productised) — [FDD memo](https://www.fdd.org/wp-content/uploads/2026/07/fdd-memo-zero-knowledge-proofs.pdf); MIT LL MPC proposal — [DTIC](https://apps.dtic.mil/sti/pdfs/AD1033617.pdf); Leiden thesis — [thesis](https://theses.liacs.nl/pdf/2025-2026-CordovaNiewoldRRafael.pdf); cleartext alternative Shadowserver — [Shadowserver](https://www.shadowserver.org/what-we-do/network-reporting/)
- Rating: strong whitespace; one 2026 pilot, no product or OSS found.

**W3. "VEX for exposure"** (signed, machine-readable owner statements about externally visible findings — accepted risk, decoy, compensating control, not our asset — that raters, insurers and customers can consume and challenge).
- Searches: "'VEX' for network exposure OR 'exposure exchange' statement 'not exploitable' exposed asset machine-readable… 'security.txt' extension posture declaration".
- Closest: software VEX/CSAF — [MSRC](https://www.microsoft.com/en-us/msrc/blog/2025/10/toward-greater-transparency-machine-readable-vulnerability-exploitability-xchange-for-azure-linux); evidence that unexplained VEX claims are not trusted — [arXiv 2612.06042](https://arxiv.org/pdf/2612.06042)
- Rating: whitespace, but standards-shaped; value depends on W1.

**W4. Organisation-specific reconnaissance telemetry fused with the asset inventory** (canary subdomains/certificates/DNS/credentials seeded per customer, measuring who enumerates this organisation and which assets draw attention).
- Searches: "honeypot telemetry organisation-specific exposed assets attacker reconnaissance measurement paper IMC 2025"; "deception decoy assets external attack surface organisation-specific honeypot subdomain 'targeted reconnaissance' detection startup 2026"; "canary subdomain honeytoken 'attack surface' detect reconnaissance early warning decoy DNS records certificate transparency tripwire product open source"; "certificate transparency honeypot study…"; Team Cymru/GreyNoise queries.
- Closest: CT-honeypot papers — [IMC 2018](https://arxiv.org/pdf/1809.08325), [EuroS&P 2023](https://sites.cs.ucsb.edu/%7Evigna/publications/2023_EuroSP_Certified.pdf); Zscaler internet-facing decoys — [Zscaler](https://www.zscaler.com/products-and-solutions/deception-technology); GreyNoise global sensors, which by its own account miss targeted traffic — [GreyNoise](https://www.greynoise.io/blog/how-to-know-if-i-am-being-targeted); Team Cymru NetFlow — [Team Cymru](https://www.team-cymru.com/solutions/raw-netflow-threat-reconnaissance); practitioner guide to honeytoken subdomains — [Zeltser](https://zeltser.com/honeytokens-canarytokens-setup)
- Rating: partial whitespace — every component exists; the integrated ASM + deception + attention-scoring product was not found.

**W5. Per-asset, per-organisation attack-likelihood prediction** (calibrated probability that this exposed asset is attacked or compromised within N days, as opposed to CVE-level scores).
- Searches: "exploit prediction beyond EPSS 2025 2026 paper likelihood exploited LEV attacker targeting prediction"; "which exposed services do attackers target first… predicting attacker targeting newly exposed services 2025"; "Coalition Exploit Scoring System ESS VulnCheck… 'exposure-aware' prioritisation internet scan data 2026".
- Closest: EPSS v4, NIST LEV — [NIST](https://nvlpubs.nist.gov/nistpubs/CSWP/NIST.CSWP.41.pdf); Coalition ESS — [Coalition](https://www.coalitioninc.com/blog/security-labs/predicting-real-world-exploitation-with-coalition-ess); GreyNoise vendor-level surge signal — [CyberScoop](https://cyberscoop.com/greynoise-traffic-surge-early-warning-system-network-edge-device-vulnerabilities/); Unit 42 time-to-compromise by service — [Unit 42](https://unit42.paloaltonetworks.com/exposed-services-public-clouds/)
- Rating: whitespace in public research; insurers likely have private models (absence of public evidence only).

**W6. Asset-level supply-chain exposure propagation** (which specific vendor asset serves which customer, and what a vendor exposure means for that customer).
- Searches: listed in section 5 Gaps.
- Closest: concentration/cascading-risk analytics — [Black Kite](https://blackkite.com/knowledge-centers/cascading-risk); Cyentia/RiskRecon nth-party study — [Cyentia](https://www.cyentia.com/publication/risk-to-the-nth-party-degree/); SBOM-based ZK vendor proofs proposed, not built — [FDD memo](https://www.fdd.org/wp-content/uploads/2026/07/fdd-memo-zero-knowledge-proofs.pdf)
- Rating: whitespace, but incumbents' current capabilities were not verified.

**W7. Attacker-cost ("dollars and minutes to compromise") as the exposure metric**, measured by running attacker-grade agents against each asset.
- Searches: "attacker cost model economics exposure 'cost to attack' quantification attack surface paper 2025 OR 2026"; agent-benchmark searches.
- Closest: FORGE cost per CVE — [arXiv 2606.03453](https://arxiv.org/abs/2606.03453); cost-annotated attack trees — [KIT](https://publikationen.bibliothek.kit.edu/1000194155/183103692); autonomous pentest vendors that report findings, not cost — [XBOW](https://xbow.com/blog/we-ran-1060-autonomous-attacks)
- Rating: whitespace as a metric/product claim; easy for funded agentic-pentest vendors to add.

**W8. Open, neutral exposure-evidence feed for insurers, with published validation against claims.**
- Searches: "cyber insurance continuous external scanning underwriting Coalition Control At-Bay machine-readable evidence attestation insurer 2026"; "open standard cyber insurance underwriting data exchange machine-readable security posture API insurers 2026…"; "dynamic cyber insurance pricing… predictive validity incidents claims study"; "cyber warranty OR 'insurance-backed' exposure management vendor 2026 premium discount…".
- Closest: ACORD cyber data standards (Dec 2026) — [Insurance Edge](https://insurance-edge.net/2026/12/18/enhanced-data-standards-published-by-acord/); proprietary insurer scanning (At-Bay Stance) — [CSO Online](https://www.csoonline.com/article/3694088/cyber-insurer-launches-insursec-solution-to-help-smbs-improve-security-risk-management.html); survey noting GDPR limits and lack of validation — [Kloukinas 2026](https://openaccess.city.ac.uk/id/eprint/38055/1/s10207-026-01275-5.pdf)
- Rating: whitespace for an open format; go-to-market depends on carriers.

**W9. AI "answer and agent" surface for brand protection** (predicting hallucinated brand URLs and pre-empting them; detecting brand-impersonating agent cards/MCP servers).
- Searches: "LLM hallucinated login URLs brands Netcraft slopsquatting monitoring product…"; "monitor what AI chatbots say about your brand security phishing links 'AI search' impersonation detection vendor launches 2026…"; "A2A protocol agent card exposed internet scan security research 2026…"; "prompt injection exposure public website content 'agent-facing' attack surface scanning llms.txt…".
- Closest: Tracer Protect for ChatGPT (July 2025) — [Help Net Security](https://www.helpnetsecurity.com/2025/07/01/tracer-ai-combats-fraud-counterfeits-and-narrative-attacks-in-chatgpt/); BrandShield AI platforms protection — [BrandShield](https://www.brandshield.com/who-we-serve/use-case/ai-search-results/); Netcraft study — [Netcraft](https://www.netcraft.com/blog/large-language-models-are-falling-for-phishing-scams); A2A card census and spoofing risk — [paper summary](https://www.opentrain.ai/papers/we-have-all-the-cards-securing-agent-cards-at-the-operational-trust-boundary-of--arxiv-2611.18887/)
- Rating: partly occupied (chatbot-answer monitoring exists); agent-impersonation detection and hallucination-driven pre-registration were not found.

**W10. Evidence-grade exposure timeline with duration as a first-class metric** ("exposure window" per finding; answer "was this exposed on date D" with proof).
- Searches: "historical attack surface 'time travel' temporal graph asset history query past state external exposure product".
- Closest: Censys historical search — [Censys](https://censys.com/back-to-the-future-how-historical-data-can-enhance-your-cyber-defenses); ZeroFox asset history — [ZeroFox](https://www.zerofox.com/blog/7-ways-historical-data-improves-external-attack-surface-management-easm/); the "exposure window" essay stating the measure is missing — [essay](https://exposurewindow.substack.com/p/the-dimension-that-wasnt-measured)
- Rating: thin on its own (history is an incumbent feature); stronger if combined with W1.

**W11. What-if simulation of the external footprint before change** (M&A target, new domain or SaaS, vendor onboarding, DNS change).
- Searches: "attack surface digital twin external footprint simulation 'digital twin' exposure management 2026 vendor"; "predict internet exposure before deployment infrastructure-as-code 'external attack surface' shift-left pre-deployment exposure simulation what-if".
- Closest: Averlon Precog (cloud IaC pull requests) — [Averlon](https://www.averlon.ai/blog/averlon-precog-preventing-exposure-before-backlog); XM Cyber digital twin — [XM Cyber](https://xmcyber.com/platform/digital-twin/); Gartner simulation-twins note (unread) — [Gartner](https://www.gartner.com/en/documents/7574133)
- Rating: partly occupied; external-only twin not found.

**W12. Organisation-attributed shadow-AI and vibe-coded-app discovery** (apps employees built on third-party AI platforms, exposed agents and MCP servers, tied to a named enterprise).
- Searches: "exposed MCP servers internet scan 2026 exposed LLM endpoints Ollama vector databases AI attack surface"; "open source MCP server scanner internet discovery tool GitHub… shadow AI external discovery"; "scan internet exposed A2A agent cards… vibe-coded apps exposure scan Supabase Lovable".
- Closest: AIMap (OSS, not organisation-attributed) — [Help Net Security](https://www.helpnetsecurity.com/2026/05/06/aimap-ai-attack-surface-discovery/); Escape and RedAccess one-off scans — [Escape](https://escape.tech/blog/methodology-how-we-discovered-vulnerabilities-apps-built-with-vibe-coding/), [Axios](https://www.axios.com/2026/05/07/loveable-replit-vibe-coding-privacy); Censys/Rapid7 censuses — [Censys](https://censys.com/blog/mcp-servers-on-the-internet/)
- Rating: closing fast; incumbents' coverage unverified.

**Also searched and judged NOT whitespace**
- Autonomous pentest / exploit validation, reachability-based prioritisation, PR-based agentic remediation: crowded and heavily funded (section 2).
- Predictive attacker-infrastructure detection and automated takedown: Silent Push, BforeAI, Doppel (section 7).
- Internet-wide MCP/LLM endpoint scanning: multiple vendors and OSS tools (section 3).
- Pay-per-fix remediation marketplace: nothing found, but also no demand signal found; I would not treat absence here as opportunity without customer evidence.

### Inferences
- W1, W2, W3, W6, W8 and W10 are facets of one gap: exposure data today is unverifiable, unshareable and unstandardised between parties. A product thesis around "provable exposure state" could cover several of them with one core artefact; this grouping is my synthesis, not something a source proposes.
- W4, W5 and W7 are facets of a second gap: prioritisation uses global, CVE-level proxies rather than evidence about this organisation's assets (attention received, likelihood, attacker cost).
- The areas with the most 2026 funding (agentic pentest, remediation, AI governance) are the ones where a newcomer has least room; the whitespace candidates are comparatively unfunded, which is consistent with either real opportunity or weak near-term demand. The sources do not settle which.

### Gaps
- Absence claims rest on roughly 45 English-language web searches on one day; stealth startups, non-English markets, paywalled analyst notes (Gartner) and patents were not systematically covered.
- No customer-demand evidence (surveys, RFP language, budgets) was gathered for any whitespace item except the insurer/regulator signals cited in section 4.
- Incumbent roadmaps (Palo Alto, CrowdStrike, Tenable, Censys, Bitsight, SecurityScorecard, Coalition) were not reviewed; any of them may have unreleased or lightly marketed features overlapping W4–W6, W10–W12.
