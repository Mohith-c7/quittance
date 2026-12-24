# ShadowMap (Security Brigade) — module-by-module product teardown, as of December 2026

> **Correction, 2026-12-24:** ShadowMap does re-check an alert on demand after a fix and closes it only on proof. See
> "Correction" in `docs/decisions/0001-product-idea.md`. Statements below that suggest otherwise are out of date.

**Product identity check (read first).** Confirmed: "ShadowMap" is the external attack surface management (EASM) / digital risk protection / external exposure management platform built and operated by Security Brigade InfoSec Pvt Ltd (Mumbai). It is a large multi-module security product (9 modules in 4 families, plus 7 named "capabilities"). It is not a different product. — [shadowmap.com](https://shadowmap.com/), [platform](https://shadowmap.com/platform/)

**Research caveats.**
- Almost everything below is vendor-published (shadowmap.com, docs.shadowmap.com, securitybrigade.com). I found no independent reviews and no analyst coverage. Treat statistics as vendor claims.
- Pages were read through a summarising fetch tool, so short quoted phrases are as the tool returned them; long passages are paraphrased.
- Many vendor pages state their own "as of August 2026" date; the site appears to have been substantially rewritten in 2026. Pages not fetched (so not covered in detail): Brand Protection main page, Domain Monitoring, Threat Intelligence Platform, Regulatory Intelligence, Digital Risk Protection, Use Cases, Customers index, Partners, Managed Services, datasheets, individual competitor comparison pages, docs sub-pages other than the index and FAQ.

---

## 1. What is the complete list of ShadowMap modules/features, and how does each work?

### Takeaway
ShadowMap sells one licence containing 9 modules in 4 families (Exposure: Attack Surface, Brand Protection, Data Exposure; Intelligence: Dark Web, Threat Intelligence, Threat Feeds; Validation: CART; Operations: Vendor Risk Management, Unified Console), plus 7 cross-cutting "capabilities" (Domain Monitoring, Phishing Takedown, AI Review, Security Ratings, Regulatory Intelligence, Digital Risk Protection, Quantum Readiness). Its claimed differentiator is the last mile: it live-tests findings (leaked keys, leaked passwords, open ports, cloud identities) and files takedowns, rather than only listing exposures.

### Cited Findings

**Platform shape and headline numbers**
- 4 module families; 97 curated intelligence feeds; 95 native integrations in 17 categories; 21 sources feeding the Action Center; reports retained 13 months; "150+ enterprises". — [Platform](https://shadowmap.com/platform/)
- Homepage stats: 290+ ransomware leak sites tracked; 12B+ breach records; 95 integrations; 150+ enterprises. — [Home](https://shadowmap.com/)
- Module IDs on the site: ASI-01 Attack Surface, BRP-01 Brand Protection, DEX-01 Data Exposure, DRK-01 Dark Web, INT-01 Threat Intelligence, INT-02 Threat Feeds, VAL-01 CART, VRM-01 Vendor Risk Management, CON-01 Unified Console. — [Home](https://shadowmap.com/)
- Four-stage loop: Discover (hourly-to-weekly checks, agentless) → Enrich (threat-intel context) → Validate (safe, authorised probing) → Act (alerts, escalation). — [Platform](https://shadowmap.com/platform/)
- Docs data model: assets are things attributed to the organisation; findings are issues tied to assets, each with a severity and a separate status; Alerts consolidate findings across modules into one deduplicated queue. — [Docs](https://docs.shadowmap.com/)
- Data sources per docs FAQ: active scanning (DNS resolution, port scanning, web crawling, technology fingerprinting) plus passive intelligence (Certificate Transparency logs, passive DNS, dark-web forums and marketplaces, Telegram, breach databases, stealer-log dumps, curated threat feeds). — [Docs FAQ](https://docs.shadowmap.com/reference/faq)
- Cadence: scanning is continuous and never manually triggered; some checks hourly, others daily or weekly. — [Docs FAQ](https://docs.shadowmap.com/reference/faq)
- Conflict on seeding: marketing says discovery needs "no seed list" and starts from primary domain and brand names — [Attack Surface](https://shadowmap.com/attack-surface-management/); docs say an administrator sets seed domains and brand keywords at onboarding and discovery "expands from those seeds automatically" — [Docs FAQ](https://docs.shadowmap.com/reference/faq). These are compatible (minimal seed, no asset list), but "no seed" is marketing shorthand.
- Conflict on cadence: a search snippet from older/alternate vendor pages (beta.shadowmap.com / securitybrigade.pages.dev) says "full external rediscovery every 24 hours"; the current site says "hourly to weekly" by source. — [securitybrigade.pages.dev/shadowmap](https://securitybrigade.pages.dev/shadowmap); [Platform](https://shadowmap.com/platform/)

**Module 1 — Attack Surface (ASI-01)**
- Described as continuous discovery of external assets, ports, services, mobile apps and cloud exposures, prioritised by exploitability. — [Home](https://shadowmap.com/)
- Docs sub-modules: Asset Inventory, Web and mobile apps, API endpoints, SSO, Cloud IAM, Open ports, Network services, Technology stack, SSL certificates, JS trackers, Links & redirects, CMDB reconciliation. — [Docs](https://docs.shadowmap.com/)
- Discovery inputs: WHOIS registrant data, IP space, certificate chains; subdomains via passive DNS, certificate transparency, brute-force resolution, crawling, reverse DNS; wildcard echoes stripped; only responding hosts kept. — [Attack Surface](https://shadowmap.com/attack-surface-management/)
- Domain posture grading: SPF, DKIM, DMARC, DNSSEC, CAA, MTA-STS, open resolvers, domains near lapse. — [Attack Surface](https://shadowmap.com/attack-surface-management/)
- Ports: banner, product, version, CPE captured; each port gets a verdict (Exploitable / Unauth / Live) and a 0–100 exploitability score; remote-access, file-sharing and database ports flagged on sight. — [Attack Surface](https://shadowmap.com/attack-surface-management/)
- Vulnerabilities: CVE applicability inferred from detected versions; a vulnerability-intelligence table shows CVE, CVSS, known-exploited flag, exploit activity, affected assets, priority score; CVE matches are ranked by EPSS and known-exploited status before any probe. — [Platform](https://shadowmap.com/platform/); [CART](https://shadowmap.com/continuous-automated-red-teaming/)
- SSO/login surfaces: each identity-provider integration attributed to provider and tenant, scored on redirect and protocol security. — [Attack Surface](https://shadowmap.com/attack-surface-management/)
- Mobile apps: Google Play and Apple App Store monitored; binaries statically analysed for hardcoded secrets, embedded credentials, manifest/permission issues, called endpoints. — [Attack Surface](https://shadowmap.com/attack-surface-management/)
- Cloud storage and certificates: brand-derived bucket names tested across S3, Azure Blob, GCS, DigitalOcean Spaces; certificates flagged expired / expiring / weak-key / self-signed / wildcard. — [Attack Surface](https://shadowmap.com/attack-surface-management/)
- Origin and virtual-host detection: probes candidate origin IPs (from historic DNS, CT, hosting neighbourhood, public scan data) with the customer hostname in Host header and SNI, and requires two matching views ("positive-evidence"); finding types `origin_exposure` and `internal_application_exposure`; unprobed addresses are marked "unprobed", not clean. — [Attack Surface](https://shadowmap.com/attack-surface-management/)
- Compromise indicators: defacements, web shells, persistence implants; IPs checked against public blocklists with shared-CDN noise separated. — [Attack Surface](https://shadowmap.com/attack-surface-management/)
- Cloud Sources (optional): read-only keys for AWS, Azure, GCP, Oracle, Cloudflare, Linode, DigitalOcean, used to reconcile assets the internet cannot see. — [How it works](https://shadowmap.com/platform/how-it-works/)
- CMDB reconciliation: upload an Excel or CSV register; each record matched by host, path, port, scheme and labelled Matched / Offline / Shadow IT; re-runs daily and emails results. — [Attack Surface](https://shadowmap.com/attack-surface-management/)
- Vendor statistics (anonymised 2026 engagements): 30–60% more external assets than the internal inventory held on first scans; one logistics customer went from 1,286 responding hostnames to 572 logical applications to 19 surfaced for week-one action; 21 of 109 cloud accounts sat outside central enrolment. — [Attack Surface](https://shadowmap.com/attack-surface-management/)

**Module 2 — Brand Protection (BRP-01)** (plus capabilities Domain Monitoring and Phishing Takedown)
- Described as detecting domain spoofs, social impersonation, phishing kits and look-alike apps for takedown. — [Home](https://shadowmap.com/)
- Docs sub-modules: Phishing & impersonations, Domain squatting, Fake apps, Executive monitoring, Social media. — [Docs](https://docs.shadowmap.com/)
- Sources: domain registration feeds, social-platform APIs, app stores, phishing-kit feeds. — [How it works](https://shadowmap.com/platform/how-it-works/)
- Takedown scope: phishing/impersonation sites, fake or cloned mobile apps, squatted domains, impersonating social accounts, exposed code repositories, open storage buckets, exposed containers, leaked files, leaked API keys. — [Phishing Takedown](https://shadowmap.com/phishing-takedown/)
- Process: customer raises a request from a finding with a mandatory attestation; a ShadowMap analyst approves every request before the first notice; ShadowMap sends notices to hosts, registrars, CDNs; phishing is also filed with Google Safe Browsing, Microsoft SmartScreen, PhishTank and URLhaus. — [Phishing Takedown](https://shadowmap.com/phishing-takedown/)
- Escalation at Critical priority: reminder after two days, escalation to parent provider and a legal contact on day five. — [Phishing Takedown](https://shadowmap.com/phishing-takedown/)
- Completion is confirmed by an hourly external probe that must find the target dead across at least four hours; "A parking page never counts as a removal." — [Phishing Takedown](https://shadowmap.com/phishing-takedown/)
- Timing: "4-48h" from notice dispatch to removal depending on case type (a range, not a median); no success-rate percentage is published. — [Phishing Takedown](https://shadowmap.com/phishing-takedown/)
- Provider directory: 86 provider relationships across 12 types (hosting, registrar, CDN, social platform, app store, code platform, cloud storage, marketplace, paste/forum, developer registries, search engine, other/blocklists), as of August 2026. — [Phishing Takedown](https://shadowmap.com/phishing-takedown/)
- Homepage demo case: fake login page found 03:34, AI Review scored it 940/1,000, takedown requested 09:40, removed 20h40m after the request (26h46m end to end). This is labelled a demo customer. — [Home](https://shadowmap.com/)
- Takedown enforcement is a customer-tier feature: trial/POC, red-team, partner and vendor accounts can view findings but cannot dispatch takedowns. — [Docs FAQ](https://docs.shadowmap.com/reference/faq)

**Module 3 — Data Exposure (DEX-01)**
- Docs sub-modules: Leaked credentials, Code repositories, Files, APIs, S3 buckets, Docker containers, Shortened URLs, Elasticsearch. — [Docs](https://docs.shadowmap.com/)
- Public code: GitHub repos and Gists, GitLab projects and Snippets, Stack Overflow posts; attribution via commit metadata, author email domains, fork lineage, internal identifiers. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)
- Containers: public Docker Hub images unpacked layer by layer. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)
- Mobile/web front ends: hardcoded keys in APK/IPA files and crawled web source; publicly readable Firebase databases. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)
- Cloud storage/datastores: open S3, GCS, Azure Blob, DigitalOcean Spaces; unauthenticated Elasticsearch and MongoDB. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)
- Exposed APIs: Swagger/OpenAPI specs, GraphQL introspection, staging APIs answering in production. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)
- Short links: bit.ly, TinyURL, t.co, goo.gl resolving to organisational systems. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)
- Documents: Scribd uploads, Hybrid Analysis sandbox files, paste-site and forum mentions. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)
- Internal tools left public (Jenkins, Jira, Confluence, GitLab CE) found via Shodan and Censys. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)
- Live probe: each leaked key is tested read-only against its provider; status Live / Dead / Unexpired / Expired / Inconclusive; blast radius graded Critical-to-None with a 0–100 score; keys with no provider endpoint (connection strings, raw private keys, vault tokens) are "Not Applicable". The page does not list which providers are probed. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)
- Vendor statistic: 5–15 active secrets found in the first 30 days; steady state runs lower. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)
- Positioning line: "Secret scanning stops at your organisation boundary" (i.e. native GitHub/GitLab scanning misses personal and contractor namespaces). — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)

**Module 4 — Dark Web (DRK-01)**
- Docs sub-modules: Breaches, Discussions, Compromised users and computers, Cookies, Tokens, Cards, Wallets, Autofills, Browser history, Telegram conversations. — [Docs](https://docs.shadowmap.com/)
- Sources named: forums XSS, Exploit and "the Breached successors"; ransomware leak and auction sites; cybercrime Telegram channels; card shops and free dumps; stealer logs from RedLine, Raccoon, Vidar, Lumma. — [Dark Web](https://shadowmap.com/dark-web-monitoring/)
- Corpus: 12B+ breach and credential records; about 41TB of retained raw source material, re-parsed as extraction improves; 26 stealer families tracked. — [Dark Web](https://shadowmap.com/dark-web-monitoring/)
- Device cases: all artefacts from one infected machine held together (hostname, OS build, user, IP, antivirus at infection, admin rights, stealer family). — [Dark Web](https://shadowmap.com/dark-web-monitoring/)
- Session cookies are separated into live vs expired and tagged with the sign-in they unlock (Azure AD, ADFS, Okta, Google Workspace, AWS console, VPN, Citrix, Remote Desktop). — [Dark Web](https://shadowmap.com/dark-web-monitoring/)
- Cards: scoped to customer-registered BINs; "We never buy a card to find this out." — [Dark Web](https://shadowmap.com/dark-web-monitoring/)
- Credential Checks: after connecting Microsoft Entra ID, leaked passwords are tested against Microsoft sign-in; outcomes works / wrong / blocked by MFA / locked or disabled; stays within Smart Lockout thresholds; no directory permissions needed. — [Dark Web](https://shadowmap.com/dark-web-monitoring/)
- Automated Mitigation: subdomain rules can auto-close credentials for decommissioned or rotated systems. — [Dark Web](https://shadowmap.com/dark-web-monitoring/)
- Vendor statistics: 200–800 stealer-log credentials in a typical first scan; a mobile-operator case went "From 57,300 leaked credential records to 23 accounts". — [Dark Web](https://shadowmap.com/dark-web-monitoring/); [Home](https://shadowmap.com/)

**Module 5 — Threat Intelligence (INT-01)**
- Curated threat-actor profiles, campaigns and TTPs mapped to industry, geography and tech stack. — [Home](https://shadowmap.com/)
- Docs sub-modules: Threat actors, Malware, Ransomware families, Campaigns, IOCs, CVEs, MITRE ATT&CK. — [Docs](https://docs.shadowmap.com/)
- Sources: OSINT, dark-web sources, vendor feeds, government CERTs, proprietary research. — [How it works](https://shadowmap.com/platform/how-it-works/)

**Module 6 — Threat Feeds (INT-02)** (includes capability Regulatory Intelligence)
- Ransomware victim posts, breach dumps and access-broker sales triaged against the customer profile, plus early incident signals, AI-summarised cyber news, media mentions and regulatory intelligence. — [Platform](https://shadowmap.com/platform/)
- Docs sub-modules: Threat Feed, Cyber News, Media Monitoring, Regulatory Intelligence, Early Signals; "available only when enabled for your company". — [Docs](https://docs.shadowmap.com/)
- 97 curated feeds, normalised and deduplicated over a 90-day rolling window; relevance scored by deterministic rules against assets, brands, vendors, sectors and intelligence requirements. — [How it works](https://shadowmap.com/platform/how-it-works/)
- Regulatory feed screen shows advisories from RBI, CERT-In, NIST and OCC classified by geography, severity and topic. — [Platform](https://shadowmap.com/platform/)

**Module 7 — CART, Continuous Automated Red-Teaming (VAL-01)**
- Docs sub-modules: Alert queue, IP reputation, Vulnerability overview. — [Docs](https://docs.shadowmap.com/)
- Leaked keys: read-only check against the provider; a successful check lists the permissions the key carries; "No data is read or changed." — [CART](https://shadowmap.com/continuous-automated-red-teaming/)
- Cloud IAM prober: tests anonymously exposed Cognito identity pools, Amplify configs, Firebase database URLs, GCP service-account keys, Azure SAS tokens; results Exploitable / Unauth / Safe with measured blast radius; walks IAM privilege-escalation paths and storage path traversal. — [CART](https://shadowmap.com/continuous-automated-red-teaming/)
- Open Ports prober: Exploitable / Unauth / Live with 0–100 score. — [CART](https://shadowmap.com/continuous-automated-red-teaming/)
- Web and API: OWASP Top 10 coverage with screenshots and reproduction steps, running continuously; business-logic work goes to Security Brigade human testers. — [CART](https://shadowmap.com/continuous-automated-red-teaming/)
- Safety model: per-finding-class non-destructive probe logic; customer-set exclusions (IPs, ranges, domains, ASNs); depth Non Intrusive / Light / Full per asset group; rate limits; scan windows; no free-text target field (attributed inventory only); every request carries an audit identifier visible in the customer's own logs. — [CART](https://shadowmap.com/continuous-automated-red-teaming/)
- Vendor statistic: 8–15% of exposures selected for validation were confirmed exploitable. — [CART](https://shadowmap.com/continuous-automated-red-teaming/)
- Regulatory hook: the page says SEBI CSCRF DE.DP.S4 guideline 2 makes CART mandatory for MIIs and Qualified REs. — [CART](https://shadowmap.com/continuous-automated-red-teaming/)

**Module 8 — Vendor Risk Management (VRM-01)**
- Docs sub-modules: Vendor ratings, Vendor directory, Assessment requests. — [Docs](https://docs.shadowmap.com/)
- Outside-in assessment using the same categories, maths and A–F bands as the customer's own estate. — [VRM](https://shadowmap.com/third-party-risk-management/)
- Monitored per vendor: category scores, breaches, dark-web and Telegram discussion, phishing pages, vulnerabilities, ransomware matches, compromised third-party scripts, exposed admin interfaces, credential records, and hosting/DNS/mail/certificate/authentication providers. — [VRM](https://shadowmap.com/third-party-risk-management/)
- Concentration view: maps upstream providers each vendor resolves to (example: one hosting provider serving 19 of 64 vendors). — [VRM](https://shadowmap.com/third-party-risk-management/)
- Onboarding: catalogue vendors are rated immediately; others are onboarded on request by the ShadowMap team within 24 hours. — [VRM](https://shadowmap.com/third-party-risk-management/)
- Questionnaires: ShadowMap does not send questionnaires; it attaches dated outside-in evidence to supplier-signed SIG and CAIQ responses. Vendors are "never contacted or sent questionnaires". — [VRM](https://shadowmap.com/third-party-risk-management/); [Security Ratings](https://shadowmap.com/security-ratings/)
- Vendor remediation path: findings routed via ticketing or a scoped vendor login that "shows only its own data". — [VRM](https://shadowmap.com/third-party-risk-management/)
- Outputs: per-vendor PDF report and category-score CSV; portfolio export with week-by-week score history; daily vendor-risk digest. — [VRM](https://shadowmap.com/third-party-risk-management/)

**Module 9 — Unified Console (CON-01)**
- Dashboard and Action Center ranking open findings from 21 sources, confirmed-live first; also Asset Explorer, Executive Posture, Security Rating with peer benchmarking, Value Narrative, SLA Violations. — [Platform](https://shadowmap.com/platform/)
- Docs add: Takedown requests page under Dashboard; Reports module with scan history and downloads; Universal Search; Exports; Settings for Members, Teams, Cloud Sources, SLA policies, Integrations, Scan profiles. — [Docs](https://docs.shadowmap.com/)
- Reporting: daily and weekly executive summaries as editable PowerPoint; full and differential scan reports as PDF; Excel workbooks by email; 13-month retention. — [Platform](https://shadowmap.com/platform/)
- SLA policies route findings to chat, ticketing or paging and escalate through up to four levels; the SLA clock starts at discovery. — [Attack Surface](https://shadowmap.com/attack-surface-management/)
- Statuses include Investigating, Closed, Accepted Risk, False Positive, To Be Closed; a closed finding seen live again reopens. — [Docs FAQ](https://docs.shadowmap.com/reference/faq)
- Mobile alerts pushed to analysts' phones. — [Platform](https://shadowmap.com/platform/)

**Capability — Security Ratings**
- 0–100 score mapped to A (90–100), B (80–89), C (70–79), D (60–69), F (0–59). — [Security Ratings](https://shadowmap.com/security-ratings/)
- Eight equally weighted categories: Vulnerability Management, Network Security, Application Security, Encryption & Certificates, Email & DNS Security, Dark Web & Threat Intelligence, Data Exposure, Brand Protection. — [Security Ratings](https://shadowmap.com/security-ratings/)
- Algorithm: each category is the geometric mean of sub-scores; findings weighted by severity, recency, remediation and triage activity; overall is the unweighted mean. — [Security Ratings](https://shadowmap.com/security-ratings/)
- Benchmark against up to five chosen peers. — [Security Ratings](https://shadowmap.com/security-ratings/)

**Capability — AI Review (the only AI feature documented)**
- An AI triage layer that writes four fields per finding: verdict, AI score 0–1,000 (priority), AI confidence %, and a plain-language note; plus tags from a controlled vocabulary. — [AI Review](https://shadowmap.com/ai-review/)
- Verdicts: Confirmed Exposure, Needs AI Review, Likely False Positive, Benign; the last two go to a reversible "Filtered by AI" queue. — [AI Review](https://shadowmap.com/ai-review/)
- "Nothing it dispositions is ever deleted, and a human ruling always overrides it." — [AI Review](https://shadowmap.com/ai-review/)
- Coverage: Data Leaks (repos, files, APIs, credentials, S3, Docker), Dark Web (breaches, discussions, Telegram), Brand Protection (phishing, squatting, social, fake apps), Alerts, mobile apps, Threat Feed noise, Media Monitoring relevance/sentiment, Cyber News story grouping and ~150-word summaries. — [AI Review](https://shadowmap.com/ai-review/)
- Rules-only surfaces (no AI scoring): SSO, SSL Certificates, Web Applications, JavaScript Trackers, Links and Redirects, Network Services, Vendor Risk Management, Automated Mitigation. — [AI Review](https://shadowmap.com/ai-review/)
- Model, provider, accuracy, data handling and training use are not disclosed; no chatbot, copilot, agent or MCP feature is mentioned. — [AI Review](https://shadowmap.com/ai-review/)
- Vendor examples (code repositories, August 2026): a bank at roughly 10,000 repos to about 30 critical; a manufacturer at about 2,000 to about 200 actionable. — [AI Review](https://shadowmap.com/ai-review/)

**Capability — Quantum Readiness**
- Outside-in assessment of TLS and SSH hybrid post-quantum key exchange (names X25519MLKEM768 and mlkem768x25519-sha256) across the customer estate and monitored vendors. — [Quantum Readiness](https://shadowmap.com/quantum-readiness/)
- Host points: Hybrid preferred 100, Hybrid supported 80, Classical only 30, No TLS 1.3 0; averaged to a 0–100 score with A–F grade, kept separate from the Security Rating. — [Quantum Readiness](https://shadowmap.com/quantum-readiness/)
- Maps results to CERT-In advisory CIAD-2026-0063; does not produce a CBOM; internal systems are not covered. — [Quantum Readiness](https://shadowmap.com/quantum-readiness/)

**Integrations and interfaces**
- 95 integrations across SIEM (Splunk, Sentinel, QRadar, Elastic, Google SecOps and others), SOAR (Cortex XSOAR, Tines, Splunk SOAR, Swimlane, Torq, D3), EDR/XDR, ticketing (Jira, ServiceNow, Linear, Freshservice and others), communications (Slack, Teams, PagerDuty and others, including Indian SMS providers MSG91 and Exotel), cloud sources, CSPM, source control, DevSecOps, IdP, IGA/PAM, secrets managers, vulnerability management (Nucleus, Vulcan), TI sharing (MISP, OpenCTI, ThreatConnect, VirusTotal, EclecticIQ), WAF/CDN, CASB/DLP, workflow automation (Zapier, n8n, Power Automate). — [Platform](https://shadowmap.com/platform/)
- Read-only REST API (findings, asset inventory, scan sessions, vendor-risk export), signed webhooks, syslog/CEF. — [Platform](https://shadowmap.com/platform/)
- RBAC, SSO (SAML/OIDC), audit log, unlimited users. — [Pricing](https://shadowmap.com/pricing/)

### Inferences
- ShadowMap is architected as one correlated exposure model with a single ranked queue, so its "product" is really prioritisation plus proof (live probe) plus removal (takedown), layered on fairly standard EASM/DRP collection.
- Most collection techniques described (CT logs, passive DNS, brute-force DNS, port scanning, tech fingerprinting, public-repo secret scanning, Docker layer unpacking, APK static analysis, bucket-name permutation, dnstwist-style look-alike matching, Shodan/Censys lookups) are the kind that have well-known open-source equivalents; the hard-to-replicate parts are the 41TB stealer-log/breach corpus, the takedown provider relationships, the attribution logic, and the analyst-tuned triage.
- The 95-integration count likely includes many thin alert-forwarding connectors; the pages list destinations by name but describe depth only for ticketing, chat, paging, SIEM and cloud sources.
- "Digital Risk Protection" and "Domain Monitoring" appear to be marketing landing pages over existing modules rather than separate modules (they are listed under "Capabilities", not "Modules").

### Gaps
- Not fetched, so no detail: the Brand Protection main page (social platforms covered, executive monitoring method), Threat Intelligence Platform page (actor count, IOC volume, STIX/TAXII), Regulatory Intelligence page, Value Narrative and Executive Posture docs.
- The list of secret/key providers that are live-probed is not published on the pages read.
- The "21 sources" feeding the Action Center and the 97 feeds are not enumerated on the pages read.
- Docs list "Assessment requests" under VRM, while marketing says vendors are never sent questionnaires; I could not determine what an assessment request is.
- Count of forums, Telegram channels and (on the Dark Web page) leak sites is not given beyond the homepage "290+ ransomware leak sites".

---

## 2. Who is Security Brigade, and who are ShadowMap's target and named customers?

### Takeaway
Security Brigade is a bootstrapped-looking (no funding found) Mumbai offensive-security services firm founded in 2006 by Yash Kadakia, CERT-In empanelled since 2008, with 150+ staff and offices in Mumbai, London, New York and Singapore; ShadowMap shipped in 2016 out of its internal tooling. ShadowMap claims 150+ enterprise customers concentrated in BFSI, government, technology and regulated sectors, but names none of them.

### Cited Findings
- Legal name Security Brigade InfoSec Private Limited; HQ Mumbai; founded 2006; "CERT-In empanelled since 2008". — [securitybrigade.com](https://www.securitybrigade.com/)
- 150+ security professionals; 6,700+ assessments delivered; 1,000+ enterprise clients; clients in 17 countries; offices in Mumbai, London, New York, Singapore. — [securitybrigade.com](https://www.securitybrigade.com/)
- Founder: Yash Kadakia. — [About](https://shadowmap.com/about/)
- A vendor profile page lists Kadakia as "Founder & CEO, ShadowMap Limited" and says he grew Security Brigade to a team of 100+ (an older figure than 150+). — [Yash Kadakia profile](https://shadowmap.com/yash-kadakia/)
- ShadowMap shipped in 2016 and won DSCI's Innovation Award for Most Innovative Product in Cyber Security in 2017. — [About](https://shadowmap.com/about/)
- ShadowMap began as a "nights & weekend project" in Security Brigade's R&D labs (older vendor page). — [securitybrigade.pages.dev/shadowmap](https://securitybrigade.pages.dev/shadowmap)
- "ISO 27001-certified delivery" is claimed for Security Brigade. — [securitybrigade.com](https://www.securitybrigade.com/)
- Sister products: B-52 (agentic penetration testing, b52security.com) and Lemon (assessment delivery platform). — [securitybrigade.com](https://www.securitybrigade.com/)
- Services business: red team, network/web/mobile/API pentest, cloud assessment, code review, AI security testing, OT/SCADA, incident and ransomware response, plus Indian compliance audits (CERT-In, RBI, SEBI CSCRF, IRDAI, NPCI/UPI, UIDAI, DPDP) and PCI DSS, ISO 27001, SOC 2. — [securitybrigade.com](https://www.securitybrigade.com/)
- Security Brigade (services) client logos: ICICI Bank, NPCI, HDFC, Mahindra, Aditya Birla, PhonePe, Pernod Ricard, Swiggy, Asian Paints, Yes Bank, Tata Play, Larsen & Toubro, Voltas, DHL Express, Etihad Airways, Amazon Pay, Go Digit, Pharmeasy, BillDesk, Jubilant Foods, UltraTech, Titan, Infosys, Capgemini, Groww, Sephora. These are company-level logos, not stated ShadowMap customers. — [securitybrigade.com](https://www.securitybrigade.com/)
- ShadowMap customers: "150+ enterprises" across BFSI, government, technology and regulated industries; no named ShadowMap customers. — [About](https://shadowmap.com/about/)
- Published ShadowMap customer stories are anonymised: a mobile operator, a 1,430-agency partner network, a hospitality group (nine brands, eleven countries). — [Home](https://shadowmap.com/)
- Channel: delivered through NTT, Tata Communications and Noventiq. — [Home](https://shadowmap.com/)
- Partner page says ShadowMap is embedded in NTT's managed security portfolio across APAC and EMEA, delivered through Noventiq's managed cybersecurity practice, and lists Tata Communications with "16 joint engagements · since 2023". — [Partners (mirror)](https://securitybrigade.pages.dev/partners)
- Press: a 2020 Politico EU story on exposed European Parliament data found via the platform; Kadakia quoted by FT (2019), Economic Times (2019), Business Standard and Times of India (2024), CSO Online (21 Oct 2026), Forbes India and Fortune India (2026). — [News](https://shadowmap.com/news)
- G2 has a Security Brigade seller profile (Mumbai, founded 2006). — [G2](https://www.g2.com/sellers/security-brigade)

### Inferences
- The buyer is a CISO or SOC/threat-intel lead at an Indian regulated enterprise (bank, NBFC, insurer, market intermediary, telecom, government), plus mid-to-large enterprises reached through MSSP partners. Evidence: India-specific regulatory hooks (SEBI CSCRF, RBI, CERT-In advisories), INR per-vendor pricing, Indian SMS integrations, and the BFSI-heavy services client list.
- The services arm is the main moat and sales channel: ShadowMap is cross-sold to pentest/audit clients, and the managed-service tiers and "escalation to the red team" tie product to services.
- Two legal entity names appear (Security Brigade InfoSec Pvt Ltd on the site; "ShadowMap Limited" on the founder profile), suggesting a separate product entity exists or existed; I could not confirm its status.

### Gaps
- No funding round, investor, revenue or valuation information was found; one search returned nothing. Registrar filings were not checked.
- No named ShadowMap customer, and no independent confirmation of the "150+ enterprises" figure.
- NTT / Tata Communications / Noventiq partnerships are only vendor-stated; no press release from those partners was found.
- DSCI award is vendor-stated; not independently verified.
- LinkedIn company posts were not retrievable in this pass.

---

## 3. How is ShadowMap priced, packaged and deployed?

### Takeaway
Unusually for this market, ShadowMap publishes an entry price: from US$24,000 per year for one licence that includes every module, unlimited users and fair-use-unlimited takedowns, scaled by internet-facing IP count, vendors monitored and support model. It is delivered as agentless SaaS; no on-premises option, hosting region or data-residency statement is published.

### Cited Findings
- Starting price US$24,000 per year; final price depends on internet-facing IP count, number of vendors monitored and support model; IP count is confirmed by a discovery scan before the licence is finalised. — [Pricing](https://shadowmap.com/pricing/)
- Every licence includes all modules, unlimited users, 95 integrations, RBAC, SSO (SAML/OIDC), audit log, read-only API and signed webhooks, business-hours email/ticket support and engineer-led onboarding. — [Pricing](https://shadowmap.com/pricing/)
- No per-IP or per-vendor rate table is published; annual licences, multi-year on request. — [Pricing](https://shadowmap.com/pricing/)
- Standard licence includes 20 vendors; additional vendors cost roughly ₹30,000–40,000 per vendor per year, decreasing with volume; one portfolio scales to 2,000 monitored vendors. — [VRM](https://shadowmap.com/third-party-risk-management/)
- Takedowns are "Unlimited", "subject to fair use", with no per-notice charge and no monthly allowance. — [Phishing Takedown](https://shadowmap.com/phishing-takedown/)
- Managed-service add-ons: 24 analyst days per year; shared analyst one day a week (SME plans only); dedicated remote analyst (default for most enterprises); dedicated on-site analyst. Managed service adds triage, contractual takedown SLAs with a penalty clause, CART campaigns, quarterly sector briefings, custom dashboards, red-team escalation. — [Pricing](https://shadowmap.com/pricing/)
- Vendor's own stack comparison: six point products (Intruder, UpGuard, ZeroFox, SpyCloud, Recorded Future, Horizon3 NodeZero) total US$100,778/yr at floor and US$214,296/yr at Vendr medians, versus ShadowMap "from US$24,000". — [Alternative stack cost](https://shadowmap.com/compare/alternative-stack-cost/)
- Deployment: web application with login at app.shadowmap.com; "Nothing is installed and no agent is required"; optional read-only cloud keys. — [Home](https://shadowmap.com/); [Evaluate](https://shadowmap.com/evaluate/)
- Exported data is "licensed to you perpetually". — [Evaluate](https://shadowmap.com/evaluate/)
- Entry offer: free exposure snapshot on one apex domain; the 30-minute scoping call doubles as a demo and ends with a pricing letter. — [Home](https://shadowmap.com/); [Pricing](https://shadowmap.com/pricing/)
- No deployment model, data residency, hosting region, SOC 2 or ISO 27001 statement for ShadowMap appears on the pricing, evaluation, how-it-works or ratings pages. — [Pricing](https://shadowmap.com/pricing/); [Evaluate](https://shadowmap.com/evaluate/); [Security Ratings](https://shadowmap.com/security-ratings/)

### Inferences
- US$24,000 is the floor for a small estate; the vendor's own comparison concedes larger estates are quoted higher, and it compares its floor against competitors' medians, which flatters the multiple.
- All-modules-in-one-licence is a deliberate wedge against vendors that sell DRP, EASM, TPRM and takedowns as separate SKUs; the upsell is managed analyst time, not modules.
- Mixed USD and INR price points suggest the INR figures reflect the domestic price book and USD the international one.
- SaaS-only delivery is likely; a regulated Indian buyer needing in-country or on-prem hosting would have to ask.

### Gaps
- The JSON-LD on several pages declares six offers, but the six tiers are not itemised anywhere I read.
- No AWS or Azure Marketplace listing was found in search results; I did not query the marketplaces directly.
- Real transaction prices, discounting and renewal uplift are unknown.

---

## 4. What do customers and reviewers say?

### Takeaway
There is effectively no independent customer voice: I found no ShadowMap reviews on G2, Gartner Peer Insights, PeerSpot, Capterra or Reddit, and no analyst mention. All strengths below are vendor-claimed; "recurring complaints" cannot be established from public sources.

### Cited Findings
- G2 has a Security Brigade seller profile with no reviews (G2 says there are not enough reviews to provide buying insight). — [G2](https://www.g2.com/sellers/security-brigade)
- A web search for Gartner Peer Insights reviews returned pages only for other vendors; no ShadowMap or Security Brigade listing appeared. — [search result example: Gartner EASM market page](https://www.gartner.com/reviews/market/external-attack-surface-management/vendor/google)
- Vendor-published customer outcomes (anonymised): "Six thousand signals reduced to sixty-three actions" (partner agency network); 57,300 leaked credential records reduced to 23 accounts (mobile operator); "From nine working days to under an hour" (hospitality group). — [Home](https://shadowmap.com/)
- The vendor's news page lists no analyst coverage (Gartner, Forrester, IDC), awards after 2017, or product-launch press. — [News](https://shadowmap.com/news)

### Inferences
- The absence of reviews for a product claiming 150+ enterprise customers since 2016 suggests sales are relationship- and channel-led in India rather than via self-serve or review-site discovery; it also means a competitor with visible references and reviews would have an easy credibility edge.
- Vendor-claimed strengths are consistent across pages: noise reduction, validated ("confirmed-live") findings, takedowns included, single price.

### Gaps
- PeerSpot, Capterra, Reddit and LinkedIn were covered only by one combined search that returned no hits; I did not open each site directly, so a small number of reviews could exist.
- No customer complaints, churn signals or support-quality data were found anywhere.

---

## 5. What has changed recently (2025–2026)?

### Takeaway
ShadowMap publishes no changelog, release notes or roadmap, so recent change must be read off the site: a 2026 repositioning from "attack surface/DRP" to "external exposure management" with validation (CART) and AI Review at the centre, plus new-looking capabilities (Quantum Readiness, Regulatory Intelligence, Cloud IAM prober, origin detection) and a published price and competitor-comparison section dated August 2026.

### Cited Findings
- The blog has no product announcements, release notes or changelog; 14 posts run from 10 Mar 2026 to 5 Nov 2026, with a gap back to 2020 and no 2025 posts. — [Blog](https://shadowmap.com/blog/)
- 2026 blog themes: CTEM external half (10 Mar), working vs leaked credentials (24 Mar), prioritising unpatchable exposure (7 Apr, tagged AI Review), stealer logs vs combolists (29 Apr), CART vs BAS vs autonomous pentesting (13 May), EASM vs CAASM vs exposure management (9 Jun), "Digital risk protection is being absorbed" (23 Jun), switching vendors (7 Jul), security ratings limits (29 Jul), eMudhra CA compromise and vendor risk (21 Oct), PHP2Shell in industrial devices (5 Nov). — [Blog](https://shadowmap.com/blog/)
- Competitor positions, takedown provider counts, commitments and stack costs are all stated "as of August 2026". — [Compare](https://shadowmap.com/compare/); [Phishing Takedown](https://shadowmap.com/phishing-takedown/); [Evaluate](https://shadowmap.com/evaluate/)
- Quantum Readiness maps to a 2026 CERT-In advisory (CIAD-2026-0063), which dates the capability to 2026. — [Quantum Readiness](https://shadowmap.com/quantum-readiness/)
- Site structured data now describes the product as an "External exposure management platform". — [Home](https://shadowmap.com/)
- Security Brigade launched B-52, an agentic penetration-testing product, as a separate brand. — [securitybrigade.com](https://www.securitybrigade.com/)
- Site search on both shadowmap.com and securitybrigade.com reported "Search is unavailable right now" at time of reading. — [Home](https://shadowmap.com/)

### Inferences
- The March–November 2026 blog cadence, new comparison pages and published pricing indicate a deliberate 2026 go-to-market relaunch aimed at international buyers and at the CTEM / exposure-management category.
- Agentic AI investment at the company is going into B-52 (pentesting) rather than into ShadowMap, where AI is confined to triage and summarisation.

### Gaps
- No dated launch for AI Review, CART probers, Cloud IAM, origin detection or Regulatory Intelligence; I cannot say which shipped in 2025 versus 2026.
- No public roadmap. No LinkedIn or webinar announcements were retrieved.

---

## 6. What does ShadowMap visibly NOT do — gaps a CISO would notice?

### Takeaway
ShadowMap is strictly outside-in and stops at "validate and remove": it does not see internal or authenticated surfaces, does not fix anything inside the customer's environment, has a read-only API, limited identity validation (Entra ID only), undisclosed AI internals, no conversational/agentic layer, and no published assurance (SOC 2, residency, independent reviews). Its own comparison page concedes ratings and questionnaire-driven TPRM to other vendors.

### Cited Findings
- External only: docs cover only "internet-facing assets that belong to your organization"; internal assets and authenticated scanning are not addressed. — [Docs FAQ](https://docs.shadowmap.com/reference/faq)
- Outside-in discovery depends on what is reachable from the public internet; cloud coverage beyond that needs customer-supplied read-only keys. — [How it works](https://shadowmap.com/platform/how-it-works/)
- Validation limits: does not exploit for impact or pivot; recovered credentials are never used to access systems; validation only on already-attributed inventory; findings with no safe probe are "not probeable". — [How it works](https://shadowmap.com/platform/how-it-works/); [CART](https://shadowmap.com/continuous-automated-red-teaming/)
- CART excludes business logic, social engineering, assumed breach, physical and process testing; these go to the human red team (a paid service). — [CART](https://shadowmap.com/continuous-automated-red-teaming/)
- Credential Checks require Microsoft Entra ID; no other identity provider is described. — [Dark Web](https://shadowmap.com/dark-web-monitoring/)
- Remediation stays with the customer: key rotation is the owning team's job; removal "rotates nothing"; customer's own open buckets are a configuration fix, not a takedown. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/); [Phishing Takedown](https://shadowmap.com/phishing-takedown/)
- Takedowns are never automatic: an analyst approves every request; ransomware .onion leak sites, Telegram conversations and aggregated executive data cannot be removed; counter-notices are handed to the customer's counsel. — [Phishing Takedown](https://shadowmap.com/phishing-takedown/)
- No takedown success rate or median time is published (only a 4–48h range). — [Phishing Takedown](https://shadowmap.com/phishing-takedown/)
- Data Exposure covers public sources only; private repositories are not read; Postman is not mentioned among sources. — [Data Exposure](https://shadowmap.com/data-exposure-monitoring/)
- API is read-only. — [Pricing](https://shadowmap.com/pricing/)
- AI Review discloses no model, accuracy, false-negative rate or data-handling policy, and there is no chatbot, copilot, agent or MCP interface. — [AI Review](https://shadowmap.com/ai-review/)
- VRM is outside-in only: no questionnaire workflow of its own; non-catalogue vendors need a request to the ShadowMap team. — [VRM](https://shadowmap.com/third-party-risk-management/)
- Rating weaknesses the vendor itself states: equal category weighting can mask a weak area; presence-scored controls may not reflect operation; scores reflect only what was externally observable. — [Security Ratings](https://shadowmap.com/security-ratings/)
- Concessions to competitors: ratings vendors (BitSight, SecurityScorecard, RiskRecon, UpGuard) lead on board scorecards and vendor assessment; RiskRecon has third-party-certified 99.1% asset attribution and "Nobody else in the set has that"; Cyble and CloudSEK are "Genuinely even" on DRP and ASM. — [Compare](https://shadowmap.com/compare/)
- Competitor features named but not claimed by ShadowMap: CloudSEK's AIVigil for exposed AI infrastructure and "predictive attack-path analysis". — [Compare](https://shadowmap.com/compare/)
- Quantum Readiness is external TLS/SSH key exchange only; no CBOM; internal crypto inventory is out of scope. — [Quantum Readiness](https://shadowmap.com/quantum-readiness/)
- Dark web: no HUMINT or human source network is mentioned; consumer accounts out of scope unless requested. — [Dark Web](https://shadowmap.com/dark-web-monitoring/)
- No changelog, release notes or roadmap. — [Blog](https://shadowmap.com/blog/)
- No deployment, data-residency, SOC 2 or ISO statement for the SaaS on the pages read. — [Evaluate](https://shadowmap.com/evaluate/)
- CMDB reconciliation is by Excel/CSV upload. — [Attack Surface](https://shadowmap.com/attack-surface-management/)
- Threat Feeds module is available only when enabled for the company. — [Docs](https://docs.shadowmap.com/)

### Inferences (gaps a CISO would likely raise; each is an absence in the pages read, not a confirmed non-feature)
- **No inside view.** No CAASM-style join of external findings with internal asset, identity, EDR or vulnerability data, despite listing EDR/IdP/CSPM integrations (which appear to be alert destinations or enrichment, not a correlated internal model).
- **No closed-loop remediation.** Nothing rotates a key, revokes a session, disables an account, fixes DNS/SPF, closes a bucket or opens a pull request; the platform ends at a ticket. Secrets-manager and IdP integrations exist, but no automated rotation/revocation is described.
- **No attack-path or blast-radius graph across findings.** Blast radius is computed per key/credential, and the vendor explicitly contrasts itself with "predicted path" approaches; there is no chained external-to-internal path model.
- **No business-impact or financial quantification** described (no cyber-risk quantification in currency; "Value Narrative" exists but was not documented in what I read).
- **No write API or policy-as-code**, limiting automation by customers and MSSPs.
- **No natural-language or agentic interface** for investigation, reporting or remediation; AI is a classifier and summariser only.
- **No AI-asset exposure discovery** (exposed LLM endpoints, model/agent infrastructure, leaked AI API keys as a class, shadow AI SaaS use) is described, while a named competitor markets it.
- **No software supply-chain exposure** (SBOM, dependency confusion, public package/registry typosquats of internal package names) is described, though "developer tooling and registries" appear as takedown provider types.
- **Identity validation is Microsoft-only**, leaving Okta, Google Workspace, Ping and SaaS-app sessions unvalidated even though stolen cookies for those are detected.
- **Trust gaps for enterprise procurement:** no public SOC 2/ISO report for the SaaS, no residency options, no independent reviews, no named references, undisclosed AI model and data handling.
- **Ratings credibility:** self-defined scoring with no independent validation of attribution accuracy, and no public vendor-dispute portal beyond emailing support.
- **Coverage unknowns:** IPv6, OT/ICS protocol exposure, non-English/regional fraud channels (e.g. WhatsApp, regional app stores, UPI/payment-handle impersonation) are not described.
- **Not open or extensible:** no community edition, no user-defined detection rules or custom probes described, no open data model.

### Gaps
- Because the Brand Protection, Threat Intelligence, Use Cases and individual comparison pages were not read, some inferred absences (regional fraud channels, STIX/TAXII export, custom rules) may be addressed there.
- I could not test the product; absence of a feature in marketing/docs is not proof it does not exist in the console.
