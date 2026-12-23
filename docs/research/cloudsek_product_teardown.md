# CloudSEK product teardown and comparison with ShadowMap (state as of December 2026)

Research date: 24 December 2026. Reading notes for the report writer:

- "Vendor claim" means the statement comes from CloudSEK's or ShadowMap's own pages and was not independently verified.
- G2 and Gartner Peer Insights blocked direct fetching (HTTP 403). Review evidence comes from the AWS Marketplace review aggregations (which syndicate G2 and PeerSpot reviews) and from search-result snippets of G2/Gartner pages. Snippet-only items are labelled.
- Not checked at all: Capterra, Glassdoor, Reddit, LinkedIn.

## 1. What is CloudSEK's complete product line and what does each product do?

### Takeaway
As of May–November 2026 CloudSEK sells six named products: XVigil (digital risk protection), BeVigil (external attack surface), SVigil (third-party risk), AIVigil (AI attack surface), Threat Intelligence, and Nexus AI (a correlation layer that turns the others' findings into "attack paths"). It also lists "AI Agents" and an MCP server. Public pages describe what each product covers but almost never how findings are validated, and the "validated attack path" claim has no documented method.

### Cited Findings

**Platform framing (vendor claims, page "Updated May 2026")**
- CloudSEK calls itself an "AI-native predictive cyber intelligence platform" unifying five categories: DRP, CTI, EASM, AI ASM and TPRM. Headline: "One platform. Five attack surfaces. Validated attack paths." — [CloudSEK platform page](https://www.cloudsek.com/platform)
- The FAQ says the platform "replaces five separate point solutions with one correlation layer", and that it monitors "outside the firewall" and does not replace SIEM or EDR. — [CloudSEK platform page](https://www.cloudsek.com/platform)
- The page shows six product cards while the hero says five attack surfaces; the page does not reconcile this. — [CloudSEK platform page](https://www.cloudsek.com/platform)
- Signals are said to be enriched with "actor TTPs, exploited CVE timelines, asset ownership, and business context". No specific data feeds are named. — [CloudSEK platform page](https://www.cloudsek.com/platform)

**XVigil — digital risk protection**
- Monitors deep, dark and surface web, forums, paste sites and leaked-data marketplaces. Covers leaked credentials, data leaks, exposed code repositories, brand abuse, fake apps and domains, executive impersonation, and takedown support (page dated 13 November 2026 per search listing). — [CloudSEK llm-info](https://www.cloudsek.com/llm-info)
- AWS Marketplace listing: monitors "over 500 sources", covers "200+ initial access vectors", three modules (deep and dark web monitoring, data leak monitoring, brand threat monitoring) purchasable individually or combined. — [AWS Marketplace, XVigil](https://aws.amazon.com/marketplace/pp/prodview-hwpvn62c5w7t6)
- Takedowns: "end-to-end takedown workflow" for phishing domains, fake apps, impersonation accounts and counterfeit sites, covering detection, evidence assembly and registrar/platform liaison. No takedown volumes, success rates or time-to-takedown figures are published. — [CloudSEK platform page](https://www.cloudsek.com/platform)

**BeVigil — external attack surface monitoring (Enterprise and Community)**
- Scans eight surfaces: web apps, mobile apps, APIs, cloud, CVE, DNS, SSL and network. Finds misconfigurations, subdomain takeovers, weak SSL, SPF/DMARC issues; uses "600+ tag classifiers" to reduce noise. — [CloudSEK llm-info](https://www.cloudsek.com/llm-info)
- AWS listing detail: in-house web/mobile scanners check OWASP Top 10 issues and hard-coded secrets; API scanner inventories internet-exposed APIs; cloud scanner checks "700+" issues including public buckets (Alibaba, Firebase, Azure named); CVE scanner updates daily; also compromised-account detection using data "from millions of infected machines". Findings are correlated "to identify possible chained attacks". — [AWS Marketplace, BeVigil Enterprise](https://aws.amazon.com/marketplace/pp/prodview-s3n3nvzi7l6r4)
- Related free/community tools: BeVigil Community (mobile app scanner/search), BeVigil Jenkins CI, BeVigil OSINT CLI, BeVigil Asset Explorer, Partner Secret Scanning. Other free tools: URL Analyser, Deepfake Analyser, ThreatLens, Mobile App Analyser, Data Exposure Checker. — [CloudSEK platform page](https://www.cloudsek.com/platform)

**SVigil — third-party and supply-chain risk**
- Continuous vendor posture monitoring, fourth-party dependency mapping, real-time vendor risk intelligence for risk, procurement and compliance teams. — [CloudSEK llm-info](https://www.cloudsek.com/llm-info)
- Sub-modules listed: "Continuous TPRM, 4th-party mapping, Attack path inputs". — [CloudSEK platform page](https://www.cloudsek.com/platform)
- Product page describes "vendor independent & AI-driven" data validation without explaining it; a SoftwareOne reseller listing says it scans for over 4,000 vulnerabilities across infrastructure and digital supply chain (search-result summary, not directly fetched). — [CloudSEK SVigil](https://www.cloudsek.com/platform/svigil); [SoftwareOne listing](https://platform.softwareone.com/product/svigil/PCP-0081-7954)
- A competitor (UpGuard) characterises CloudSEK as treating third-party security mainly as an external threat feed rather than a full vendor-risk platform. Biased source; search-result summary only. — [UpGuard on CloudSEK](https://www.upguard.com/competitors/cloudsek.md)

**AIVigil — AI attack surface monitoring**
- Discovers shadow AI, exposed models, unsecured MCP servers, vector databases and leaked AI credentials; produces an AI-BOM mapped to OWASP Top 10 for LLM Applications, NIST AI RMF and the EU AI Act; offers a zero-credential External AI Scanner, read-only AI Connectors, and on-demand AI red teaming for prompt injection and jailbreaks. — [CloudSEK llm-info](https://www.cloudsek.com/llm-info)
- Four stages: discover, scan (non-disruptive, "zero-credential, read-only scanners"), triage (by agent agency, authentication state, active threat signals), report (AI-BOM). Leaked AI API keys and model tokens are explicitly validated; for other exposures the page describes triage and scoring, not validation. Article dated August 2026. — [CloudSEK AIVigil knowledge base](https://www.cloudsek.com/knowledge-base/aivigil-for-ai-infrastructure)
- AI Connectors use customer-supplied API keys across source-code platforms, cloud AI platforms and model providers; specific platforms are not named. — [CloudSEK AIVigil knowledge base](https://www.cloudsek.com/knowledge-base/aivigil-for-ai-infrastructure)
- Vendor case study: AIVigil found an unauthenticated MCP server; Nexus AI mapped a chain from it to SSRF, local file inclusion and theft of live AWS credentials (search-result summary). — [CloudSEK MCP case study](https://www.cloudsek.com/ar/blog/aivigil-mcp-security-case-study)
- ShadowMap's comparison page reports AIVigil as "first to market" as CloudSEK's claim, and says ShadowMap has no dedicated equivalent product. — [ShadowMap vs CloudSEK](https://shadowmap.com/compare/cloudsek/)

**Threat Intelligence**
- Tracks threat actors and TTPs, actively exploited CVEs, malware, ransomware (live alerts, victim visibility) and hacktivist campaigns. — [CloudSEK llm-info](https://www.cloudsek.com/llm-info)
- The actor count is inconsistent on CloudSEK's own pages: "79,000+ threat actors" on llm-info versus "30,000+" on the platform page and the vs-Cyble page. — [CloudSEK llm-info](https://www.cloudsek.com/llm-info); [CloudSEK platform page](https://www.cloudsek.com/platform); [CloudSEK vs Cyble](https://www.cloudsek.com/vs/cyble)

**Nexus AI — attack path intelligence and cyber risk quantification**
- Described as the "AI-native attack path intelligence layer": AI agents correlate findings across the five domains into one attack graph, rank by exploitability, impact and attacker behaviour, and identify the weakness that breaks the most chains. — [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai)
- Stated limitation: "The more domains feeding the graph, the more complete the picture." It is not a standalone scanner. — [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai)
- Risk quantification: lists "Quantified" and says it estimates "Cyber risk to estimate monetary impact". No methodology (FAIR is not mentioned), no example output, no figures. — [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai)
- Remediation: the page says remediation "follows the graph" but does not describe ticket creation, owner assignment or verification that a fix worked. — [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai)
- No launch date for Nexus AI was found. — [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai)

**AI Agents and MCP server**
- "AI Agents: Autonomous triage, validation, and pentesting" is listed in navigation as a separate offering. No further public detail was found. — [CloudSEK platform page](https://www.cloudsek.com/platform)
- CloudSEK MCP Server: a hosted endpoint letting MCP clients (Claude Desktop, Claude Code, Cursor, Kiro, Gemini CLI, OpenAI Codex CLI, Amazon Q) query XVigil and BeVigil alerts, incidents and triage data (priority, status, owners, audit trail) and global threat intelligence. Authentication uses the customer's existing API token plus org ID. All described use cases are queries; write actions such as triggering takedowns or closing findings are not mentioned. No launch date given ("Available now"). — [CloudSEK MCP](https://www.cloudsek.com/mcp)

**Integrations**
- Named: Splunk, Microsoft Sentinel, QRadar, Cortex XSOAR, ServiceNow, Jira, AWS, Azure; FAQ adds Tines, GCP and unspecified "identity systems". Nexus AI page claims automation "across 50+ applications". — [CloudSEK platform page](https://www.cloudsek.com/platform); [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai)
- Commvault (2026): CloudSEK dark web credential intelligence feeds Commvault's Active Directory tools. — [CloudSEK llm-info](https://www.cloudsek.com/llm-info)

**Managed services and support**
- AWS listings include a Client Account Manager, Designated Customer Success Manager, training, quarterly configuration reviews and QBRs; "advanced support" costs extra. — [AWS Marketplace, BeVigil Enterprise](https://aws.amazon.com/marketplace/pp/prodview-s3n3nvzi7l6r4)

**2025–2026 additions identifiable from public pages**
- AIVigil, Nexus AI as attack-path layer, AI Agents, MCP Server, and a "Platform X Update V.1.2" appear on 2026 pages. The product-updates page carries no dates. — [CloudSEK product updates](https://www.cloudsek.com/product-updates)

### Inferences
- The product line is a classic DRP + EASM + TPRM + CTI bundle with two 2025–2026 additions (AI attack surface, attack-path graph). The differentiating story is the graph, not any single module.
- "Validated" in CloudSEK's copy appears to mean "correlated into a plausible chain", except for leaked AI keys, which are explicitly checked. Nothing public shows active exploitation testing inside Nexus AI.
- The MCP server looks read-only. That suggests automation depth is "query and export", not closed-loop action.
- SVigil appears to be outside-in vendor scanning plus dependency mapping; nothing public shows questionnaire workflows, evidence collection, or SBOM-level analysis.

### Gaps
- Launch dates for AIVigil, Nexus AI, AI Agents and the MCP server were not found.
- No public technical documentation (API reference, docs site) was located or fetched; API depth is unknown beyond "API token + org ID".
- What "AI Agents … pentesting" actually does is undocumented publicly.
- How takedowns perform (median time, success rate) is unpublished.
- Whether CloudSEK sells standalone managed services (e.g. managed threat hunting) was not established.

## 2. What is CloudSEK's core technical claim and what evidence backs it?

### Takeaway
The core claim is prediction: CloudSEK says it identifies "initial attack vectors" (IAVs) and chains them into predicted, "validated" attack paths before attackers use them. No independent benchmark, accuracy metric or published methodology supports this; the strongest outside evidence of research capability is the 2025 Oracle Cloud disclosure, which is threat research rather than proof of the product's predictive accuracy.

### Cited Findings
- CloudSEK describes its platform as identifying "initial attack vectors" such as leaked credentials and exposed APIs (press description, January 2026). — [Inc42](https://inc42.com/buzz/cloudsek-raises-10-mn-to-accelerate-us-expansion)
- Nexus AI shows "how an attacker would chain initial access vectors into an executable attack"; example chain: leaked credential, exposed asset, AI endpoint, vendor exposure. — [CloudSEK platform page](https://www.cloudsek.com/platform)
- The Nexus AI page uses "validated attack paths", "real, executable attack paths" and "potential attack paths" interchangeably and never explains the validation method; it publishes no accuracy, precision, false-positive or coverage metrics. — [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai)
- XVigil's AWS listing claims coverage of "200+ initial access vectors"; the vs-Cyble page mentions IAVs without a count. — [AWS Marketplace, XVigil](https://aws.amazon.com/marketplace/pp/prodview-hwpvn62c5w7t6); [CloudSEK vs Cyble](https://www.cloudsek.com/vs/cyble)
- ShadowMap credits CloudSEK with having "defined the attack-path vocabulary in this market" but contrasts a "predicted path" with its own "tested finding", and states CloudSEK has "no offensive-validation product in the expanded line" (ShadowMap's reading of CloudSEK's public pages, August 2026). — [ShadowMap vs CloudSEK](https://shadowmap.com/compare/cloudsek/)
- One practitioner data point on feed accuracy: a PeerSpot reviewer (IBM, 30 June 2026) said feeds were accurate about "eight out of ten times". — [AWS Marketplace reviews, BeVigil](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=1)

### Inferences
- The prediction claim is unfalsifiable as published: there is no stated time horizon, hit rate, or back-test against real incidents.
- ShadowMap's statement that CloudSEK lacks offensive validation partly conflicts with CloudSEK's "AI Agents: autonomous triage, validation, and pentesting" label. Either the agents product is new or thin, or ShadowMap's page predates it. Unresolved.

### Gaps
- No analyst or third-party test of attack-path prediction accuracy was found.
- No customer case study with measured outcomes specific to Nexus AI was found.

## 3. Company facts: founding, people, funding, revenue signals, customers, partners, analyst recognition

### Takeaway
CloudSEK was founded in 2015 by Rahul Sasi, is legally headquartered in Singapore with its main operations in Bengaluru, has roughly 220–335 employees (estimates vary), raised a $19M Series B1 (May 2025) and a $10M B2 from Connecticut Innovations (January 2026), and claimed about $15M ARR in April 2026. Customer counts on its own pages range from 300+ to "1,000+ teams", and analyst recognition found is limited to inclusion in a 2026 Frost Radar.

### Cited Findings

**Founding, leadership, offices**
- Founded 2015 by Rahul Sasi (Founder and CEO); Syed Shahrukh Ahmad (Co-Founder); Samir Karnik (EVP Sales, APJ & EMEA). HQ stated as Singapore. Entities: Singapore (CloudSEK Research Pte Ltd), Bengaluru (CloudSEK Information Security Pvt Ltd), Dover, Delaware (CloudSEK Inc.), Dubai (CloudSEK MENA Cyber Security L.L.C). — [CloudSEK llm-info](https://www.cloudsek.com/llm-info)

**Headcount (third-party estimates, 2026, search-result summaries)**
- Tracxn 240 (parent entity); Inc42 242; TipRanks 241 (June 2026); 6figr 222 (September 2026); Revelio Labs 335 (March 2026). — [Tracxn](https://tracxn.com/d/companies/cloudsek-research/__Db3ID9fFfpAkM7Emu_FS5Zhd-Wq3ehEqc6aIyIwfrvs); [Inc42 financials](https://inc42.com/company/cloudsek/financials/); [Revelio Labs](https://www.reveliolabs.com/companies/cloudsek-research/employees)

**Funding**
- Series B1: $19M, May 2025, at a $120M post-money valuation (Inc42). Participants named in CloudSEK's announcement: Commvault (strategic), MassMutual Ventures, Inflexor Ventures, Prana Ventures, Tenacity Ventures; existing backers StartupXSeed, Neon Fund, Exfinity Ventures. — [Inc42](https://inc42.com/buzz/cloudsek-raises-10-mn-to-accelerate-us-expansion); [YourStory](https://yourstory.com/2025/05/cloudsek-raises-19-mn-led-by-mass-mutual); [CloudSEK announcement](https://www.cloudsek.com/ancmt/cloudsek-becomes-first-indian-origin-cybersecurity-company-to-receive-investment-from-a-u-s-state-fund)
- Sources differ on who led B1: the YourStory headline says MassMutual Ventures; CloudSEK's later announcement was summarised as Commvault-led. — [YourStory](https://yourstory.com/2025/05/cloudsek-raises-19-mn-led-by-mass-mutual); [CloudSEK announcement](https://www.cloudsek.com/ancmt/cloudsek-becomes-first-indian-origin-cybersecurity-company-to-receive-investment-from-a-u-s-state-fund)
- Series B2: $10M from Connecticut Innovations, announced 14 January 2026, a mix of primary and secondary; CloudSEK plans a Connecticut regional hub. CloudSEK claims to be the first Indian-origin cybersecurity firm funded by a US state fund. — [Inc42](https://inc42.com/buzz/cloudsek-raises-10-mn-to-accelerate-us-expansion)
- Secondary: ₹95 Cr partial exit by Exfinity Venture Partners to existing investors, 13x MOIC, IRR above 40% (announcement dated 30 April 2026). — [CloudSEK secondary announcement](https://www.cloudsek.com/ancmt/cloudsek-delivers-13x-returns-to-early-institutional-investors-through-85-cr-secondary)
- Totals and valuation conflict: CB Insights lists $33.52M raised and $118M valuation (May 2025); Free Press Journal reports about $39M raised and an enterprise valuation near $200M. — [CB Insights](https://www.cbinsights.com/company/cloudsek/financials); [Free Press Journal](https://www.freepressjournal.in/amp/tech/cloudsek-becomes-1st-indian-origin-cybersecurity-firm-to-secure-10-million-from-us-state-backed-fund)
- Other investors/programmes listed by CloudSEK: NetApp Excellerator, NVIDIA Inception, IDFC, Omidyar Network. — [CloudSEK llm-info](https://www.cloudsek.com/llm-info)

**Revenue signals**
- CloudSEK stated about $15M ARR (April 2026), with over 60% of net new revenue from international markets and the US the fastest-growing region. — [CloudSEK secondary announcement](https://www.cloudsek.com/ancmt/cloudsek-delivers-13x-returns-to-early-institutional-investors-through-85-cr-secondary)
- Inc42's financials page reportedly shows FY25 revenue of ₹74.1 Cr, up about 1.1% from ₹73.3 Cr in FY24, with a ₹6.4 Cr net loss (search-result summary; not directly fetched). — [Inc42 financials](https://inc42.com/company/cloudsek/financials/)
- A claim that ARR doubled to $10M in FY25 appeared in search summaries (source likely a startup-news deep dive; unverified). — [Indian Startup Times](https://www.indianstartuptimes.com/startup-deep-dive/cloudsek-deep-dive/)

**Customers and sectors**
- Customer counts on CloudSEK's own material differ: "300+ companies" (January 2026 press), "400+ organizations" (llm-info, November 2026), "1,000+ cybersecurity teams use CloudSEK products" (Nexus AI page). — [Inc42](https://inc42.com/buzz/cloudsek-raises-10-mn-to-accelerate-us-expansion); [CloudSEK llm-info](https://www.cloudsek.com/llm-info); [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai)
- Named clients (vendor list): ICICI Bank, HDFC Bank, Aditya Birla Capital, Bajaj Finserv, MetLife, IndiGo, Air India, British Airways, Delhivery, LTI Mindtree, HCL Tech, Commvault, Mastek, Trimble, Medanta, Dr. Reddy's, Dr. Lal PathLabs, Razorpay, Flipkart, Reliance Retail. Target: mid-market to enterprise, typically 1,000+ employees. Buyer roles: CISO, Head of Threat Intelligence, Head of SOC, Chief Risk Officer, Head of AI Security/CAIO, Head of Digital/Brand Protection. — [CloudSEK llm-info](https://www.cloudsek.com/llm-info)

**Channel partners**
- GuidePoint Security, Optiv, CDW, Accenture, Deloitte, HPE, SHI, HCLTech, GM Sectec, Persistent Systems, Tech Mahindra (NIS2/DORA-oriented services), InCloud (Brazil MSSP), AERAsec (DACH reseller, announced 5 November 2026), The Private Office/Seed Group (UAE). AWS Marketplace listings since June 2024. — [CloudSEK llm-info](https://www.cloudsek.com/llm-info); [CloudSEK platform page](https://www.cloudsek.com/platform)

**Analyst recognition and certifications**
- Featured among 15 companies benchmarked in the 2026 Frost Radar: Enterprise Risk Mitigation and Management Platforms (announcement dated 18 September 2026). No leader/visionary tier for CloudSEK was found. — [CloudSEK Frost Radar announcement](https://www.cloudsek.com/ancmt/frost-radar-2026-cloudsek)
- Compliance badges shown: ISO 9001, ISO 27001, SOC 2, GDPR, ISO 42001. — [CloudSEK platform page](https://www.cloudsek.com/platform)
- Gartner Peer Insights: 4.8 from 379 ratings for XVigil (search snippet). — [Gartner Peer Insights](https://www.gartner.com/reviews/market/security-threat-intelligence-products-and-services/vendor/cloudsek/product/cloudsek-xvigil)

### Inferences
- $15M ARR on roughly 400 customers implies an average contract near $35–40K per year, consistent with the AWS list prices in section 4. This is arithmetic on vendor figures, not a reported number.
- The flat Indian-entity revenue (₹74.1 Cr FY25) alongside "ARR growth" claims may reflect revenue booked through the Singapore/US entities; this is speculation and should be verified before citing either number as company-wide.
- Recognition is thin at the top tier: no Gartner Magic Quadrant, Forrester Wave or GigaOm Radar placement surfaced.

### Gaps
- No official headcount, audited consolidated revenue, or profitability statement for 2026.
- No Gartner, Forrester or GigaOm report naming CloudSEK was found in searches; absence in this search is not proof of absence.
- Typical deal sizes are not publicly reported.

## 4. Pricing and packaging

### Takeaway
CloudSEK publishes no pricing on its website, but its AWS Marketplace listings show asset-based annual contracts: XVigil DRP at $55,000 (500 assets) and $100,000 (1,000 assets), and BeVigil Enterprise at $35,000 (up to 500 assets) and $70,000 (up to 5,000 assets). Products are sold per module, which ShadowMap attacks with a "one licence" pitch.

### Cited Findings
- XVigil DRP module, 12-month contract: 500 assets/20 users $55,000; 1,000 assets/20 users $100,000. All sales final and non-refundable. Free trial offered on vendor terms. — [AWS Marketplace, XVigil](https://aws.amazon.com/marketplace/pp/prodview-hwpvn62c5w7t6)
- BeVigil Enterprise, 12-month contract: Starter up to 500 assets $35,000; Standard up to 5,000 assets $70,000; Custom above 5,000 assets "$30K–$200K via Private Offer" (table shows $200,000; internally inconsistent). Unlimited users, all scanning modules included. — [AWS Marketplace, BeVigil Enterprise](https://aws.amazon.com/marketplace/pp/prodview-s3n3nvzi7l6r4)
- CloudSEK's website and vs-Cyble page contain no pricing; call to action is "Schedule a Demo". AIVigil advertises a "free 7-day trial". — [CloudSEK vs Cyble](https://www.cloudsek.com/vs/cyble); [CloudSEK AIVigil knowledge base](https://www.cloudsek.com/knowledge-base/aivigil-for-ai-infrastructure)
- A G2 reviewer (14 May 2026): "The pricing is on the higher side, which could be a consideration for smaller organizations." — [AWS Marketplace reviews, BeVigil](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=1)
- ShadowMap's framing: CloudSEK is "five or more product names to buy, learn, and renew" with no published pricing; ShadowMap is "one licence, one price, one renewal conversation". — [ShadowMap vs CloudSEK](https://shadowmap.com/compare/cloudsek/)
- ShadowMap's homepage structured data lists offers from USD 24,000 (period and scope unstated) and links to a pricing page. — [ShadowMap](https://shadowmap.com/)

### Inferences
- A customer buying XVigil + BeVigil + SVigil + AIVigil at list is plausibly in the low-to-mid six figures per year; enterprise discounts are unknown.
- Neither vendor offers self-serve, usage-based pricing for the enterprise product; both sell annual contracts through sales.

### Gaps
- No pricing found for SVigil, AIVigil, Threat Intelligence, Nexus AI or AI Agents.
- No Azure Marketplace listing was checked.
- ShadowMap's pricing page was not fetched; the $24,000 figure comes from structured data only.

## 5. What do customers and reviewers say (cons and dislikes)?

### Takeaway
Ratings are very high (4.8 on Gartner Peer Insights and on the AWS/G2 aggregate), but the same complaints recur in 2026 reviews: alert volume and false positives (especially credential-breach and domain-impersonation alerts), heavy tuning that depends on vendor support, a cluttered dashboard, limited report/workflow customisation, incomplete SOC integrations, and takedowns that are not fast enough.

### Cited Findings

**Ratings**
- Gartner Peer Insights XVigil: 4.8 from 379 ratings (search snippet). — [Gartner Peer Insights](https://www.gartner.com/reviews/market/security-threat-intelligence-products-and-services/vendor/cloudsek/product/cloudsek-xvigil)
- AWS Marketplace BeVigil Enterprise aggregate: 4.8 from 140 external reviews (G2 and PeerSpot); 91% five-star, none below three. XVigil listing: 4.3 from 7 ratings. — [AWS Marketplace reviews, BeVigil](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=1); [AWS Marketplace, XVigil](https://aws.amazon.com/marketplace/pp/prodview-hwpvn62c5w7t6)

**Alert noise and false positives (most frequent)**
- "The alert volume can be overwhelming out of the box." and "you'll encounter a fair number of false positives particularly around credential breach alerts"; setup needs significant calibration time and native UI filtering is limited, so tuning relies on support (G2, Manish R., 14 May 2026). — [AWS Marketplace reviews, BeVigil](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=1)
- "Alert tuning can get noisy and often requires manual fine-tuning" (G2, Sourav K., 8 May 2026); "Some alerts are repetitive during large phishing campaigns" (G2, Prateek G., 28 May 2026); "The alerts can require additional tuning to reduce noise" (G2, Abhijith P., 1 June 2026). — [AWS Marketplace reviews, BeVigil](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=1)
- "Alerts may sometimes include low-risk mentions, duplicate findings, and non-actionable leaks." (PeerSpot, Nishant Kandpal). — [AWS Marketplace, XVigil](https://aws.amazon.com/marketplace/pp/prodview-hwpvn62c5w7t6)
- G2's vendor-page summary says many users note alert volume leading to false positives; one reviewer cites false positives in credential breaches and domain impersonation alerts; a Gartner reviewer says keyword-based detection sometimes misflags real posts (search snippets; undated). — [G2 CloudSEK](https://www.g2.com/products/cloudsek/reviews); [Gartner Peer Insights](https://www.gartner.com/reviews/market/security-threat-intelligence-products-and-services/vendor/cloudsek/product/cloudsek-xvigil)

**Accuracy, depth and automation**
- "I think it still needs improvement in alert accuracy, the vulnerability depth, and full SOC automation."; integration with SOC, SIEM, SOAR and ticketing tools described as still in progress (PeerSpot, Nishant Kandpal, Varun Beverages, 7 May 2026). — [AWS Marketplace reviews, BeVigil](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=1)
- A reviewer rated 7/10 and wanted richer attack-surface data (e.g. application headers) compared with Bitsight (Aditya Vikram Raj). — [AWS Marketplace, XVigil](https://aws.amazon.com/marketplace/pp/prodview-hwpvn62c5w7t6)
- Wants more workflow automation for multiple related alerts (G2, Abhijith P., 1 June 2026); report and workflow customisation "feels limited" and "steep learning curve" for advanced features (G2, Sourav K., 8 May 2026). — [AWS Marketplace reviews, BeVigil](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=1)
- An AWS reviewer listed missing remediation steps, a sometimes cluttered dashboard and no mobile app (search snippet). — [AWS Marketplace reviews](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=5)

**UI and reporting**
- "The dashboard and reporting experience can be improved."; "multiple filters and repeated searches are often required"; dashboard "can also feel cluttered during high alert volumes"; "Dashboard for CXO levels need more customisation" (G2, May 2026, four reviewers). — [AWS Marketplace reviews, BeVigil](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=1)

**Takedowns**
- "We are particularly looking for even faster takedown of phishing sites" (G2, Sarvesh G., 26 April 2026). — [AWS Marketplace reviews, BeVigil](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=1)
- Takedown delays requiring coordination with the backend team; wants more vendor-assessment data (Arsalaan Mistry). — [AWS Marketplace, XVigil](https://aws.amazon.com/marketplace/pp/prodview-hwpvn62c5w7t6)

**Data handling and coverage**
- Wants masking of sensitive data: "possibly masking or an option to not enable passwords or card information" (Pranav Salian). — [AWS Marketplace, XVigil](https://aws.amazon.com/marketplace/pp/prodview-hwpvn62c5w7t6)
- Wants crawler coverage of more social platforms including private accounts (Gartner reviewer, search snippet). — [Gartner Peer Insights](https://www.gartner.com/reviews/market/security-threat-intelligence-products-and-services/vendor/cloudsek/product/cloudsek-xvigil)

**Positives that qualify the above**
- Support is consistently praised, and whitelisting of assets/keywords is cited as reducing false positives; some reviewers report "crisp alerts" with few false positives. — [Gartner Peer Insights](https://www.gartner.com/reviews/market/security-threat-intelligence-products-and-services/vendor/cloudsek/product/cloudsek-xvigil)

### Inferences
- Many G2 reviews dated within a two-week window in May 2026 use near-identical phrasing ("cluttered during high alert volumes", "additional tuning to reduce noise"). That pattern suggests a solicited review campaign, so star ratings likely overstate satisfaction while the repeated cons are still informative.
- The reviews syndicated under the BeVigil listing discuss phishing, credential breaches and takedowns, so they appear to cover the CloudSEK suite generally, not BeVigil alone.
- The dominant pain is triage load: the product finds a lot, customers still decide what is real and who should fix it. Reliance on vendor support for tuning indicates the noise problem is managed by people, not solved by the product.

### Gaps
- G2 and Gartner Peer Insights could not be fetched directly (403); verbatim Gartner cons are from search snippets without dates or reviewer details.
- Capterra, Reddit, LinkedIn and Glassdoor were not searched. No independent signal on churn or renewal rates.
- No comparable review dataset for ShadowMap was gathered in this task.

## 6. Notable public research and controversies

### Takeaway
CloudSEK's highest-profile moment was March 2025, when it first reported the alleged Oracle Cloud SSO/LDAP breach; Oracle denied it publicly and then reportedly confirmed a "legacy environment" compromise to customers. CloudSEK was itself breached in December 2022 via stolen Jira session cookies and blamed an unnamed rival dark-web-monitoring firm, a claim never independently confirmed.

### Cited Findings

**Oracle Cloud disclosure (March–April 2025; older information)**
- CloudSEK first reported threat actor "rose87168" offering about six million records allegedly taken from Oracle Cloud SSO and LDAP, affecting over 140,000 tenants. — [SecurityWeek](https://www.securityweek.com/oracle-denies-cloud-breach-after-hacker-offers-to-sell-data/)
- Oracle told media there was no breach of Oracle Cloud, the published credentials were not for Oracle Cloud, and no customers lost data. — [SecurityWeek](https://www.securityweek.com/oracle-denies-cloud-breach-after-hacker-offers-to-sell-data/)
- CloudSEK published follow-up analysis and speculated that CVE-2021-35587 (Oracle Fusion Middleware) was the entry point; the attacker hinted at an undisclosed vulnerability instead. — [SecurityWeek](https://www.securityweek.com/security-firms-say-evidence-seems-to-confirm-oracle-cloud-hack/amp/); [SOCRadar](https://socradar.io/blog/oracle-cloud-security-incident-by-rose87168/)
- Oracle later privately told some customers that attackers compromised a "legacy environment" and obtained usernames, passkeys and encrypted passwords; BleepingComputer reported the environment was last used in 2017, while the actor shared records from late 2024 and 2025. — [BleepingComputer](https://www.bleepingcomputer.com/news/security/oracle-reportedly-confirms-oracle-cloud-breach-to-customers/); [CSO Online](https://www.csoonline.com/article/3953644/oracle-quietly-admits-data-breach-days-after-lawsuit-accused-it-of-cover-up.html)
- CISA issued guidance on 16 April 2025 about "potential unauthorized access to a legacy Oracle cloud environment" without confirming scope. — [The Record](https://therecord.media/cisa-warns-of-potential-data-breaches-tied-to-oracle-issue)
- Other firms (CybelAngel, Trustwave) also supported the breach claim. — [SC World](https://www.scworld.com/news/oracle-cloud-breach-reports-continue-to-pile-up)

**CloudSEK's own breach (December 2022; older information)**
- A threat actor "sedut" claimed access to XVigil, codebase, email, Jira and social accounts. CloudSEK said an employee laptop sent for repair was infected with Vidar stealer, and stolen session cookies were used to access Jira. — [CloudSEK incident post](https://cloudsek.com/blog/cyber-security-incident-at-cloudsek); [SecurityWeek](https://www.securityweek.com/cloudsek-blames-hack-another-cybersecurity-company/amp/)
- CloudSEK acknowledged the attacker took "some internal details like screenshots, bug reports, names of customers and schema Diagrams" and some customer purchase orders, and said no database or server access was compromised. — [BankInfoSecurity](https://www.bankinfosecurity.com/cloudsek-pins-blame-for-hack-on-other-cybersecurity-firm-a-20652)
- Rahul Sasi attributed the attack to a "notorious Cyber Security company that is into Dark web monitoring", unnamed. Cyble's analysis suggested possible ties to a former RaidForums actor but could not confirm. — [SC Media](https://www.scworld.com/brief/cloudsek-hit-by-cyberattack-attributed-to-another-cyber-firm); [Cyble](https://cyble.com/blog/cybersecurity-firm-cloudsek-reportedly-breached/)

### Inferences
- The Oracle episode shows CloudSEK's research is credible on dark-web claim analysis, but its root-cause theory (CVE-2021-35587) was speculation and was not confirmed in the sources reviewed.
- The 2022 incident is a textbook stealer-log/session-cookie compromise, the exact exposure class CloudSEK and ShadowMap monitor for. It illustrates that knowing credentials leaked is different from knowing which live sessions and tokens are still usable.

### Gaps
- No later official Oracle report on scope was found; current status unknown.
- Whether the rival firm in the 2022 incident was ever named or the claim retracted was not established.
- No other disputed CloudSEK research claims from 2026 were searched for specifically.

## 7. Direct comparison with ShadowMap

### Takeaway
The two overlap on almost every module (attack surface, brand, dark web, data exposure, threat intelligence, vendor risk). CloudSEK leads on AI-infrastructure exposure (AIVigil), funding, scale and global channel; ShadowMap leads on tested findings (continuous automated red-teaming with live probing), single-licence packaging and published takedown timings. ShadowMap publishes a comparison page about CloudSEK; no CloudSEK page about ShadowMap was found.

### Cited Findings

**ShadowMap module list (vendor claims, fetched December 2026)**
- Attack Surface; Brand Protection (with takedowns); Data Exposure (secrets, buckets, Docker images, Elasticsearch, leaked files, APIs; attributed to an owner; secrets live-probed); Dark Web (stealer logs, session cookies/tokens, breach dumps, card shops, Telegram, forums); Threat Intelligence; Threat Feeds; CART (live-probes leaked keys, checks leaked passwords against an Entra ID tenant, flags unauthenticated open ports); Vendor Risk Management; Unified Console (Action Center ranking findings from 21 sources "confirmed-live first", Asset Explorer, Executive Posture, Security Rating, Value Narrative, SLA Violations). Also listed by name: Regulatory Intelligence, Quantum Readiness, AI Review. — [ShadowMap](https://shadowmap.com/)
- ShadowMap statistics: 150+ enterprises, 290+ ransomware leak sites tracked, 12B+ breach records, 95 integrations; delivered through NTT, Tata Communications and Noventiq; built inside Security Brigade (CERT-In empanelled). — [ShadowMap](https://shadowmap.com/); [ShadowMap about](https://shadowmap.com/about/)
- ShadowMap takedown example: removal 20 hours 40 minutes after request, 26 hours 46 minutes from discovery; "unlimited impersonation-case removals, subject to fair use". — [ShadowMap](https://shadowmap.com/); [ShadowMap vs CloudSEK](https://shadowmap.com/compare/cloudsek/)

**ShadowMap's comparison table (page states "As of August 2026")**
- Exposed AI infrastructure: CloudSEK has AIVigil (MCP servers, leaked AI credentials, vector databases, shadow AI); ShadowMap offers continuous discovery with leaked AI credentials tied to the services they open. — [ShadowMap vs CloudSEK](https://shadowmap.com/compare/cloudsek/)
- Mobile/API exposure: CloudSEK has BeVigil; ShadowMap has API-path inventory and static analysis of Android/iOS binaries with AI triage and fake-app takedowns. — [ShadowMap vs CloudSEK](https://shadowmap.com/compare/cloudsek/)
- Correlation outcome: CloudSEK "predictive attack-path analysis"; ShadowMap a "tested finding rather than a predicted path". — [ShadowMap vs CloudSEK](https://shadowmap.com/compare/cloudsek/)
- Offensive validation: ShadowMap says CloudSEK has none in its line; ShadowMap has CART with confirmed-live signals and measured blast radius. — [ShadowMap vs CloudSEK](https://shadowmap.com/compare/cloudsek/)
- ShadowMap concedes CloudSEK is "well funded, growing, and strong in India and APAC" and that breadth is "comparable". It suggests buyers count how many of last month's CloudSEK findings were closed because the exposure was confirmed unusable. — [ShadowMap vs CloudSEK](https://shadowmap.com/compare/cloudsek/)

**How CloudSEK describes competitors**
- CloudSEK publishes "vs" pages for Cyble and Digital Shadows; the Cyble page (matrix updated May 2026) does not mention ShadowMap or Security Brigade. — [CloudSEK vs Cyble](https://www.cloudsek.com/vs/cyble); [CloudSEK vs Digital Shadows](https://www.cloudsek.com/vs/digital-shadows)
- Inc42 lists CloudSEK's competitors as TAC Infosec, Astra Security and WhizHack, not ShadowMap. — [Inc42](https://inc42.com/buzz/cloudsek-raises-10-mn-to-accelerate-us-expansion)

**Module-for-module overlap (assembled from both vendors' pages)**

| Area | CloudSEK | ShadowMap |
|---|---|---|
| External attack surface | BeVigil, 8 surfaces | Attack Surface, origin-behind-WAF discovery |
| Brand and takedowns | XVigil, "end-to-end" takedowns, no timings | Brand Protection, published takedown timing example |
| Dark web and credentials | XVigil, "500+ sources" | Dark Web, 12B+ breach records |
| Data/secret exposure | XVigil + BeVigil | Data Exposure, secrets live-probed |
| Threat intelligence | 30,000+ or 79,000+ actors (inconsistent) | Threat Intelligence + Threat Feeds |
| Vendor risk | SVigil, fourth-party mapping | Vendor Risk Management, scoring |
| AI exposure | AIVigil, AI-BOM, AI red teaming | No dedicated product |
| Validation | "Validated attack paths" (method undocumented); AI Agents | CART live probing |
| Risk quantification | Nexus AI "monetary impact" (no method) | "Value Narrative" (no method) |
| Packaging | Per product | Single licence |

Sources for the table: [CloudSEK platform page](https://www.cloudsek.com/platform); [CloudSEK llm-info](https://www.cloudsek.com/llm-info); [ShadowMap](https://shadowmap.com/); [ShadowMap vs CloudSEK](https://shadowmap.com/compare/cloudsek/)

### Inferences
- ShadowMap is the smaller challenger (150+ enterprises versus CloudSEK's 400+) and competes on proof and simplicity; CloudSEK competes on breadth, AI narrative and global channel.
- CloudSEK does not appear to treat ShadowMap as a named competitor publicly; only two CloudSEK "vs" pages were seen, so the check is not exhaustive.
- Both converge on the same promise ("fewer, more certain findings"). ShadowMap gets there by probing; CloudSEK by graph correlation.

### Gaps
- ShadowMap's comparison page cites Vendr transaction medians but the fetched text contained no figures.
- No independent head-to-head evaluation (analyst or customer bake-off) was found.
- CloudSEK's full list of "vs" pages was not enumerated.

## 8. What do BOTH products visibly not do?

### Takeaway
Based on public pages only, neither product documents cryptographic or evidentiary proof of asset ownership, closed-loop fix verification tied to an accountable owner, correlation with the customer's internal identity/cloud/SaaS state, coverage of non-human identities and OAuth/SaaS-to-SaaS grants, a customer-specific "am I affected by this vendor incident" answer, or a risk-quantification method a board or insurer could audit. ShadowMap partly addresses exploitability proof; CloudSEK partly addresses AI-governance evidence. Everything in this section is absence-of-evidence from marketing pages and should be confirmed in demos.

### Cited Findings

**Proof an asset belongs to the customer**
- CloudSEK says signals are enriched with "asset ownership" but gives no method. — [CloudSEK platform page](https://www.cloudsek.com/platform)
- ShadowMap says data exposures are "attributed to an owner" and a customer story cites "auditable" ownership decisions; no method is described on the homepage. — [ShadowMap](https://shadowmap.com/)

**Proof a finding is exploitable**
- CloudSEK: only leaked AI keys are explicitly validated; "validated attack paths" has no described method; "AI Agents … validation, and pentesting" is undocumented. — [CloudSEK AIVigil knowledge base](https://www.cloudsek.com/knowledge-base/aivigil-for-ai-infrastructure); [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai)
- ShadowMap: CART live-probes leaked keys, checks leaked passwords against an Entra ID tenant, and flags unauthenticated ports, "where it is safe and authorised". Scope is limited to those check types on the homepage. — [ShadowMap](https://shadowmap.com/)

**Remediation ownership and closed-loop fix verification**
- CloudSEK: Nexus AI page does not mention ticket creation, owner assignment or fix verification; MCP data includes incident "owners" and "audit trail". Reviewers ask for remediation steps and more workflow automation. — [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai); [CloudSEK MCP](https://www.cloudsek.com/mcp); [AWS Marketplace reviews, BeVigil](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-s3n3nvzi7l6r4?page=1)
- ShadowMap: prioritised action queue, SLA-violation tracking, findings re-scored on each scan. No explicit description of routing to the responsible internal team or proving a fix. — [ShadowMap](https://shadowmap.com/)

**Correlation with internal, cloud and identity context**
- CloudSEK positions itself as "outside the firewall"; named internal touchpoints are SIEM/SOAR/ticketing exports, AIVigil read-only connectors, and the Commvault Active Directory integration. — [CloudSEK platform page](https://www.cloudsek.com/platform); [CloudSEK llm-info](https://www.cloudsek.com/llm-info)
- ShadowMap's only stated internal check is leaked passwords against an Entra ID tenant. — [ShadowMap](https://shadowmap.com/)

**Non-human identity and OAuth/SaaS-to-SaaS exposure**
- AIVigil's page does not cover OAuth grants or SaaS-to-SaaS connections; closest items are leaked API keys/model tokens and agent tool access. — [CloudSEK AIVigil knowledge base](https://www.cloudsek.com/knowledge-base/aivigil-for-ai-infrastructure)
- ShadowMap covers leaked secrets, session cookies and tokens from stealer logs; no OAuth-grant or SaaS-to-SaaS inventory is described. — [ShadowMap](https://shadowmap.com/)

**Vendor-incident blast radius**
- SVigil offers continuous vendor posture and fourth-party mapping; ShadowMap offers third-party exposure scoring. Neither page describes mapping a specific vendor breach to the customer's own data, credentials, tokens or integrations shared with that vendor. A reviewer asked CloudSEK for more vendor-assessment data. — [CloudSEK llm-info](https://www.cloudsek.com/llm-info); [ShadowMap](https://shadowmap.com/); [AWS Marketplace, XVigil](https://aws.amazon.com/marketplace/pp/prodview-hwpvn62c5w7t6)

**Financial risk quantification**
- CloudSEK: "estimate monetary impact", no methodology. ShadowMap: "Value Narrative" and a customer story about a board number with a confidence boundary, no methodology. — [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai); [ShadowMap](https://shadowmap.com/)

**Regulator-ready evidence**
- CloudSEK: AI-BOM mapped to OWASP LLM Top 10, NIST AI RMF and EU AI Act; NIS2/DORA positioning comes through the Tech Mahindra services partnership, and the Nexus AI page maps to no regulation. — [CloudSEK llm-info](https://www.cloudsek.com/llm-info); [CloudSEK Nexus AI](https://www.cloudsek.com/platform/nexus-ai)
- ShadowMap lists "Regulatory Intelligence" and executive dashboards but does not explicitly claim compliance reporting. — [ShadowMap](https://shadowmap.com/)

**Pricing transparency and automation depth**
- CloudSEK: no website pricing, AWS list prices only. ShadowMap: pricing page exists; figures not verified here. — [AWS Marketplace, XVigil](https://aws.amazon.com/marketplace/pp/prodview-hwpvn62c5w7t6); [ShadowMap](https://shadowmap.com/)
- CloudSEK: API token, 50+ integrations, query-oriented MCP server. ShadowMap: 95 integrations. Neither publishes evidence of write-path automation (auto-revoke, auto-rotate, auto-close with verification). — [CloudSEK MCP](https://www.cloudsek.com/mcp); [ShadowMap](https://shadowmap.com/)

### Inferences
- Both products stop at the organisation's edge. They can say "this credential/token/asset is exposed" but not "this identity still has these live privileges inside your tenant, owned by this team, and here is proof it was revoked". The 2022 CloudSEK breach (stolen Jira session cookie) and the 2025 Oracle SSO/LDAP leak both turned on exactly that missing inside view.
- The clearest shared gap, supported by reviewer complaints about noise, missing remediation steps and incomplete SOC automation, is the hand-off from external finding to accountable internal owner to verified fix with retained evidence.
- Second shared gap: vendor incidents. Both score vendors from outside; neither documents answering "vendor X was breached today — which of our secrets, OAuth grants, data flows and integrations touch X, and are they rotated?"
- Third shared gap: quantification and evidence. Both offer a board number without a published model, and neither documents exportable, time-stamped evidence packs aligned to DORA, NIS2, SEBI CSCRF or RBI requirements.
- Non-human identity and SaaS-to-SaaS exposure is unaddressed by both except as leaked-secret detection. This area has dedicated vendors (not researched here), so novelty would lie in joining it to external exposure evidence, not in NHI inventory alone.

### Gaps
- All "does not do" statements rest on public marketing pages; private documentation, roadmaps or demo-only features could contradict them.
- ShadowMap's individual module pages, docs and API reference were not fetched; its remediation, ownership and compliance features may be deeper than the homepage shows.
- Adjacent categories that may already solve these gaps (CTEM/exposure validation, NHI security, SaaS security posture, cyber risk quantification vendors) were outside this task's scope and were not researched.
