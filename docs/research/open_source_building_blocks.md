# Open-source building blocks for an EASM + DRP platform (ShadowMap-class), state of the world 23 Dec 2026

Method note (applies to every table below): licence, star count, archive status, last default-branch commit and latest GitHub release were pulled live from the GitHub API on 2026-12-23; the repo link in each row is the source. "Licence" is the SPDX id GitHub detects; where GitHub returned "Other/NOASSERTION" I opened the LICENSE file and quote what it says. "rel" = latest GitHub release (tag @ date); "commit" = last commit on default branch. Stars are rounded. Anything I could not verify is listed under Gaps, not asserted. Licence shorthand used for a commercial SaaS: **permissive** (MIT/Apache/BSD/MPL-file-level) = safe to embed; **GPL** = fine to run as a separate process server-side, risky to link/distribute; **AGPL** = network-use copyleft, most legal teams treat as "do not modify/link without counsel"; **source-available** (BSL, SUL, custom EULA) = usually forbids exactly the competing-SaaS use case.

## 1. Asset discovery & subdomain enumeration

### Takeaway
This is the best-served layer in OSS: the ProjectDiscovery (PD) tools are MIT and released monthly, Amass is Apache-2.0 and alive again (v5.x), and BBOT is the most capable single engine but moved to AGPL-3.0 in Nov 2025. SpiderFoot (MIT) is effectively frozen since 2022–23.

### Cited Findings
| Project | Licence | Stars | Activity (as of 2026-12-23) | Backing | Notes |
|---|---|---|---|---|---|
| [subfinder](https://github.com/projectdiscovery/subfinder) | MIT | 15.1k | rel v2.17.0 @ 2026-10-08; commit 2026-12-23 | ProjectDiscovery | Passive source aggregator |
| [dnsx](https://github.com/projectdiscovery/dnsx) | MIT | 3.0k | rel v1.3.1 @ 2026-08-31 | ProjectDiscovery | DNS resolution/bruteforce |
| [uncover](https://github.com/projectdiscovery/uncover) | MIT | 3.1k | rel v1.2.1 @ 2026-05-20 | ProjectDiscovery | Wrapper over third-party search-engine APIs |
| [alterx](https://github.com/projectdiscovery/alterx) | MIT | 1.0k | rel v0.1.0 @ 2025-12-11 | ProjectDiscovery | Permutation generator |
| [asnmap](https://github.com/projectdiscovery/asnmap) | MIT | 1.2k | rel v1.2.0 @ 2026-10-26 | ProjectDiscovery | ASN → CIDR |
| [tlsx](https://github.com/projectdiscovery/tlsx) | MIT | 1.2k | rel v1.5.0 @ 2026-11-18 | ProjectDiscovery | TLS/SAN grabbing |
| [katana](https://github.com/projectdiscovery/katana) | MIT | 18.0k | rel v1.9.0 @ 2026-12-02 | ProjectDiscovery | Crawler |
| [cdncheck](https://github.com/projectdiscovery/cdncheck) | MIT | 1.0k | rel v1.4.0 @ 2026-11-01 | ProjectDiscovery | CDN/WAF/cloud attribution |
| [shuffledns](https://github.com/projectdiscovery/shuffledns) | **GPL-3.0** | 1.7k | rel v1.2.1 @ 2025-12-09 | ProjectDiscovery | massdns wrapper (hence GPL) |
| [Amass](https://github.com/owasp-amass/amass) | Apache-2.0 (LICENSE header: "Copyright 2017-2026 Jeff Foley… License: Apache2.0"; GitHub shows "Other") | 15.7k | rel v5.1.3 @ 2026-10-25 | OWASP flagship project | Graph/asset-DB based discovery |
| [BBOT](https://github.com/blacklanternsecurity/bbot) | **AGPL-3.0** | 11.7k | rel v3.1.1 @ 2026-12-17; commit 2026-12-22 | Black Lantern Security | Recursive, event-driven multi-module scanner |
| [reconFTW](https://github.com/six2dez/reconftw) | MIT | 8.5k | rel v4.1 @ 2026-03-07; commit 2026-10-29 | individual (six2dez) | Bash orchestrator of ~dozens of tools |
| [SpiderFoot](https://github.com/smicallef/spiderfoot) | MIT | 25.7k | rel v4.0 @ **2022-04-07**; last default-branch commit **2023-11-05**; 433 open issues | Intel 471 (acquired) | OSINT automation, 200+ modules |
| [theHarvester](https://github.com/laramies/theHarvester) | GPL-2.0 | 18.7k | rel 4.11.1 @ 2026-06-03 | individual | Email/host OSINT |
| [massdns](https://github.com/blechschmidt/massdns) | GPL-3.0 | 3.7k | rel v1.1.0 @ 2024-03-09; commit 2026-09-27 | individual | High-rate resolver |
| [puredns](https://github.com/d3mondev/puredns) | GPL-3.0 | 2.3k | rel v2.1.1 @ 2023-04-11; commit 2026-02-23 | individual | Wildcard-aware bruteforce |
| [Findomain](https://github.com/Findomain/Findomain) | GPL-3.0 | 3.9k | rel 11.0.0 @ 2026-11-13 | individual | |
| [assetfinder](https://github.com/tomnomnom/assetfinder) | MIT | 3.7k | no releases; last commit **2020-04-15** | individual | Dead but still widely scripted |
| [OneForAll](https://github.com/shmilylty/OneForAll) | GPL-3.0 | 10.2k | rel v0.4.5 @ 2022-07-10; commit 2026-12-02 | individual | |
| [gau](https://github.com/lc/gau) | MIT | 5.2k | rel v2.2.4 @ 2024-10-28 | individual | Archived-URL harvesting |
| [dnsgen](https://github.com/AlephNullSK/dnsgen) | MIT | 1.1k | last commit 2025-01-03 | individual | repo moved from ProjectAnte |

- BBOT's LICENSE file was replaced in a commit titled "agpl" on 2025-11-03 (the only prior LICENSE commit is "Create LICENSE", 2022-03-23) — [BBOT LICENSE history](https://github.com/blacklanternsecurity/bbot/commits/stable/LICENSE).
- BBOT 3.0 replaced the httpx subprocess with its own HTTP engine (blasthttp) and DNS engine (BlastDNS), added pydantic config validation, a unified findings/vulnerabilities model, DB and message-queue outputs, and removed modules including wappalyzer — [Black Lantern blog](https://blog.blacklanternsecurity.com/p/bbot-30); [3.0 breaking changes](https://raw.githubusercontent.com/blacklanternsecurity/bbot/stable/docs/migration/3.0_breaking_changes.md).
- SpiderFoot was acquired by Intel 471 (announced 2 Nov 2022); founder joined as VP Attack Surface Technology; the commercial "SpiderFoot HX" is the paid tier — [Intel 471](https://intel471.com/blog/intel-471-acquires-spiderfoot); [SpiderFoot README](https://github.com/smicallef/spiderfoot).
- A community fork "spiderfoot-ng" exists on PyPI "focused on keeping the project alive with up-to-date dependencies" — [PyPI](https://pypi.org/project/spiderfoot-ng/).
- Amass README: "performs network mapping of attack surfaces and external asset discovery using open source information gathering and active reconnaissance techniques" and carries the OWASP flagship badge — [Amass README](https://github.com/owasp-amass/amass).

### Inferences
- A permissive-only discovery stack is feasible: subfinder + dnsx + alterx + asnmap + tlsx + katana + cdncheck (all MIT) + Amass (Apache-2.0). The GPL pieces (massdns/shuffledns/puredns) are only needed for very high-rate brute forcing and can be run as isolated subprocesses.
- BBOT is technically the strongest single recursive engine, but its Nov-2025 AGPL switch means a commercial SaaS should either call it unmodified as a separate service (and get legal sign-off) or re-implement the recursion idea on the MIT tools.
- Much of "discovery quality" comes from paid/passive data sources (the tools are API aggregators), not from the tools themselves; uncover in particular is only a client for third-party search engines.

### Gaps
- Previous BBOT licence (I recall GPL-3.0) was not re-verified from the old LICENSE blob; only the 2025-11-03 "agpl" commit was observed.
- No verified list of commercial EASM vendors that embed subfinder/Amass/BBOT was found.
- No OSS source of historical WHOIS / passive DNS / reverse-WHOIS data was identified in this session (these remain commercial data feeds).

## 2. Port / service / technology fingerprinting and internet-wide scan data

### Takeaway
Scanning engines are plentiful and healthy (naabu MIT, zmap/zgrab2/zdns Apache-2.0, httpx MIT), but the two classics carry commercial-use traps (Nmap's NPSL, masscan's AGPL), Wappalyzer's fingerprint DB went private in Aug 2023, and there is no open internet-wide scan dataset any more (Rapid7 Sonar restricted since Feb 2022).

### Cited Findings
| Project | Licence | Stars | Activity | Backing | Notes |
|---|---|---|---|---|---|
| [naabu](https://github.com/projectdiscovery/naabu) | MIT | 6.5k | rel v2.8.0 @ 2026-12-02 | ProjectDiscovery | SYN/CONNECT port scanner |
| [httpx](https://github.com/projectdiscovery/httpx) | MIT | 10.8k | rel v1.13.1 @ 2026-12-07 | ProjectDiscovery | HTTP probing + tech detect |
| [wappalyzergo](https://github.com/projectdiscovery/wappalyzergo) | MIT | 1.1k | rel v0.3.15 @ 2026-12-20 | ProjectDiscovery | Go tech-detection library |
| [webappanalyzer](https://github.com/enthec/webappanalyzer) | GPL-3.0 | 636 | commit 2026-12-23 | Enthec | Community continuation of Wappalyzer fingerprints |
| [nmap](https://github.com/nmap/nmap) | **Nmap Public Source License v0.95** (not OSI; LICENSE: "Companies wishing to use or incorporate Covered Software within their own…" products are pointed to OEM licensing) | 14.3k | commit 2026-12-21 | Nmap Software LLC | See [npsl](https://nmap.org/npsl/) |
| [masscan](https://github.com/robertdavidgraham/masscan) | **AGPL-3.0** | 26.2k | rel 1.3.2 @ 2021-01-31; commit 2026-10-05 | individual | |
| [zmap](https://github.com/zmap/zmap) | Apache-2.0 | 6.5k | rel v4.4.0 @ 2026-05-29 | ZMap Project (academic) | Internet-wide single-packet scanner |
| [zgrab2](https://github.com/zmap/zgrab2) | Apache-2.0, with forked Go stdlib/BoringSSL files under ISC (per LICENSE) | 2.2k | rel v1.0.0 @ 2025-12-04; commit 2026-12-21 | ZMap Project | Application-layer banner grabber |
| [zdns](https://github.com/zmap/zdns) | Apache-2.0 | 1.2k | rel v2.1.1 @ 2026-05-28 | ZMap Project | |
| [fingerprintx](https://github.com/praetorian-inc/fingerprintx) | Apache-2.0 | 756 | **ARCHIVED 2026-04-24**; rel v1.1.19 @ 2026-01-01 | Praetorian | Service fingerprinting |
| [nerva](https://github.com/praetorian-inc/nerva) | Apache-2.0 | 402 | rel v1.94.7 @ 2026-12-21 | Praetorian | "service fingerprinting… 170+ network protocols across TCP, UDP, and SCTP", designed to run after naabu |
| [RustScan](https://github.com/bee-san/RustScan) | GPL-3.0 | 21.0k | rel 2.4.1 @ 2025-02-23; commit 2026-12-23 | individual | repo now under bee-san |
| [gowitness](https://github.com/sensepost/gowitness) | GPL-3.0 | 4.6k | rel 3.2.2 @ 2026-10-11 | SensePost/Orange | Screenshots |
| [EyeWitness](https://github.com/RedSiege/EyeWitness) | GPL-3.0 | 5.9k | rel 2023-05-25; commit 2026-12-07 | Red Siege | Screenshots |
| [WhatWeb](https://github.com/urbanadventurer/WhatWeb) | GPL-2.0 | 7.1k | rel v0.6.4 @ 2026-04-02 | individual | |
| [IVRE](https://github.com/ivre/ivre) | GPL-3.0 | 4.2k | rel v0.9.21 @ 2024-09-25; commit 2026-12-22 | community | Self-hosted "own Shodan" recon framework |
| [l9explore](https://github.com/LeakIX/l9explore) | MIT | 128 | **ARCHIVED 2025-09-04** | LeakIX | |

- enthec/webappanalyzer describes itself as a continuation of "the iconic Wappalyzer that went private in August 2023" and its maintainers state they are "committed not to set this repo private" — [enthec/webappanalyzer](https://github.com/enthec/webappanalyzer).
- HTTP Archive maintains its own fork from the last open-source Wappalyzer version for its monthly crawl — [HTTPArchive/wappalyzer](https://www.github.com/HTTPArchive/wappalyzer/issues/21).
- Rapid7 ended anonymous free access to Project Sonar data on 10 Feb 2022; access is now via academic application, commercial licensing or for Rapid7 customers — [Rapid7 blog](https://www.rapid7.com/blog/post/2022/02/10/evolving-how-we-share-rapid7-research-data-2/); [Open Data about](https://opendata.rapid7.com/about).
- Praetorian's brutus README describes "native nerva/naabu pipeline integration", i.e. nerva is positioned as the fingerprinting stage in a naabu → nerva chain — [brutus](https://github.com/praetorian-inc/brutus).

### Inferences
- A permissive scan chain exists: zmap or naabu (discovery) → nerva or zgrab2 (service ID) → httpx + wappalyzergo (web tech). Nmap and masscan should be avoided or OEM-licensed in a commercial product.
- nerva appears to be the successor to the archived fingerprintx (same vendor, same function, fingerprintx archived Apr 2026), but I found no explicit deprecation notice in the fingerprintx README.
- Technology fingerprints are a licensing split: wappalyzergo code is MIT, while the actively curated community fingerprint set (enthec) is GPL-3.0.
- "Internet-wide scan data" is now a build-or-buy decision: you can run zmap/zgrab2 yourself, but there is no free bulk dataset comparable to Shodan/Censys.

### Gaps
- Shodan/Censys/Netlas/FOFA terms for resale inside a SaaS were not researched.
- Whether wappalyzergo's bundled fingerprint data derives from the GPL enthec set (which could carry GPL obligations for the data) was not verified.
- No maintained OSS equivalent of JARM/favicon-hash clustering at dataset scale was checked.

## 3. Vulnerability & misconfiguration scanning

### Takeaway
Nuclei + nuclei-templates (both MIT, ~34k and ~13.6k stars, templates released monthly) is the de-facto external-scanning core and is permissively licensed; Greenbone/OpenVAS is copyleft and its free feed deliberately excludes enterprise-product tests. Trivy's March 2026 supply-chain compromise is a reminder that scanner dependencies must be pinned and verified.

### Cited Findings
| Project | Licence | Stars | Activity | Backing | Notes |
|---|---|---|---|---|---|
| [nuclei](https://github.com/projectdiscovery/nuclei) | MIT | 34.0k | rel v3.11.1 @ 2026-08-08; commit 2026-12-22 | ProjectDiscovery | YAML-template scanner |
| [nuclei-templates](https://github.com/projectdiscovery/nuclei-templates) | MIT | 13.6k | rel v10.5.4 @ 2026-12-04; commit 2026-12-23 | ProjectDiscovery + community | |
| [interactsh](https://github.com/projectdiscovery/interactsh) | MIT | 4.7k | rel v1.4.1 @ 2026-09-30 | ProjectDiscovery | OOB interaction server |
| [openvas-scanner](https://github.com/greenbone/openvas-scanner) | GPL-2.0 | 5.0k | rel v23.54.2 @ 2026-12-22 | Greenbone | |
| [gvmd](https://github.com/greenbone/gvmd) | AGPL-3.0 | 387 | rel v26.48.0 @ 2026-12-21 | Greenbone | Manager daemon |
| [ZAP](https://github.com/zaproxy/zaproxy) | Apache-2.0 | 16.6k | rel v2.17.1 @ 2026-11-29 | ZAP project | DAST |
| [osv-scanner](https://github.com/google/osv-scanner) | Apache-2.0 | 11.9k | rel v2.8.1 @ 2026-12-22 | Google | Dependency vulns (OSV) |
| [trivy](https://github.com/aquasecurity/trivy) | Apache-2.0 | 41.3k | rel v0.77.0 @ 2026-12-01 | Aqua Security | Container/IaC/SBOM scanner |
| [grype](https://github.com/anchore/grype) | Apache-2.0 | 13.5k | rel v0.124.0 @ 2026-12-17 | Anchore | |
| [testssl.sh](https://github.com/testssl/testssl.sh) | GPL-2.0 | 9.3k | rel v3.2.5 @ 2026-11-04 | community | TLS config |
| [sslyze](https://github.com/nabla-c0d3/sslyze) | **AGPL-3.0** | 3.8k | rel 7.0.1 @ 2026-12-06 | individual | |
| [sslscan](https://github.com/rbsec/sslscan) | GPL-3.0 | 2.6k | rel 2.2.5 @ 2026-12-17 | individual | |
| [ssh-audit](https://github.com/jtesta/ssh-audit) | MIT | 4.4k | rel v3.9.0 @ 2026-07-04 | individual | |
| [tsunami](https://github.com/google/tsunami-security-scanner) | Apache-2.0 | 8.6k | rel v0.2.0 @ 2026-02-19 | Google | Plugin-based, low-FP |
| [Nettacker](https://github.com/OWASP/Nettacker) | Apache-2.0 | 5.8k | rel 0.4.1 @ 2026-08-24 | OWASP | |
| [afrog](https://github.com/zan8in/afrog) | MIT | 4.5k | rel v3.5.12 @ 2026-11-24 | individual | Nuclei-like PoC scanner |
| [nikto](https://github.com/sullo/nikto) | GPL for code, but COPYING states "Database files are NOT licensed under the GPL and may only be distributed as part of the official Nikto package" | 10.9k | rel 2.6.1 @ 2026-07-31 | individual | Commercial-embedding trap |
| [wpscan](https://github.com/wpscanteam/wpscan) | **WPScan Public Source License** — "Cases that include commercialization of WPScan require a commercial, non-free license" | 9.9k | rel v4.2.1 @ 2026-11-19 | WPScan/Automattic | Source-available |
| [sqlmap](https://github.com/sqlmapproject/sqlmap) | GPL (LICENSE: GPL text appended; GitHub "Other") | 39.3k | rel 1.10 @ 2026-01-01 | individuals | |
| [dalfox](https://github.com/hahwul/dalfox) | MIT | 5.5k | rel v3.3.0 @ 2026-11-08 | individual | XSS |
| [ffuf](https://github.com/ffuf/ffuf) | MIT | 17.3k | rel v2.3.0 @ 2026-09-09 | individual | Content discovery |
| [subjack](https://github.com/haccer/subjack) | MIT | 2.1k | rel v3.1.0 @ 2026-10-12 | individual | Subdomain takeover |
| [dnsReaper](https://github.com/punk-security/dnsReaper) | AGPL-3.0 | 2.2k | rel 2.0.3 @ 2025-10-06 | Punk Security | Takeover |
| [subzy](https://github.com/PentestPad/subzy) | GPL-2.0 | 1.6k | last commit 2024-09-10 | PentestPad | Takeover, stale |
| [can-i-take-over-xyz](https://github.com/EdOverflow/can-i-take-over-xyz) | CC-BY-4.0 | 5.9k | commit 2026-12-12 | community | Takeover fingerprint knowledge base |
| [misconfig-mapper](https://github.com/intigriti/misconfig-mapper) | MIT | 915 | rel v1.19.0 @ 2026-10-28 | Intigriti | SaaS misconfig checks |
| [vuls](https://github.com/future-architect/vuls) | GPL-3.0 | 12.4k | rel v0.43.0 @ 2026-11-17 | Future Corp | Agentless host scanning |

- Trivy incident: on 19 Mar 2026 an attacker with leftover credentials published a malicious Trivy v0.69.4 and force-pushed 76 of 77 `trivy-action` tags and all 7 `setup-trivy` tags to credential-stealing code (exposure ≈12 h); malicious v0.69.5/0.69.6 Docker Hub images followed on 22 Mar; tracked as CVE-2026-33634, attributed to "TeamPCP" — [GitHub advisory GHSA-69fq-xp46-6x23](https://github.com/aquasecurity/trivy/security/advisories/GHSA-69fq-xp46-6x23); [Aqua](https://www.aquasec.com/blog/trivy-supply-chain-attack-what-you-need-to-know/); [Wiz](https://wiz.io/blog/trivy-compromised-teampcp-supply-chain-attack). Tag counts differ slightly by source (Snyk/BleepingComputer say 75 of 76) — [Snyk](https://snyk.io/articles/trivy-github-actions-supply-chain-compromise/).
- Greenbone: the Enterprise Feed is a superset of the Community Feed; Greenbone's self-developed vulnerability tests go only into the Enterprise Feed, and the Community Feed is now published daily but "excluding vulnerability tests for enterprise products"; the Enterprise Feed has its own licence — [Greenbone feed comparison](https://www.greenbone.net/en/feed-comparison/).
- A Greenbone forum thread reports a notice that "only 40% of vulnerabilities are included in free community edition" (user-reported, not an official figure) — [Greenbone forum](https://forum.greenbone.net/t/after-kali-update-received-notification-that-only-40-of-vulnerabilities-are-included-in-free-community-edition/21160).
- reNgine 3.0 uses nuclei and dalfox for DAST fuzzing and interactsh for out-of-band checks, an example of a platform embedding these MIT tools — [reNgine v3.0.0 notes](https://newreleases.io/project/github/yogeshojha/rengine/release/v3.0.0).

### Inferences
- For an external (unauthenticated) scanner, nuclei + nuclei-templates + interactsh + testssl.sh/ssh-audit + a takeover checker (subjack, MIT) covers most of what EASM vendors show as "issues"; all but testssl.sh are permissive.
- OpenVAS adds authenticated/network-depth checks but brings GPL/AGPL plus a feed whose best content is commercially licensed; it is better treated as an optional connector than a core dependency.
- Nikto and WPScan cannot be embedded in a commercial product without a separate licence (data-file and commercialisation clauses respectively).
- The Trivy compromise means any platform that auto-updates scanners/templates needs signature verification, SHA pinning and a quarantine stage for template updates.

### Gaps
- I searched for and did not find a reliable public list of commercial products that embed nuclei; the commonly-repeated claim that many EASM vendors use it is unverified here.
- ZAP's current sponsor/governance (I recall a move to Checkmarx in 2024) was not verified this session.
- Detection quality (false-positive rate) of nuclei community templates vs commercial scanners: no neutral 2025–26 benchmark found.

## 4. Cloud exposure & cloud asset inventory

### Takeaway
Prowler (Apache-2.0, 15.5k stars, bi-weekly releases) and Cartography (Apache-2.0, now under the `cartography-cncf` org) are the strongest permissive foundations; ScoutSuite is stale since May 2024, Steampipe/Powerpipe are AGPL-3.0, and CloudQuery moved key plugins to closed/premium in 2024.

### Cited Findings
| Project | Licence | Stars | Activity | Backing | Notes |
|---|---|---|---|---|---|
| [Prowler](https://github.com/prowler-cloud/prowler) | Apache-2.0 | 15.5k | rel 5.55.0 @ 2026-12-11 | Prowler Inc. | Multi-cloud CSPM checks |
| [ScoutSuite](https://github.com/nccgroup/ScoutSuite) | GPL-2.0 | 7.9k | rel 5.14.0 @ **2024-05-10** (also last commit) | NCC Group | Stale |
| [CloudQuery](https://github.com/cloudquery/cloudquery) | MPL-2.0 (repo) | 6.6k | daily plugin releases | CloudQuery Inc. | Open-core; premium plugins closed |
| [Steampipe](https://github.com/turbot/steampipe) | **AGPL-3.0** | 8.0k | rel v2.6.0 @ 2026-12-08 | Turbot | SQL over cloud APIs |
| [Powerpipe](https://github.com/turbot/powerpipe) | **AGPL-3.0** | 528 | rel v1.9.4 @ 2026-12-22 | Turbot | Benchmarks/dashboards |
| [Cartography](https://github.com/cartography-cncf/cartography) | Apache-2.0 | 4.2k | rel 0.146.0 @ 2026-12-21 | CNCF org (ex-Lyft) | Asset graph into Neo4j |
| [cloudlist](https://github.com/projectdiscovery/cloudlist) | MIT | 1.1k | rel v1.5.1 @ 2026-10-27 | ProjectDiscovery | Lists public assets from cloud accounts |
| [Cloud Custodian](https://github.com/cloud-custodian/cloud-custodian) | Apache-2.0 | 6.1k | rel 0.9.53.0 @ 2026-10-01 | CNCF | Policy engine |
| [CloudSploit](https://github.com/aquasecurity/cloudsploit) | GPL-3.0 | 3.8k | rel v3.9.0 @ 2024-09-24; commit 2026-12-22 | Aqua | |
| [Fix Inventory](https://github.com/someengineering/fixinventory) | Apache-2.0 | 2.1k | rel 4.2.0 @ 2024-12-05; commit 2026-12-11 | Some Engineering | Graph inventory |
| [S3Scanner](https://github.com/sa7mon/S3Scanner) | MIT | 3.2k | rel v3.1.1 @ 2024-09-17; commit 2026-07-14 | individual | Open-bucket checks |
| [cloud_enum](https://github.com/initstring/cloud_enum) | MIT | 2.2k | rel 0.9 @ 2026-10-04 | individual | Unauthenticated multi-cloud resource guessing |
| [BucketLoot](https://github.com/redhuntlabs/BucketLoot) | MIT | 447 | commit 2025-12-30 | RedHunt Labs | Bucket content inspection |
| [bucket-stream](https://github.com/eth0izzle/bucket-stream) | MIT | 1.8k | commit 2025-02-28 | individual | CT-log-driven bucket finder |
| [cloudfox](https://github.com/BishopFox/cloudfox) | MIT | 2.7k | rel v2.0.5 @ 2026-05-26 | Bishop Fox | Attack-path enumeration |
| [aurelian](https://github.com/praetorian-inc/aurelian) | Apache-2.0 | 74 | rel v1.0.6 @ 2026-11-30 | Praetorian | "Open-source cloud security reconnaissance framework" |
| [ThreatMapper](https://github.com/deepfence/ThreatMapper) | Apache-2.0 | 5.3k | rel v2.5.8 @ 2026-03-07 | Deepfence | CNAPP |
| [OpenClarity](https://github.com/openclarity/openclarity) | Apache-2.0 | 1.5k | **ARCHIVED 2026-05-29** | (ex-Cisco) | |
| [CloudMapper](https://github.com/duo-labs/cloudmapper) | BSD-3-Clause | 6.3k | last commit 2023-11-30 | Duo | Stale |
| [checkov](https://github.com/bridgecrewio/checkov) / [KICS](https://github.com/Checkmarx/kics) | Apache-2.0 / Apache-2.0 | 9.2k / 2.8k | rel 2026-12 | Palo Alto / Checkmarx | IaC (adjacent) |

- CloudQuery in 2024 moved several source plugins to premium/closed source (e.g. PostgreSQL, MySQL, OracleDB sources removed from the main repo), and made AWS/GCP/Azure "open core" with premium tables living in a private fork; the CLI requires login for premium plugins; SDKs stay MPL — [CloudQuery: premium plugins](https://www.cloudquery.io/blog/announcing-premium-plugins); [open-core plugins](https://www.cloudquery.io/blog/announcing-open-core-plugins); [free plugins moving to paid](https://www.cloudquery.io/blog/cloudquery-official-free-plugins-moving-to-paid).
- A pre-premium fork of CloudQuery is kept on Codeberg — [codeberg.org/mosen/cloudquery](https://codeberg.org/mosen/cloudquery).

### Inferences
- Two distinct jobs exist: (a) *outside-in* cloud exposure (cloud_enum, S3Scanner, cdncheck, bucket-stream — all MIT, unauthenticated) and (b) *inside-out* inventory with customer credentials (Prowler, Cartography, cloudlist). An EASM product needs (a) by default and (b) as an optional connector that turns "unknown asset" into "known owner".
- Prowler + Cartography + cloudlist gives a fully permissive connector layer; avoid Steampipe (AGPL) and ScoutSuite (stale GPL-2.0) as embedded components.

### Gaps
- Current list of which CloudQuery tables are premium vs open in Dec 2026 was not checked (pricing pages say terms have changed since the 2024 posts).
- No OSS tool found that continuously attributes arbitrary public cloud IPs/buckets to an organisation without credentials beyond name-guessing.

## 5. Brand protection: typosquat / phishing domains, CT monitoring, fake apps, social impersonation

### Takeaway
Domain-permutation and CT-stream tooling exists and is permissive (dnstwist Apache-2.0, certstream-server-go MIT, certspotter MPL-2.0), but the classic projects are ageing and the CT ecosystem's move to static/tiled logs in 2025–26 broke older monitors. Fake-mobile-app detection, continuous social-impersonation monitoring and takedown have no real OSS option.

### Cited Findings
| Project | Licence | Stars | Activity | Backing | Notes |
|---|---|---|---|---|---|
| [dnstwist](https://github.com/elceef/dnstwist) | Apache-2.0 | 5.8k | rel 20250130 @ 2025-01-30; last commit **2025-04-15** | individual | Permutation + fuzzy-hash page similarity |
| [openSquat](https://github.com/atenreiro/opensquat) | GPL-3.0 | 996 | commit 2026-10-27 | individual | Newly-registered-domain squat detection |
| [ail-typo-squatting](https://github.com/typosquatter/ail-typo-squatting) | BSD-2-Clause | 108 | rel v2.7.4 @ 2023-12-01; commit 2025-04-30 | AIL/CIRCL ecosystem | Permutation library |
| [certstream-server (CaliDog)](https://github.com/CaliDog/certstream-server) | MIT | 368 | no releases; last commit 2025-09-04 | Cali Dog | Original CT firehose (Elixir) |
| [certstream-server-go](https://github.com/d-Rickyy-b/certstream-server-go) | MIT | 247 | rel v1.10.2 @ 2026-12-08 | individual | "drop-in replacement"; release notes reference "tiled logs" and Kafka/NSQ output |
| [certspotter](https://github.com/SSLMate/certspotter) | MPL-2.0 | 1.2k | commit 2026-12-12 | SSLMate | CT monitor; changelog: "Add support for static-ct-api logs, the next generation of CT logs" |
| [Sunlight](https://github.com/FiloSottile/sunlight) | ISC | 331 | rel v0.11.0 @ 2026-11-30 | F. Valsorda / Geomys | Static-CT log implementation |
| [phishing_catcher](https://github.com/x0rz/phishing_catcher) | GPL-3.0 | 1.8k | last commit **2020-12-08** | individual | Dead |
| [Lookyloo](https://github.com/Lookyloo/lookyloo) | BSD-3-Clause (LICENSE text; © CIRCL) | 805 | rel v1.43.2 @ 2026-11-27 | CIRCL | Self-hosted urlscan-like capture/analysis |
| [lacus](https://github.com/ail-project/lacus) | BSD-3-Clause | 131 | rel v1.28.2 @ 2026-12-08 | CIRCL/AIL | Capture service (Playwright) |
| [IOK](https://github.com/phish-report/IOK) | ODbL-1.0 | 196 | last commit 2025-04-24 | phish.report | Phishing-kit indicator rules |
| [miteru](https://github.com/ninoseki/miteru) | MIT | 227 | rel v3.1.0 @ 2025-06-08 | individual | Phishing-kit hunter |
| [Phishpedia](https://github.com/lindsey98/Phishpedia) | CC0-1.0 | 360 | last commit 2025-07-26 | academic | Logo-based visual phishing detection |
| [sherlock](https://github.com/sherlock-project/sherlock) | MIT | 124k | rel v0.16.2 @ 2026-09-08 | community | Username lookup across sites |
| [maigret](https://github.com/soxoj/maigret) | MIT | 42.2k | rel v0.6.7 @ 2026-11-21 | individual | Username lookup |
| [social-analyzer](https://github.com/qeeqbox/social-analyzer) | AGPL-3.0 | 24.8k | commit 2026-11-08 | Qeeqbox | Profile finder |
| [MobSF](https://github.com/MobSF/Mobile-Security-Framework-MobSF) | GPL-3.0 | 22.6k | rel v4.7.1 @ 2026-12-07 | community | Mobile app *analysis* (not store monitoring) |
| [google-play-scraper](https://github.com/facundoolano/google-play-scraper) | MIT | 3.0k | commit 2026-12-20 | individual | Store metadata scraping building block |

- Let's Encrypt announced end-of-life for its RFC 6962 CT logs (originally read-only 30 Nov 2025, shutdown 28 Feb 2026; dates later revised), citing log cloud costs "approaching seven figures"; replacement static-CT logs keep the submission API but have a "quite different" tile-based read API, and "monitors will need client software that's compatible with the new API" — [Let's Encrypt](https://letsencrypt.org/2025/08/14/rfc-6962-logs-eol.html); [ct-policy list](https://groups.google.com/a/chromium.org/g/ct-policy/c/GNfCxbTjIjQ).
- A web search for open-source fake-mobile-app / rogue-app-store monitoring returned only commercial offerings (Netcraft, Fortra, Appknox Storeknox, CloudSEK, Cyble); no OSS project surfaced — e.g. [Netcraft](https://www.netcraft.com/guide/guide-to-detecting-and-disrupting-fake-apps); [Appknox](https://www.appknox.com/resources/guides/how-to-detect-brand-abuse-on-the-android-play-store-a-guide).
- CloudSEK's Sept 2026 comparison table lists open-source ASM coverage as "Mostly EASM (domains, services, code)" while commercial platforms add DRP, threat intel and third-party risk — [CloudSEK](https://www.cloudsek.com/knowledge-base/open-source-attack-surface-management) (vendor source).

### Inferences
- A workable permissive brand pipeline: certstream-server-go or certspotter (CT firehose incl. static logs) → permutation match (dnstwist / ail-typo-squatting) → capture with Lookyloo/lacus → visual/logo similarity (Phishpedia-style model) → phishing-kit rules (IOK/miteru). None of it is turnkey; the scoring, dedup and analyst workflow must be built.
- Any design that still depends on the CaliDog server or the old public certstream endpoint is fragile after the RFC 6962 → static-CT transition; certstream-server-go and certspotter have adapted.
- dnstwist's last release (Jan 2025) and commit (Apr 2025) suggest maintenance-mode; it still works because the algorithms are stable, but new TLD/IDN tricks need in-house upkeep.
- Username tools (sherlock/maigret) answer "does handle X exist on site Y", not "is this account impersonating my brand/executive"; impersonation scoring is unsolved in OSS.

### Gaps
- No OSS found for: app-store clone monitoring, automated takedown submission/tracking, paid-ad/SEO-poisoning brand abuse, or social-platform impersonation monitoring at scale (platform API restrictions are the real barrier; not researched in depth).
- Free bulk newly-registered-domain feeds (zone-file access, NRD lists) and their licences were not researched.
- Whether the public CaliDog certstream endpoint is still operating in Dec 2026 was not verified.

## 6. Secrets and code-leak detection

### Takeaway
Detection engines are mature and mostly permissive, but 2026 reshuffled the field: Gitleaks' creator launched Betterleaks (MIT) in March 2026, Praetorian retired Nosey Parker for Titus (Apache-2.0) in April 2026, and TruffleHog remains AGPL-3.0. The engines scan what you give them — continuous discovery of *which* public repos/gists/paste sites belong to a customer is the unsolved part.

### Cited Findings
| Project | Licence | Stars | Activity | Backing | Notes |
|---|---|---|---|---|---|
| [TruffleHog](https://github.com/trufflesecurity/trufflehog) | **AGPL-3.0** (LICENSE added 2022-01-12, unchanged since) | 30.3k | rel v3.101.0 @ 2026-12-22 | Truffle Security | Large detector set with live verification |
| [Gitleaks](https://github.com/gitleaks/gitleaks) | MIT | 32.1k | rel v8.30.1 @ 2026-03-21; commit 2026-10-23 | community | Regex/entropy; now in "stable" mode |
| [Betterleaks](https://github.com/betterleaks/betterleaks) | MIT | 3.7k | rel v2.0.3 @ 2026-12-16; commit 2026-12-23 | Zach Rice, sponsored by Aikido | Drop-in Gitleaks successor |
| [Nosey Parker](https://github.com/praetorian-inc/noseyparker) | Apache-2.0 | 2.3k | **ARCHIVED 2026-04-24**; rel v0.24.0 @ 2025-05-08 | Praetorian | README: "now Replaced by Titus… Officially Retired" |
| [Titus](https://github.com/praetorian-inc/titus) | Apache-2.0 | 804 | rel v1.3.1 @ 2026-12-03 | Praetorian | 487 rules "drawn from NoseyParker and Kingfisher"; Hyperscan/Vectorscan; live validation; CLI + Go library + Burp extension |
| [Kingfisher](https://github.com/mongodb/kingfisher) | Apache-2.0 | 1.3k | rel v2.25.0 @ 2026-12-22 | MongoDB | Rust scanner with validation |
| [detect-secrets](https://github.com/Yelp/detect-secrets) | Apache-2.0 | 4.7k | rel v1.5.0 @ 2024-05-06; commit 2026-04-02 | Yelp | Baseline-oriented; slow cadence |
| [ggshield](https://github.com/GitGuardian/ggshield) | MIT | 2.0k | rel v1.57.0 @ 2026-11-24 | GitGuardian | CLI client |
| [GitDorker](https://github.com/obheda12/GitDorker) | **no licence file** | 2.6k | last commit 2021-05-07 | individual | Dead; legally unusable |
| [GitGot](https://github.com/BishopFox/GitGot) | LGPL-3.0 | 1.6k | last commit 2024-03-07 | Bishop Fox | Semi-manual GitHub search triage |
| [driftwood](https://github.com/trufflesecurity/driftwood) | Apache-2.0 | 436 | ARCHIVED | Truffle Security | Leaked private-key ↔ public-key matching |

- Betterleaks was built by Gitleaks creator Zach Rice after he "lost full control over Gitleaks"; it is MIT, a drop-in replacement (existing `.gitleaks.toml` and CLI flags work), Rice retains ownership and Aikido sponsors; Rice says Gitleaks "will remain stable" — [Aikido blog](https://www.aikido.dev/blog/betterleaks-gitleaks-successor); [Help Net Security, 19 Mar 2026](https://www.helpnetsecurity.com/2026/03/19/betterleaks-open-source-secrets-scanner/); [The New Stack](https://thenewstack.io/betterleaks-open-source-secret-scanner/).
- Titus README: "detects credentials, API keys, and tokens in source code, files, and git history… ships with 487 detection rules… Titus runs as a CLI, a Go library, a Burp Suite ex[tension]" — [Titus](https://github.com/praetorian-inc/titus); retirement notice in [Nosey Parker README](https://github.com/praetorian-inc/noseyparker).

### Inferences
- For a commercial SaaS the clean choice is Betterleaks or Titus/Kingfisher (MIT/Apache, embeddable as libraries) with your own verification layer; TruffleHog's verifier breadth is attractive but AGPL makes embedding/modification a legal decision.
- All GitHub-dorking tools are dead or unlicensed; continuous monitoring of public GitHub/GitLab/Docker Hub/Postman/paste sites for an organisation's leaked secrets has to be custom-built on platform search APIs (rate-limited) plus one of the engines above.
- Performance claims for Betterleaks come from the author/sponsor and are not independently benchmarked.

### Gaps
- No neutral 2026 precision/recall benchmark across TruffleHog, Betterleaks, Titus and Kingfisher was found.
- ggshield's dependence on the commercial GitGuardian API (my recollection) was not verified this session.
- OSS coverage of non-git leak surfaces (Postman workspaces, Docker Hub layers, public Jira/Confluence, Slack/Trello) was not researched.

## 7. Dark web / credential-leak / stealer-log monitoring

### Takeaway
OSS provides the *processing framework* (AIL, AGPL-3.0, CIRCL-ecosystem, actively released) and a scattering of crawlers/scrapers of uneven health, but not the *data*: stealer logs, breach corpora and access to closed forums/Telegram channels are the commercial moat, and no open dataset or feed exists.

### Cited Findings
| Project | Licence | Stars | Activity | Backing | Notes |
|---|---|---|---|---|---|
| [AIL framework](https://github.com/ail-project/ail-framework) | **AGPL-3.0** | 1.1k | rel v7.2 @ 2026-11-27; commit 2026-12-23 | AIL project (CIRCL ecosystem) | Leak analysis: pastes, Tor crawling, credentials/keys extraction |
| [lacus](https://github.com/ail-project/lacus) | BSD-3-Clause | 131 | rel v1.28.2 @ 2026-12-08 | AIL/CIRCL | Capture engine used for crawling |
| [h8mail](https://github.com/khast3x/h8mail) | BSD (LICENSE: "BSD License") | 5.5k | rel 2.5.6 @ **2022-06-25** (last commit same day) | individual | Dead; breach-lookup client for third-party APIs |
| [TorBot](https://github.com/DedSecInside/TorBot) | GPL-3.0 (LICENSE.md) | 5.4k | rel v4.4.0 @ 2026-11-29 | community | Onion crawler |
| [OnionScan](https://github.com/s-rah/onionscan) | MIT-style header in LICENSE (GitHub: "Other") | 3.3k | last commit **2017-02-25** | individual | Dead |
| [OnionSearch](https://github.com/megadose/OnionSearch) | GPL-3.0 | 1.9k | last commit 2023-12-29 | individual | Stale |
| [darkdump](https://github.com/josh0xA/darkdump) | MIT | 1.8k | rel @ 2026-04-08 | individual | Onion search scraper |
| [ahmia-site](https://github.com/ahmia/ahmia-site) | BSD-3-Clause | 811 | commit 2026-12-08 | Ahmia | Tor search engine |
| [robin](https://github.com/apurvsinghgautam/robin) | MIT | 8.6k | rel v3.1 @ 2026-10-03 | individual | LLM-assisted dark-web OSINT |
| [deepdarkCTI](https://github.com/fastfire/deepdarkCTI) | GPL-3.0 | 7.7k | commit 2026-12-23 | community | Curated list of sources (forums, Telegram, leak sites) |
| [RansomLook](https://github.com/RansomLook/RansomLook) | GPL-3.0 | 698 | rel 2.1.0 @ 2026-09-30 | community | Ransomware leak-site tracker |
| [ransomwatch](https://github.com/joshhighet/ransomwatch) | Unlicense | 1.1k | **ARCHIVED 2026-03-03** | individual | |
| [ransomware.live](https://github.com/JMousqueton/ransomware.live) | Unlicense | 386 | commit 2026-04-14 | individual | |
| [Telethon](https://github.com/LonamiWebs/Telethon) | MIT | 12.1k | **GitHub repo ARCHIVED 2026-02-21** — README: "Moved to https://codeberg.org/Lonami/Telethon. The GitHub repository may be deleted in the future." | individual | Telegram client library most scrapers depend on |
| [Telepathy-Community](https://github.com/prose-intelligence-ltd/Telepathy-Community) | MIT | 1.3k | commit 2026-08-10 | Prose Intelligence | Telegram OSINT |
| [Telerecon](https://github.com/sockysec/Telerecon) | **no licence file** | 1.4k | last commit 2024-04-22 | individual | |
| [sn0int](https://github.com/kpcyrd/sn0int) | GPL-3.0 | 2.6k | rel v0.26.1 @ 2024-09-15 | individual | OSINT framework |

- Cyble (vendor) states crawlers "cannot join private channels or vetted forums", that private Telegram channels have become a primary venue for credential sales, access-broker listings and stealer-log distribution, and distinguishes breach-dump data from infostealer-log data (the latter carrying session tokens/cookies) — [Cyble](https://cyble.com/articles/dark-web-credential-monitoring-limitations/).
- Prey Project's comparison frames open-source dark-web monitoring as suited to exploration rather than full coverage — [Prey](https://preyproject.com/blog/open-source-vs-paid-dark-web-monitoring-which-one-is-best).

### Inferences
- The OSS stack here is "bring your own collection": AIL gives parsing, correlation and a crawler; you still need accounts/personas, source lists (deepdarkCTI), Telegram collection (Telethon — now hosted on Codeberg, which matters for dependency pinning) and, above all, a lawful data-acquisition strategy.
- AIL being AGPL-3.0 makes it a sidecar service, not an embeddable library, for a commercial SaaS.
- Most single-purpose dark-web scripts are one-maintainer projects with high abandonment (h8mail, OnionScan, OnionSearch, ransomwatch); plan to own this code.
- The sources describing the gap are vendors with an incentive to emphasise it; the structural point (closed sources, no open stealer-log corpus) is nonetheless consistent with what the OSS repos actually contain.

### Gaps
- I found no open-source stealer-log dataset, parser standard or sharing community with verifiable provenance; no neutral evaluation of OSS stealer-log tooling exists in the results.
- Legal constraints on storing/processing stolen credentials (GDPR, DPDP Act etc.) were not researched.
- Free/low-cost credential-exposure APIs (HIBP, Hudson Rock free tier, etc.) and their commercial-reuse terms were not verified.

## 8. Threat-intelligence platform & enrichment

### Takeaway
OpenCTI (Apache-2.0 community edition + separately licensed Enterprise Edition, daily releases) and MISP (AGPL-3.0, v3.0.x) are both very active; Yeti is the permissive lightweight option. TheHive is no longer open source in any maintained form (old repo archived; v5+ is commercial with a free on-prem community licence), while Cortex remains AGPL and maintained.

### Cited Findings
| Project | Licence | Stars | Activity | Backing | Notes |
|---|---|---|---|---|---|
| [OpenCTI](https://github.com/OpenCTI-Platform/opencti) | LICENSE: "Community Edition is licensed under the Apache License, Version 2.0… Enterprise Edition is licensed under the OpenCTI Enterprise Edition License" | 10.7k | rel 7.261223.0 @ 2026-12-23 | Filigran SAS | STIX 2.1 knowledge graph |
| [OpenCTI connectors](https://github.com/OpenCTI-Platform/connectors) | Apache-2.0 | 608 | rel @ 2026-12-23 | Filigran + community | |
| [MISP](https://github.com/MISP/MISP) | **AGPL-3.0** | 6.8k | rel v3.0.2 @ 2026-12-23 | MISP project / CIRCL | Sharing platform |
| [misp-modules](https://github.com/MISP/misp-modules) | AGPL-3.0 | 386 | rel v3.1.10 @ 2026-12-22 | MISP project | Enrichment modules |
| [misp-galaxy](https://github.com/MISP/misp-galaxy) | dual CC0-1.0 or BSD-2-Clause (LICENSE.md) | 661 | commit 2026-12-22 | MISP project | Threat-actor/malware knowledge base (data) |
| [IntelOwl](https://github.com/intelowlproject/IntelOwl) | AGPL-3.0 | 4.9k | rel v6.8.0 @ 2026-08-31; commit 2026-09-02 | Honeynet/Certego community | Observable enrichment orchestration |
| [Yeti](https://github.com/yeti-platform/yeti) | Apache-2.0 | 2.1k | rel 2.14.0 @ 2026-12-10 | community | Forensic/CTI knowledge base |
| [TheHive (v3/v4)](https://github.com/TheHive-Project/TheHive) | AGPL-3.0 | 4.0k | **ARCHIVED** (GitHub archivedAt 2026-10-26); last release 4.1.24 @ 2022-09-13 | StrangeBee | README: v3/v4 "no longer maintained, distributed, or publicly accessible since 2023" |
| [Cortex](https://github.com/TheHive-Project/Cortex) | AGPL-3.0 | 1.7k | rel 4.2.0-2 @ 2026-12-23 | StrangeBee | Analyzer/responder engine |
| [Cortex-Analyzers](https://github.com/TheHive-Project/Cortex-Analyzers) | AGPL-3.0 | 496 | rel 3.11.1 @ 2026-12-21 | community | |
| [IntelMQ](https://github.com/certtools/intelmq) | AGPL-3.0 | 1.1k | rel 3.5.0 @ 2025-11-01 | CERT community | Feed processing pipeline |
| [DFIR-IRIS](https://github.com/dfir-iris/iris-web) | LGPL-3.0 | 1.7k | rel v2.4.29 @ 2026-08-10 | community | Case management alternative |
| [CrowdSec](https://github.com/crowdsecurity/crowdsec) | MIT | 16.3k | rel v1.8.3 @ 2026-12-07 | CrowdSec | Crowd-sourced IP reputation |
| [maltrail](https://github.com/stamparm/maltrail) | MIT | 8.7k | rel 3.7 @ 2026-12-01 | individual | Malicious-traffic trails |

- TheHive 5 is distributed commercially by StrangeBee; a free Community Licence exists only for on-prem deployments, and since v5.3 users must register on the licensing portal — without a licence the UI is read-only — [StrangeBee licence docs](https://docs.strangebee.com/thehive/installation/licenses/about-licenses/); [StrangeBee blog](https://blog.strangebee.com/thehive-turns-5-and-adopts-a-model-shaped-for-the-future).
- OpenCTI Enterprise Edition features include AI-powered imports/summaries, automated playbooks, advanced RBAC, SSO and audit trails; EE ships in the same codebase under a separate Filigran licence, free for development/research and NGOs, and included for Filigran SaaS customers — [OpenCTI docs](https://docs.opencti.io/latest/administration/enterprise/); [Filigran](https://filigran.io/services/opencti-enterprise-edition/).

### Inferences
- For a commercial product, OpenCTI CE (Apache-2.0) is the only large TIP that can be embedded or forked without copyleft, but playbooks/automation and enterprise auth are exactly the parts held back in EE; Yeti (Apache-2.0) is smaller but unencumbered.
- MISP is best treated as an interoperability target (import/export MISP events, consume misp-galaxy data which is CC0/BSD) rather than an embedded component, given AGPL.
- An EASM/DRP product arguably does not need a full TIP inside it; it needs STIX/MISP export and an enrichment broker — Cortex/IntelOwl (both AGPL) can be run as unmodified sidecars.

### Gaps
- Conflict: a secondary guide says the old TheHive repo was archived on 5 Dec 2025, whereas the GitHub API reports `archivedAt` 2026-10-26 — [tech-insider.org](https://tech-insider.org/sv/thehive-incidenthanteringsplattform-installation-2026/) vs [GitHub](https://github.com/TheHive-Project/TheHive); not resolved.
- Exact text of the OpenCTI Enterprise Edition licence (and whether CE can be offered as a managed service to third parties without restriction) was not read.
- Free threat-feed licences (abuse.ch, OTX, etc.) for commercial redistribution were not researched.

## 9. Vulnerability management, findings aggregation & risk scoring

### Takeaway
DefectDojo (BSD-3-Clause, weekly releases) is the permissive aggregation backbone, but its EPSS/KEV enrichment and risk engine are Pro-only; the prioritisation *data* (CISA KEV and Vulnrichment are CC0, OSV is Apache-2.0) is free. OpenCVE is BSL 1.1 with a use grant that specifically forbids offering it as a monitoring/alerting service.

### Cited Findings
| Project | Licence | Stars | Activity | Backing | Notes |
|---|---|---|---|---|---|
| [DefectDojo](https://github.com/DefectDojo/django-DefectDojo) | BSD-3-Clause | 5.4k | rel 3.6.200 @ 2026-12-21 | DefectDojo Inc. / OWASP | 200+ scanner parsers, dedup |
| [Faraday](https://github.com/infobyte/faraday) | GPL-3.0 | 7.1k | rel v5.26.1 @ 2026-12-15 | Faraday (Infobyte) | Collaborative vuln mgmt; commercial tiers |
| [SecObserve](https://github.com/SecObserve/SecObserve) | BSD-style (LICENSE: "Redistribution and use in source and binary forms…"; © Stefan Fleckenstein since Dec 2025, previously MaibornWolff) | 354 | rel v1.71.0 @ 2026-12-21 | individual (ex-MaibornWolff) | Findings aggregation |
| [ArcherySec](https://github.com/archerysec/archerysec) | GPL-3.0 | 2.5k | rel v2.0.6 @ 2024-05-31; commit 2024-10-08 | individual | Stale |
| [SSVC](https://github.com/CERTCC/SSVC) | mixed, per-directory licences (CMU/SEI) | 209 | rel 2026.10.0 @ 2026-10-23 | CERT/CC (CMU SEI) | Decision-tree prioritisation |
| [CISA KEV data](https://github.com/cisagov/kev-data) | CC0-1.0 (LICENSE: "The KEV database is distributed under the Creative Commons 0 1.0 License") | 170 | commit 2026-12-22 | CISA | |
| [CISA Vulnrichment](https://github.com/cisagov/vulnrichment) | CC0-1.0 | 906 | commit 2026-12-23 | CISA | SSVC/CWE/CVSS enrichment of CVEs |
| [OSV.dev](https://github.com/google/osv.dev) | Apache-2.0 | 3.2k | commit 2026-12-22 | Google/OpenSSF | |
| [vulnerability-lookup](https://github.com/vulnerability-lookup/vulnerability-lookup) | AGPL-3.0 | 642 | rel v7.4.1 @ 2026-12-22 | CIRCL | Multi-source vuln correlation + CVD |
| [cve-search](https://github.com/cve-search/cve-search) | AGPL-3.0 | 2.7k | rel v6.0.1 @ 2026-07-05 | community | |
| [OpenCVE](https://github.com/opencve/opencve) | **BSL 1.1** — use grant: allowed "provided that you do not use the Licensed Work for a Security Monitoring and Alerting Service"; Change Date 2030-08-14 → Apache-2.0 | 3.1k | rel v3.1.0 @ 2026-08-14 | Opencve.io | Source-available |
| [vulnx (ex-cvemap)](https://github.com/projectdiscovery/vulnx) | MIT | 2.8k | rel v2.1.2 @ 2026-12-15 | ProjectDiscovery | CLI over PD's vulnerability API |
| [trickest/cve](https://github.com/trickest/cve) | MIT | 8.3k | commit 2026-12-23 | Trickest | CVE → PoC mapping |
| [PoC-in-GitHub](https://github.com/nomi-sec/PoC-in-GitHub) | CC0-1.0 | 8.3k | commit 2026-12-23 | individual | |
| [go-exploit](https://github.com/vulncheck-oss/go-exploit) | Apache-2.0 | 494 | commit 2026-12-18 | VulnCheck | Exploit framework (VulnCheck's OSS arm) |
| Reporting: [Ghostwriter](https://github.com/GhostManager/Ghostwriter) / [pwndoc](https://github.com/pwndoc/pwndoc) / [Dradis CE](https://github.com/dradis/dradis-ce) / [SysReptor](https://github.com/Syslifters/sysreptor) | BSD-3 / MIT / GPL-2.0 / "SysReptor Community License 1.1" (source-available) | 2.0k / 3.0k / 0.9k / 2.7k | all active Dec 2026 | various | Pentest reporting (adjacent) |

- DefectDojo: the open-source edition orders findings by severity/CVSS; EPSS and CISA KEV enrichment ("EPSS / KEV (Pro)") and the tunable risk/priority engine are Pro features; a March 2026 vendor blog says building risk-based prioritisation on OSS DefectDojo "requires significant custom work" — [DefectDojo feature comparison](https://docs.defectdojo.com/get_started/about/defectdojo_versions/); [EPSS/KEV (Pro)](https://docs.defectdojo.com/triage_findings/finding_scoring/epss_kev/); [vendor blog](https://defectdojo.com/blog/9-signs-youre-ready-for-defectdojo-pro?hsLang=en).
- reNgine 3.0 added "exploit intelligence from EPSS and KEV" natively — [reNgine README](https://github.com/yogeshojha/rengine).

### Inferences
- Risk scoring is a product-differentiation layer, not something to source from OSS: the inputs (KEV, Vulnrichment/SSVC, EPSS, PoC-availability lists) are free data; the OSS aggregators deliberately leave the scoring model to paid tiers.
- DefectDojo's BSD-3 parser library is the most reusable asset for normalising third-party scanner output; Faraday (GPL-3.0) overlaps but is copyleft.
- Avoid OpenCVE in a SaaS — its BSL grant excludes precisely the alerting-service use case until 2030.

### Gaps
- EPSS data licence/terms (FIRST) and VulnCheck's free KEV/NVD++ terms for commercial redistribution were not verified this session.
- CVEProject/cvelistV5 has no detected licence file ([repo](https://github.com/CVEProject/cvelistV5)); CVE terms of use not read.
- No OSS engine found that does asset-context-aware (business criticality + exposure + exploit intel) risk scoring out of the box.

## 10. Third-party / vendor / supply-chain risk

### Takeaway
Software-supply-chain tooling is strong and permissive (OpenSSF Scorecard, Dependency-Track, GUAC, Syft, cdxgen — all Apache-2.0), but there is no open-source *outside-in vendor security-ratings engine* comparable to SecurityScorecard/BitSight; searching returned only commercial vendors.

### Cited Findings
| Project | Licence | Stars | Activity | Backing | Notes |
|---|---|---|---|---|---|
| [OpenSSF Scorecard](https://github.com/ossf/scorecard) | Apache-2.0 | 6.0k | rel v5.7.0 @ 2026-11-19 | OpenSSF | Scores OSS *repos*, not companies |
| [Dependency-Track](https://github.com/DependencyTrack/dependency-track) | Apache-2.0 | 4.7k | rel 5.2.3 @ 2026-12-09 | OWASP | SBOM portfolio risk |
| [GUAC](https://github.com/guacsec/guac) | Apache-2.0 | 1.6k | rel v1.1.0 @ 2026-03-13 | OpenSSF | Supply-chain graph |
| [Syft](https://github.com/anchore/syft) | Apache-2.0 | 10.1k | rel v1.58.0 @ 2026-12-16 | Anchore | SBOM generation |
| [cdxgen](https://github.com/cdxgen/cdxgen) | Apache-2.0 | 1.2k | rel v13.11.0 @ 2026-12-20 | community (moved from CycloneDX org) | |
| [criticality_score](https://github.com/ossf/criticality_score) | Apache-2.0 | 1.5k | rel v2.0.4 @ 2024-04-30 | OpenSSF | |
| [package-analysis](https://github.com/ossf/package-analysis) | Apache-2.0 | 934 | rel @ 2026-12-14 | OpenSSF | Malicious-package behaviour analysis |
| [cosign](https://github.com/sigstore/cosign) | Apache-2.0 | 6.6k | rel v3.1.7 @ 2026-12-17 | Sigstore/OpenSSF | |
| [vexctl](https://github.com/openvex/vexctl) | Apache-2.0 | 223 | rel v0.4.4 @ 2026-06-16 | OpenVEX | |
| [CISO Assistant](https://github.com/intuitem/ciso-assistant-community) | AGPL + "intuitem Commercial License" for `enterprise/` dir (LICENSE.md) | 4.8k | rel v4.5.0 @ 2026-12-19 | intuitem | GRC incl. third-party assessments (questionnaire-style) |
| [Probo](https://github.com/getprobo/probo) | MIT | 1.6k | rel @ 2026-12-23 | Probo | Compliance platform |
| [Comp AI](https://github.com/trycompai/comp) | AGPL-3.0 | 2.2k | rel v3.111.1 @ 2026-08-05 | Comp AI | Compliance automation |
| [MDN HTTP Observatory](https://github.com/mdn/mdn-http-observatory) | MPL-2.0 | 152 | rel v1.7.2 @ 2026-10-26 | Mozilla/MDN | Web-header grading (a ratings *signal*) |
| [checkdmarc](https://github.com/domainaware/checkdmarc) | Apache-2.0 | 332 | rel 6.0.4 @ 2026-10-13 | individual | SPF/DMARC grading (a ratings *signal*) |

- A search for an open-source security-ratings engine / SecurityScorecard–BitSight alternative returned only commercial products (UpGuard, Black Kite, RiskRecon, etc.) and vendor comparison pages — e.g. [UpGuard comparison](https://www.upguard.com/compare/bitsight-vs-securityscorecard); [G2 alternatives](https://g2.com/products/securityscorecard/competitors/alternatives).
- CloudSEK's table lists "third-party risk" among capabilities commercial platforms add over open-source ASM — [CloudSEK](https://www.cloudsek.com/knowledge-base/open-source-attack-surface-management).

### Inferences
- A vendor-rating capability can be *composed* by pointing the platform's own EASM pipeline at a vendor's domains and rolling up signals (TLS via testssl/tlsx, email auth via checkdmarc, headers via HTTP Observatory, exposed services via naabu/nerva, nuclei findings, leaked credentials), but the scoring methodology, attribution accuracy and dispute workflow have no OSS reference implementation.
- OSS covers the *software* supply chain (SBOM, package risk) far better than the *supplier* supply chain (company-level posture, fourth-party mapping).

### Gaps
- No OSS found for fourth-party/sub-processor discovery (e.g. inferring a company's SaaS vendors from DNS/SPF/JS includes) as a maintained project — not specifically searched beyond the ratings query.
- Internet.nl (Dutch standards-compliance test suite) repo lookup failed under `internetnl/Internet.nl`; licence/activity not verified.

## 11. Orchestration, workflow, graph and storage layers

### Takeaway
The safest glue is Temporal (MIT) for durable workflows, ClickHouse and OpenSearch (Apache-2.0) for events/search, Postgres (+ Apache AGE) or Neo4j Community (GPL-3.0, separate server) for the asset graph. The trendy choices have traps: n8n's Sustainable Use License forbids embedding in a commercial product, Shuffle and Tracecat are AGPL-3.0, Memgraph is BSL, and Kùzu was archived in Oct 2025 after Apple acquired the company.

### Cited Findings
| Project | Licence | Stars | Activity | Backing | Notes |
|---|---|---|---|---|---|
| [Temporal](https://github.com/temporalio/temporal) | MIT | 25.2k | rel v1.33.0 @ 2026-12-17 | Temporal Technologies | Durable workflow engine |
| [Hatchet](https://github.com/hatchet-dev/hatchet) | MIT | 8.5k | rel v0.123.4 @ 2026-12-07 | Hatchet | Task queue/workflows |
| [Argo Workflows](https://github.com/argoproj/argo-workflows) | Apache-2.0 | 17.2k | rel v4.1.8 @ 2026-12-18 | CNCF | K8s-native DAGs |
| [Airflow](https://github.com/apache/airflow) / [Prefect](https://github.com/PrefectHQ/prefect) / [Dagster](https://github.com/dagster-io/dagster) / [Kestra](https://github.com/kestra-io/kestra) | Apache-2.0 (all four) | 48.1k / 24.4k / 16.6k / 30.6k | all released Dec 2026 | ASF / vendors | Batch orchestration |
| [n8n](https://github.com/n8n-io/n8n) | **Sustainable Use License** (+ n8n Enterprise License for `.ee.` files) | 215k | rel @ 2026-12-23 | n8n GmbH | Source-available ("fair-code") |
| [Shuffle](https://github.com/Shuffle/Shuffle) | **AGPL-3.0** | 2.5k | rel v2.3.0 @ 2026-09-28 | Shuffle AS | SOAR |
| [Tracecat](https://github.com/TracecatHQ/tracecat) | **AGPL-3.0** | 4.0k | rel 1.6.0 @ 2026-12-15 | Tracecat | SOAR / AI automation |
| [StackStorm](https://github.com/StackStorm/st2) | Apache-2.0 | 6.6k | rel v3.9.0 @ 2026-01-12 | Linux Foundation | Event-driven automation |
| [Windmill](https://github.com/windmill-labs/windmill) | mix: AGPLv3 default, some Apache-2.0, proprietary for enterprise features (LICENSE) | 19.2k | rel @ 2026-12-21 | Windmill Labs | |
| [Restate](https://github.com/restatedev/restate) / [Inngest](https://github.com/inngest/inngest) | BSL 1.1 / SSPL with delayed Apache-2.0 | 4.9k / 6.1k | Dec 2026 | vendors | Source-available |
| [Neo4j Community](https://github.com/neo4j/neo4j) | GPL-3.0 | 17.6k | commit 2026-12-08 | Neo4j Inc. | Graph DB (Cartography/BloodHound target) |
| [Memgraph](https://github.com/memgraph/memgraph) | **BSL 1.1** + Memgraph Enterprise License | 4.7k | rel v3.14.0 @ 2026-10-21 | Memgraph | Source-available |
| [Kùzu](https://github.com/kuzudb/kuzu) | MIT | 4.0k | **ARCHIVED 2025-10-10**; last rel v0.11.3 | (acquired by Apple) | Embedded graph DB |
| [LadybugDB](https://github.com/LadybugDB/ladybug) | MIT | 2.0k | rel v0.24.0 @ 2026-12-20 | community fork of Kùzu | "embedded columnar graph database… cypher" |
| [FalkorDB](https://github.com/FalkorDB/FalkorDB) | dual: SSPL-1.0 **or** AGPL-3.0-only (LICENSE) | 10.6k | rel v6.4.0 @ 2026-12-15 | FalkorDB | |
| [Apache AGE](https://github.com/apache/age) | Apache-2.0 | 5.0k | rel PG18/v1.8.0-rc0 @ 2026-07-09 | ASF | Cypher on PostgreSQL |
| [Dgraph](https://github.com/dgraph-io/dgraph) | Apache-2.0 | 21.9k | rel v25.5.2 @ 2026-12-19 | Dgraph/Hypermode | |
| [ArangoDB](https://github.com/arangodb/arangodb) / [SurrealDB](https://github.com/surrealdb/surrealdb) | BSL 1.1 / BSL 1.1 | 14.3k / 33.5k | Dec 2026 | vendors | Source-available |
| [ClickHouse](https://github.com/ClickHouse/ClickHouse) | Apache-2.0 | 51.7k | rel @ 2026-12-23 | ClickHouse Inc. | Columnar analytics |
| [OpenSearch](https://github.com/opensearch-project/OpenSearch) | Apache-2.0 | 14.2k | rel 2.19.9 @ 2026-12-16 | Linux Foundation | |
| [Elasticsearch](https://github.com/elastic/elasticsearch) | triple: AGPL-3.0-only / SSPL-1 / Elastic License 2.0 (LICENSE.txt) | 79.6k | rel v9.6.0 @ 2026-12-07 | Elastic | |
| [Quickwit](https://github.com/quickwit-oss/quickwit) / [DuckDB](https://github.com/duckdb/duckdb) / [Qdrant](https://github.com/qdrant/qdrant) | Apache-2.0 / MIT / Apache-2.0 | 11.9k / 44.3k / 36.2k | Dec 2026 | vendors/foundations | Log search / embedded OLAP / vector |
| [Valkey](https://github.com/valkey-io/valkey) / [Redis](https://github.com/redis/redis) | BSD-3-Clause / tri-licence from Redis 8 (LICENSE.txt) | 28.2k / 78.1k | Dec 2026 | LF / Redis | Queue/cache |
| [NATS](https://github.com/nats-io/nats-server) / [Kafka](https://github.com/apache/kafka) | Apache-2.0 / Apache-2.0 | 21.4k / 34.5k | Dec 2026 | CNCF / ASF | Event bus |
| [Osmedeus](https://github.com/j3ssie/osmedeus) | MIT | 6.7k | rel v5.1.4 @ 2026-11-21 | individual (j3ssie) | Security-specific YAML workflow engine; Redis master/worker; "Agentic LLM steps" |
| [ax](https://github.com/attacksurge/ax) (Axiom successor) | MIT | 826 | no releases; commit 2026-07-13 | individual | Distributed scanning fleets on cloud VMs |
| [axiom](https://github.com/pry0cc/axiom) | MIT | 4.4k | last commit 2024-09-30 | individual | Superseded by ax |
| [secator](https://github.com/freelabz/secator) | **BSL 1.1** — production use allowed unless "offering the Licensed Work to third parties on a hosted or embedded basis which is competitive with FreeLabz's products" | 1.4k | rel v0.66.0 @ 2026-12-14 | FreeLabz | Pentest task runner |
| [oxo](https://github.com/Ostorlab/oxo) | Apache-2.0 | 587 | rel v2.31.0 @ 2026-12-21 | Ostorlab | "security scanning orchestrator" |
| [BloodHound CE](https://github.com/SpecterOps/BloodHound) / [Nemesis](https://github.com/SpecterOps/Nemesis) | Apache-2.0 / BSD-3-Clause | 3.7k / 1.0k | Dec 2026 / Mar 2026 | SpecterOps | Attack-path graph / offensive data pipeline (design references) |

- n8n's licence FAQ: use is restricted where "the commercial value of a product derives entirely or substantially from n8n functionality"; collecting end-users' own third-party credentials to feed your app is "not allowed"; embedding requires a commercial Embed/Enterprise agreement — [n8n licence FAQ](https://docs.n8n.io/n8n-community-license/community-license/license-faq); [Sustainable Use License](https://docs.n8n.io/n8n-community-license/sustainable-use-license).
- Kùzu's GitHub repo was archived on 10 Oct 2025; Apple's acquisition surfaced via an EU filing (deal dated 9 Oct 2025, reported Feb 2026) — [The Register](https://www.theregister.com/2025/10/14/kuzudb_abandoned/); [BetaKit](https://betakit.com/?p=400841); [MacRumors](https://www.macrumors.com/2026/02/11/apple-acquires-new-database-app/). A competing vendor characterises forks like LadybugDB as early-stage with "no funding, no core team, and no roadmap" — [ArcadeDB blog](https://arcadedb.com/blog/neo4j-alternatives-in-2026-a-fair-look-at-the-open-source-options/) (biased source; the fork shows releases through Dec 2026 on GitHub).
- Osmedeus README: "security-focused declarative orchestration engine… Distributed execution. A Redis-backed master and worker setup… Agentic LLM steps. Tool-calling agent loops with sub-agent orchestration" — [Osmedeus](https://github.com/j3ssie/osmedeus).

### Inferences
- A copyleft-free platform spine is: Temporal (workflows) + NATS/Kafka (events) + PostgreSQL with Apache AGE or a separately-run Neo4j Community (graph) + ClickHouse (scan/time-series) + OpenSearch (search) + Valkey (cache). Every element is MIT/Apache/BSD except Neo4j, which is used over the wire.
- For user-facing "playbooks", neither n8n (licence) nor Shuffle/Tracecat (AGPL) can be embedded; StackStorm (Apache-2.0) or a Temporal-backed in-house DSL (Osmedeus's MIT YAML model is a good reference) is the realistic path.
- Embedded graph engines are a risk area after Kùzu: prefer graph-on-Postgres or a server DB with a foundation/vendor behind it.

### Gaps
- Neo4j Community vs Enterprise feature split (clustering, RBAC) and Memgraph BSL "additional use grant" wording were not read this session.
- No benchmark of graph back-ends at EASM scale (10⁷–10⁹ edges) was reviewed.

## 12. Open-source AI / agentic security tooling

### Takeaway
2025–26 produced an explosion of open-source AI pentest agents with very large star counts (Strix 82k, Shannon 55k, PentAGI 37k, Decepticon 23k) — almost all focused on web-app/code pentesting, none on EASM/DRP-style continuous outside-in monitoring. Licences vary (Strix/Decepticon Apache-2.0, PentAGI/HexStrike/PentestGPT MIT, Shannon/CyberStrike AGPL-3.0, CAI research-only and archived), public benchmark numbers are mostly self-reported, and Google reported real-world attacker use of these frameworks in Oct 2026.

### Cited Findings
| Project | Licence | Stars | Activity | Backing | Notes |
|---|---|---|---|---|---|
| [Strix](https://github.com/usestrix/strix) | Apache-2.0 | 81.9k | rel v1.8.1 @ 2026-12-11 | Strix (has "Strix Cloud") | Autonomous agents that validate findings with PoCs |
| [Shannon](https://github.com/KeygraphHQ/shannon) | **AGPL-3.0** | 55.1k | rel v3.7.0 @ 2026-12-02 | Keygraph | White-box: reads source then exploits running app; "also powers Keygraph's commercial editions, Pro and Enterprise" |
| [PentAGI](https://github.com/vxcontrol/pentagi) | MIT | 36.8k | rel v2.3.0 @ 2026-12-08 | vxcontrol | Self-hosted multi-agent harness |
| [Decepticon](https://github.com/BitterSecurity/Decepticon) | Apache-2.0 | 23.0k | rel v2.2.2 @ 2026-10-28 | BitterSecurity (ex-PurpleAILAB) | "Autonomous Hacking Agent for Red Team" |
| [PentestGPT](https://github.com/GreyDGL/PentestGPT) | MIT | 17.1k | rel v1.0.0 @ 2025-12-24; commit 2026-07-14 | academic | |
| [HexStrike AI](https://github.com/0x4m4/hexstrike-ai) | MIT | 16.5k | no releases; last commit 2026-08-03 | individual | MCP server exposing 150+ tools to LLMs |
| [CAI](https://github.com/aliasrobotics/cai) | MIT for openai-agents-derived parts + **research-only proprietary** for Alias code ("Commercial, professional, or production use… strictly prohibited without a commercial license") | 9.9k | **ARCHIVED 2026-08-28**; "no longer under active development" | Alias Robotics | |
| [CyberStrike](https://github.com/cyberstrikeus/CyberStrike) | AGPL-3.0 | 4.5k | rel v2.0.0 @ 2026-11-07 | cyberstrikeus | Offensive harness |
| [Pentest-Swarm-AI](https://github.com/Armur-Ai/Pentest-Swarm-AI) | AGPL-3.0 | 3.8k | rel v0.3.7 @ 2026-10-30 | Armur | |
| [RedAmon](https://github.com/samugit83/redamon) | MIT | 3.9k | rel v8.0.0 @ 2026-11-28 | individual | "maps your attack surface into a graph, autonomously exploits it… opens PRs that fix what it finds" |
| [RAPTOR](https://github.com/gadievron/raptor) | MIT (LICENSE; GitHub "Other") | 4.1k | rel v3.1.0 @ 2026-09-07 | Gadi Evron et al. | Agentic vuln research on Claude Code |
| [hackingBuddyGPT](https://github.com/ipa-lab/hackingBuddyGPT) | MIT | 1.4k | commit 2026-10-24 | TU Wien | Research framework |
| [Buttercup](https://github.com/trailofbits/buttercup) | AGPL-3.0 | 1.8k | rel v1.0 @ 2025-08-14; commit 2026-09-28 | Trail of Bits | AIxCC cyber-reasoning system |
| [Stanford ARTEMIS](https://github.com/Stanford-Trinity/ARTEMIS) | Apache-2.0 | 749 | last commit 2026-01-01 | Stanford | Research agent |
| [Cyber-AutoAgent](https://github.com/westonbrown/Cyber-AutoAgent) | MIT | 552 | **ARCHIVED** ("time constraints") | individual | |
| [XBOW validation-benchmarks](https://github.com/xbow-engineering/validation-benchmarks) | Apache-2.0 | 791 | commit 2026-07-07 | XBOW | 104-challenge benchmark (XBOW itself is closed) |
| [garak](https://github.com/NVIDIA/garak) | Apache-2.0 | 12.8k | rel v0.18.0 @ 2026-12-04 | NVIDIA | LLM vulnerability scanner |
| [PyRIT](https://github.com/microsoft/PyRIT) | MIT | 5.4k | rel v1.2.1 @ 2026-11-18 | Microsoft (moved from Azure/PyRIT, old repo archived) | LLM red-teaming |
| [promptfoo](https://github.com/promptfoo/promptfoo) | MIT | 28.8k | rel 0.128.0 @ 2026-12-13 | promptfoo | LLM eval/red-team |
| [augustus](https://github.com/praetorian-inc/augustus) / [julius](https://github.com/praetorian-inc/julius) | Apache-2.0 / Apache-2.0 | 340 / 259 | rel 2026-12 | Praetorian | LLM attack probes / fingerprint exposed LLM services ("IP:Port to Ollama, vLLM, LiteLLM, or 60+ other AI services") |
| [agent-scan (ex-mcp-scan)](https://github.com/snyk/agent-scan) | Apache-2.0 | 3.4k | rel v0.7.5 @ 2026-12-22 | Snyk (ex-Invariant Labs) | MCP/agent config scanner |
| [mcp-scanner](https://github.com/cisco-ai-defense/mcp-scanner) | Apache-2.0 | 1.2k | rel 4.8.9 @ 2026-12-15 | Cisco | |
| [mcp-for-security](https://github.com/cyproxio/mcp-for-security) | MIT | 633 | **ARCHIVED 2026-03-30** | Cyprox | MCP wrappers for recon tools |
| [PortSwigger MCP server](https://github.com/PortSwigger/mcp-server) / [burp-ai-agent](https://github.com/six2dez/burp-ai-agent) | GPL-3.0 / MIT | 43 / 1.6k | Dec / Oct 2026 | PortSwigger / six2dez | Burp ↔ LLM bridges |
| [LLM Guard](https://github.com/protectai/llm-guard) | MIT | 3.2k | **ARCHIVED 2026-07-09** | Protect AI | |

- Benchmark (vendor-run): Escape tested tools against one vulnerable app with 20 known flaws in early April 2026 — Escape 75%, Claude 70%, PentAGI 45%, Shannon 30%, Strix 5% (the three OSS tools run on the same DeepSeek model); Escape frames it as a snapshot — [Escape](https://escape.tech/blog/benchmarking-agentic-ai-pentesting-tools/) (commercial competitor; treat with caution).
- Threat-actor use: Google GTIG/Mandiant (31 Oct 2026) report that "since late August 2026, ARTEX has been adopted by a diverse range of threat actors", that Hexstrike and CAIRN were seen in incident-response engagements, and that a customised PentAGI deployment was used mostly for "WHOIS asset mapping or active vulnerability scanning"; these frameworks "currently trade stealth for velocity"; the original ARTEX repo was taken down in Oct 2026 but forks persist — [Google Cloud blog](https://cloud.google.com/blog/topics/threat-intelligence/artex-and-friends-enter-agentic-offensive-frameworks).
- Check Point (Sept 2025) saw criminals discussing HexStrike AI for Citrix NetScaler CVE-2025-7775 within ~12 hours of disclosure; Check Point told The Register it had no proof "at this time" of actual use — [Check Point](https://blog.checkpoint.com/executive-insights/hexstrike-ai-when-llms-meet-zero-day-exploitation/); [The Register](https://www.theregister.com/2025/09/03/hexstrike_ai_citrix_exploits/).
- Traditional recon platforms are adding LLM features: reNgine 3.0 has "Ask for questions in plain words" and "AI verification of findings"; Osmedeus has "Agentic LLM steps… ACP subprocess agents (Claude Code, Codex, OpenCode, Gemini)" — [reNgine](https://github.com/yogeshojha/rengine); [Osmedeus](https://github.com/j3ssie/osmedeus).

### Inferences
- The OSS agent wave is concentrated on *point-in-time web/code pentests*. I found no open-source agentic project aimed at continuous EASM+DRP reasoning (asset attribution, ownership inference, brand-abuse triage, exposure-to-leak correlation, vendor-risk narrative) — a plausible whitespace for a novel product.
- Apache/MIT agents (Strix, PentAGI, Decepticon, RedAmon, RAPTOR) can be embedded as an "exploit-validation" stage; Shannon and CyberStrike (AGPL) cannot without legal review; CAI is unusable commercially and dead.
- Self-reported XBOW-benchmark scores (~96%) are not comparable across tools and the benchmark is described in secondary coverage as saturated; a buyer-credible product needs its own validation evidence.
- The dual-use track record (GTIG report) means an enterprise product embedding autonomous exploitation needs strong scoping, approval gates and audit logs as a first-class feature, not an afterthought.

### Gaps
- Strix/PentAGI XBOW scores (100/104) were seen only in secondary summaries; not verified against READMEs this session.
- `FuzzingLabs/mcp-security-hub`, `Ed1s0nZ/CyberStrikeAI`, `hackerai-tech/PentestGPT` and the ARTEX/CAIRN repos were not found/checked via the API (names may differ or repos removed).
- No rigorous public data on false-positive rates or safe-operation records of these agents against production systems.

## Existing open-source "all-in-one" EASM platforms — how complete are they versus a commercial platform?

### Takeaway
reNgine 3.0 (GPL-3.0, Dec 2026) and BBOT 3.x (AGPL-3.0) are the most complete OSS recon platforms, CERT Polska's Artemis (BSD-3-Clause) and CISA's XFD/Crossfeed (CC0) are the most reusable licence-wise; all of them stop at discovery + scanning (+ some secrets) and none covers DRP (brand, dark web, takedown), vendor ratings, or enterprise workflow — the "five to ten tools chained together" problem remains.

### Cited Findings
| Platform | Licence | Stars | Activity | What it is | Completeness notes |
|---|---|---|---|---|---|
| [reNgine](https://github.com/yogeshojha/rengine) | GPL-3.0 | 9.0k | rel v3.0.1 @ 2026-12-14 | Web UI ASM platform; 3.0 "Sirius" is "a complete rewrite… as an attack surface management platform" | Seven result dimensions (web assets, endpoints, services, IPs, vulns, software CVEs, secrets), query language, tripwires, timelines, cross-target correlation, EPSS/KEV, 2FA, per-user project access; not backward compatible with 2.x — [release notes](https://newreleases.io/project/github/yogeshojha/rengine/release/v3.0.0) |
| [rengine-ng](https://github.com/Security-Tools-Alliance/rengine-ng) | GPL-3.0 | 188 | rel v2.2.1 @ 2025-08-31 (last commit same day) | Community fork of reNgine 2.x | Appears stalled |
| [BBOT](https://github.com/blacklanternsecurity/bbot) | AGPL-3.0 | 11.7k | rel v3.1.1 @ 2026-12-17 | Recursive scanner framework (CLI/library) | Engine, not a multi-tenant product |
| [Osmedeus](https://github.com/j3ssie/osmedeus) | MIT | 6.7k | rel v5.1.4 @ 2026-11-21 | Workflow engine for recon pipelines | Orchestration, distributed workers, LLM steps; no DRP |
| [reconFTW](https://github.com/six2dez/reconftw) | MIT | 8.5k | rel v4.1 @ 2026-03-07 | Bash pipeline over many tools | No data model/UI |
| ProjectDiscovery stack ([pdtm](https://github.com/projectdiscovery/pdtm)) | MIT | 1.2k (pdtm) | rel v0.1.5 @ 2026-08-16 | Composable CLI tools | Platform layer is PD's commercial cloud |
| [SpiderFoot](https://github.com/smicallef/spiderfoot) | MIT | 25.7k | last release 2022, last commit 2023 | OSINT automation with web UI | Frozen; HX is the commercial product |
| [Artemis](https://github.com/CERT-Polska/Artemis) | BSD-3-Clause | 1.3k | rel v4.0.0 @ 2026-10-02; commit 2026-12-23 | "modular vulnerability scanner with automatic report generation", built for national-scale scanning | CERT-backed; scanning + reporting only |
| [XFD (Crossfeed)](https://github.com/cisagov/XFD) | CC0-1.0 | 32 (old [crossfeed](https://github.com/cisagov/crossfeed) repo: 426, last commit 2024-03) | commit 2026-12-22 | "continuously enumerates and monitors an organization's public-facing attack surface… collects data from a variety of open source tools and data feeds… offered as a self-service portal" | Government EASM; public-domain code |
| [OWASP Nettacker](https://github.com/OWASP/Nettacker) | Apache-2.0 | 5.8k | rel 0.4.1 @ 2026-08-24 | Modular scanner | |
| [Sn1per](https://github.com/1N3/Sn1per) | **custom EULA**: "You agree not to create any product or service from any par[t] of the Code from this Project, paid or free"; no rebranding | 11.7k | last release v9.2 @ 2023-07-29; commit 2026-11-23 | Recon/scan automation | Unusable in a product |
| [ScopeSentry](https://github.com/Autumn-27/ScopeSentry) | no licence file; README: "commercial use of this software requires a separate commercial license" | 3.0k | rel v1.9.4 @ 2026-08-23 | Chinese ASM platform | Unusable commercially |
| [secator](https://github.com/freelabz/secator) | BSL 1.1 (anti-competitive-hosting grant) | 1.4k | rel v0.66.0 @ 2026-12-14 | Task runner | Unusable in competing SaaS |
| [oxo](https://github.com/Ostorlab/oxo) | Apache-2.0 | 587 | rel v2.31.0 @ 2026-12-21 | Scanner orchestrator | |
| [IVRE](https://github.com/ivre/ivre) | GPL-3.0 | 4.2k | commit 2026-12-22 | Network recon/own-Shodan | |
| [EasyEASM](https://github.com/g0ldencybersec/EasyEASM) | MIT | 339 | last commit **2023-12-02** | "Zero-dollar ASM" | Dead |
| [AttackSurfaceMapper](https://github.com/superhedgy/AttackSurfaceMapper) | GPL-3.0 | 1.4k | last commit 2023-09-11 | | Dead |
| [reconmap](https://github.com/reconmap/reconmap) | MIT | 1.0k | rel 3.3.0 @ 2026-10-13 | Pentest project management | Adjacent |

- CloudSEK (vendor, 29 Sept 2026): a serious open-source ASM workflow "chains together five to ten tools" and keeping the stack running "is itself a project"; "Without automation and prioritization logic, open source ASM collapses under its own output"; OSS correlation is "Limited, output is per tool"; coverage "Mostly EASM (domains, services, code)" vs commercial adding DRP, threat intel, AI attack surface and third-party risk; "Production-grade external visibility at enterprise scale typically requires a commercial platform" — [CloudSEK](https://www.cloudsek.com/knowledge-base/open-source-attack-surface-management).

### Inferences
- Rough completeness against a ShadowMap-class platform: OSS all-in-ones cover asset discovery, port/service/tech fingerprinting, nuclei-class vulnerability scanning and (in reNgine 3.0) secrets, EPSS/KEV and change tracking. They do not cover: asset *attribution/ownership confidence*, brand/phishing monitoring, dark-web/credential exposure, cloud-account connectors (beyond cloudlist), vendor risk, takedown, ticketing/SLAs, multi-tenant RBAC at MSSP scale, or compliance reporting. Roughly the EASM half exists in OSS; the DRP half does not.
- Licence reality check for a commercial SaaS: the two most feature-rich (reNgine GPL-3.0, BBOT AGPL-3.0) are copyleft; three look open but are not (Sn1per, ScopeSentry, secator). The genuinely reusable platform-level code is Artemis (BSD-3), XFD (CC0), Osmedeus (MIT), oxo/Nettacker (Apache-2.0) plus the PD tools.
- reNgine's history (single maintainer, long gap before 3.0, a community fork that stalled) is a bus-factor warning for depending on it.

### Gaps
- No independent 2025–26 head-to-head evaluation of reNgine 3.0 vs BBOT vs Osmedeus vs commercial EASM (coverage, false positives) was found; the only comparison sources were vendor blogs.
- `intrigueio/intrigue-core` was not found on GitHub (my recollection is the project ended after Mandiant acquired Intrigue; unverified).
- Whether reNgine 3.0 retains the 2.x LLM report features was not confirmed beyond the README text quoted.

## Which capabilities have NO good open-source option (genuine OSS gaps)?

### Takeaway
The gaps are overwhelmingly *data and operations*, not code: stealer-log/closed-source dark-web data, internet-wide scan and historical DNS/WHOIS datasets, fake-app and social-impersonation monitoring, takedown, vendor security ratings, and asset-context-aware risk scoring. Agentic reasoning across EASM+DRP is also absent from OSS.

### Cited Findings
- Stealer logs / closed sources: crawlers cannot enter private channels or vetted forums; stealer-log data differs from breach dumps; open-source monitoring is positioned as exploratory — [Cyble](https://cyble.com/articles/dark-web-credential-monitoring-limitations/); [Prey](https://preyproject.com/blog/open-source-vs-paid-dark-web-monitoring-which-one-is-best) (both vendor/secondary).
- Internet-wide scan data: Rapid7 Sonar free access ended 10 Feb 2022 — [Rapid7](https://www.rapid7.com/blog/post/2022/02/10/evolving-how-we-share-rapid7-research-data-2/).
- Fake mobile apps: search surfaced only commercial products — [Netcraft](https://www.netcraft.com/guide/guide-to-detecting-and-disrupting-fake-apps); [Fortra](https://www.fortra.com/products/brand-protection/mobile-app-protection).
- Vendor security ratings: search surfaced only commercial products — [G2 list](https://g2.com/products/securityscorecard/competitors/alternatives).
- Risk-based prioritisation: gated to DefectDojo Pro; OSS orders by severity/CVSS — [DefectDojo docs](https://docs.defectdojo.com/get_started/about/defectdojo_versions/).
- Enterprise-product vulnerability tests: excluded from Greenbone's free feed — [Greenbone](https://www.greenbone.net/en/feed-comparison/).
- Technology fingerprint DB: upstream Wappalyzer private since Aug 2023; community continuation is GPL-3.0 — [enthec/webappanalyzer](https://github.com/enthec/webappanalyzer).
- Cross-surface correlation and DRP/third-party coverage listed as commercial-only in CloudSEK's table — [CloudSEK](https://www.cloudsek.com/knowledge-base/open-source-attack-surface-management).
- GitHub-dorking tools are dead/unlicensed (GitDorker: no licence, last commit 2021; GitGot: last commit 2024) — [GitDorker](https://github.com/obheda12/GitDorker); [GitGot](https://github.com/BishopFox/GitGot).

### Inferences
Ranked list of genuine OSS gaps (largest first):
1. **Stealer-log / breach / closed-forum data acquisition** — no open corpus; framework only (AIL).
2. **Takedown execution** (registrar/host/app-store/social abuse reporting and tracking) — nothing in OSS.
3. **Fake mobile app and social/executive impersonation monitoring** — only scrapers and username lookups.
4. **Outside-in vendor security-ratings engine and fourth-party mapping** — nothing; only signals.
5. **Asset attribution / ownership confidence** ("is this IP/domain really the customer's?") — every OSS tool assumes seeds are correct; no project models attribution evidence.
6. **Historical passive DNS / WHOIS / internet-scan datasets** — commercial feeds only.
7. **Context-aware risk scoring & cross-surface correlation** — inputs free, engine absent/gated.
8. **Continuous public-code-leak discovery** (as opposed to scanning a known repo).
9. **Agentic, continuous EASM+DRP analyst** — OSS agents target one-off pentests.
10. **Enterprise plumbing** — multi-tenant RBAC, SLA/ticketing, compliance reports (present only in paid tiers of OpenCTI/DefectDojo/TheHive).

### Gaps
- Items 2, 5 and 6 are conclusions from absence in the repos/searches reviewed; I did not run dedicated searches for "open source takedown automation" or "open passive DNS dataset", so small projects may exist.
- Several "gap" statements rest on vendor-authored sources that benefit from emphasising OSS limits.

## Licence changes and project deaths in 2024–2026 that matter

### Takeaway
At least a dozen relevant building blocks changed status in the window: BBOT went AGPL (Nov 2025), Kùzu, Nosey Parker, fingerprintx, CAI, old TheHive, OpenClarity, LLM Guard and ransomwatch were archived, Gitleaks was superseded by Betterleaks, Telethon left GitHub, CloudQuery closed key plugins, and Trivy suffered a supply-chain compromise. Dependency choices need a licence- and health-watch process.

### Cited Findings
| Date | Project | Event | Source |
|---|---|---|---|
| Aug 2023 (pre-window, still decisive) | Wappalyzer | Went private; community forks continue (enthec GPL-3.0; HTTP Archive fork) | [enthec/webappanalyzer](https://github.com/enthec/webappanalyzer) |
| 2024 | CloudQuery | Several plugins moved to premium/closed; AWS/GCP/Azure open-core; CLI login required for premium | [CloudQuery blog](https://www.cloudquery.io/blog/announcing-premium-plugins) |
| May 2024 | ScoutSuite | Last release/commit 5.14.0 (2024-05-10) — effectively dormant | [ScoutSuite](https://github.com/nccgroup/ScoutSuite) |
| 2024 (ongoing) | Elasticsearch | LICENSE now triple AGPL-3.0 / SSPL / ELv2 | [elasticsearch LICENSE](https://github.com/elastic/elasticsearch) |
| 2025 | Redis | "Starting with Redis 8… tri-licensing model" | [redis LICENSE](https://github.com/redis/redis) |
| 2025-09-04 | LeakIX l9explore | Archived | [l9explore](https://github.com/LeakIX/l9explore) |
| 2025-10-10 | Kùzu | Repo archived; company acquired by Apple; community fork LadybugDB (MIT) | [The Register](https://www.theregister.com/2025/10/14/kuzudb_abandoned/); [LadybugDB](https://github.com/LadybugDB/ladybug) |
| 2025-11-03 | BBOT | LICENSE replaced in commit "agpl" → AGPL-3.0 | [BBOT LICENSE history](https://github.com/blacklanternsecurity/bbot/commits/stable/LICENSE) |
| 2025–26 | CT ecosystem | Let's Encrypt RFC 6962 logs EOL → static-CT API; older CT monitors must be updated | [Let's Encrypt](https://letsencrypt.org/2025/08/14/rfc-6962-logs-eol.html) |
| 2026-02-21 | Telethon | GitHub repo archived; moved to Codeberg | [Telethon](https://github.com/LonamiWebs/Telethon) |
| 2026-03-03 | ransomwatch | Archived | [ransomwatch](https://github.com/joshhighet/ransomwatch) |
| Mar 2026 | Gitleaks → Betterleaks | Creator launched MIT successor under Aikido sponsorship; Gitleaks "stable" | [Aikido](https://www.aikido.dev/blog/betterleaks-gitleaks-successor) |
| 19–22 Mar 2026 | Trivy | Malicious v0.69.4–0.69.6 and hijacked `trivy-action`/`setup-trivy` tags (CVE-2026-33634) | [GHSA-69fq-xp46-6x23](https://github.com/aquasecurity/trivy/security/advisories/GHSA-69fq-xp46-6x23) |
| 2026-03-30 | mcp-for-security | Archived | [repo](https://github.com/cyproxio/mcp-for-security) |
| 2026-04-24 | Nosey Parker, fingerprintx | Both archived by Praetorian; Nosey Parker "Replaced by Titus"; nerva is Praetorian's active fingerprinting tool | [noseyparker](https://github.com/praetorian-inc/noseyparker); [fingerprintx](https://github.com/praetorian-inc/fingerprintx); [nerva](https://github.com/praetorian-inc/nerva) |
| 2026-05-29 | OpenClarity | Archived | [openclarity](https://github.com/openclarity/openclarity) |
| 2026-07-09 | LLM Guard | Archived | [llm-guard](https://github.com/protectai/llm-guard) |
| 2026-08-28 | CAI (Alias Robotics) | Archived, consolidated into a single archival commit; research-only licence for Alias code | [CAI](https://github.com/aliasrobotics/cai) |
| Oct 2026 | ARTEX | Original repo taken down after abuse; forks persist | [Google GTIG](https://cloud.google.com/blog/topics/threat-intelligence/artex-and-friends-enter-agentic-offensive-frameworks) |
| 2026-10-26 (archivedAt) | TheHive 3/4 | Old AGPL repo archived; v5+ commercial with registration-gated free community licence | [TheHive repo](https://github.com/TheHive-Project/TheHive); [StrangeBee docs](https://docs.strangebee.com/thehive/installation/licenses/about-licenses/) |
| Dec 2026 | reNgine | 3.0 complete rewrite, not backward compatible with 2.x | [release notes](https://newreleases.io/project/github/yogeshojha/rengine/release/v3.0.0) |
| n/a (standing) | Source-available traps | n8n (Sustainable Use), OpenCVE (BSL 1.1), secator (BSL 1.1), Memgraph (BSL), ArangoDB/SurrealDB/Restate (BSL), Sn1per (custom EULA), WPScan (commercial licence for commercial use), Nmap (NPSL), ScopeSentry (commercial licence required), SysReptor (community licence) | repo LICENSE files linked in sections above |

### Inferences
- Patterns: (1) vendor-backed single-company projects are the ones that change licence or get archived (Kùzu, CAI, Nosey Parker, CloudQuery, TheHive, BBOT); (2) foundation-governed projects (OWASP, CNCF, OpenSSF, CIRCL, ASF, LF) were stable through the window; (3) successors usually appear within months (Titus, nerva, Betterleaks, LadybugDB) but under different names/APIs.
- Practical rule for the build: prefer foundation-governed or MIT/Apache components, wrap every external tool behind an internal adapter interface so it can be swapped, vendor/pin releases with hash verification, and monitor LICENSE-file diffs and archive flags automatically.

### Gaps
- Exact date when Semgrep/Opengrep, ZAP sponsorship and Faraday licensing changed (if at all) in the window was not researched.
- TheHive archive-date conflict (Dec 2025 per secondary source vs Oct 2026 per GitHub API) is unresolved.
- The list is limited to projects I queried; other relevant archivals may have occurred.
