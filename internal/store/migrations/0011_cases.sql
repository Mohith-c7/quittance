-- Exposure cases, the findings that share them, and which ledger entries are about which case.
--
-- What a case is decided by is in internal/cases (docs/decisions/0015-case-decisions.md). The columns of `cases` are the facts
-- of those decisions, and what lists sort and filter by. Whatever depends on the time, on the proof of the domain or on who
-- asks is worked out for each question and not stored.

create table public.cases (
    id                         uuid        primary key,
    org_id                     uuid        not null references public.organizations (id),
    -- finding-mapping.md, section 5. Findings with the same one share the case.
    fingerprint                bytea       not null constraint cases_fingerprint_check check (octet_length(fingerprint) = 32),
    hostname                   text        not null constraint cases_hostname_check
                                           check (char_length(hostname) <= 253 and hostname ~ '^[a-z0-9_-]+(\.[a-z0-9_-]+)+$'),
    -- The domain that the host name is under. Null after the domain was removed, until the host name is back.
    domain_id                  uuid,
    domain_name                text        not null,
    -- When checks ended to be allowed under a domain that was removed since, and the entry that last removed the domain.
    proof_ended_at             timestamptz,
    removed_seq                bigint,
    removed_at                 timestamptz,
    -- The claim of the first finding, and the form of it that lists sort and search by.
    title                      text        not null constraint cases_title_check check (char_length(title) <= 200),
    title_key                  text        not null,
    severity                   text        not null constraint cases_severity_check check (severity in ('critical', 'high', 'medium', 'low', 'info')),
    sources                    text[]      not null constraint cases_sources_check check (cardinality(sources) >= 1),
    findings                   integer     not null constraint cases_findings_check check (findings >= 1),
    -- Either the check that decides the case, or why there is none. Neither changes.
    mapping_version            integer     not null constraint cases_mapping_version_check check (mapping_version >= 1),
    recipe                     text,
    recipe_version             integer     constraint cases_recipe_version_check check (recipe_version >= 1),
    params                     text        constraint cases_params_check check (octet_length(params) between 2 and 8192),
    cause                      text,

    state                      text        not null constraint cases_state_check check (state in (
                                               'new', 'confirmed', 'not_reproduced', 'unverifiable', 'remediating', 'verifying',
                                               'closed_verified', 'closed_attested', 'risk_accepted')),
    -- The newest entry about the case. An action names the one that it is based on.
    version                    bigint      not null,
    created_seq                bigint      not null,
    created_at                 timestamptz not null,
    -- The entry that brought the case into its state, and the run that decided it, if one did.
    entered_seq                bigint      not null,
    entered_at                 timestamptz not null,
    entered_event              text        not null,
    entered_reason             text,
    entered_run_id             uuid,
    -- The run that the case waits for. It is null again as soon as the run is concluded or the case has left the state.
    running_run_id             uuid,
    -- The last run that was applied since then, and how many in a row could not tell.
    attempt_run_created_at     timestamptz,
    attempt_run_ended_at       timestamptz,
    attempt_run_exposed        boolean,
    attempt_run_seq            bigint,
    undecided                  integer     not null constraint cases_undecided_check check (undecided >= 0),
    suspended_seq              bigint,
    suspended_at               timestamptz,
    -- The entry that last confirmed the exposure.
    confirmed_seq              bigint,
    confirmed_at               timestamptz,
    due_at                     timestamptz,
    work_by_type               text        constraint cases_work_by_type_check check (work_by_type in ('user', 'api_key')),
    work_by_id                 text,
    -- The claimed fix with the policy snapshot of the attempt, and how far the attempt is.
    claim_seq                  bigint,
    claimed_at                 timestamptz,
    claim_m                    integer,
    claim_n                    integer,
    claim_k                    integer,
    claim_min_interval_seconds bigint,
    claim_window_seconds       bigint,
    claim_run_seq              bigint,
    claim_run_at               timestamptz,
    clean_runs                 integer,
    first_clean_at             timestamptz,
    -- The watch over a verified closure. A re-check answers the entry watch_seq.
    watch_seq                  bigint,
    watch_since                timestamptz,
    watch_due_at               timestamptz,
    watch_finding_at           timestamptz,
    -- How often the case became new, a fix was claimed and the case was closed as verified.
    reproductions              integer     not null constraint cases_reproductions_check check (reproductions >= 0),
    fix_attempts               integer     not null constraint cases_fix_attempts_check check (fix_attempts >= 0),
    watches                    integer     not null constraint cases_watches_check check (watches >= 0),
    -- The last concluded run, also if it was not applied.
    last_run_id                uuid,
    last_run_at                timestamptz,
    -- What the applied runs say about the limits of the evidence.
    observed_reasons           text[]      not null,
    single_vantage_point       boolean     not null,
    relaxed_network            boolean     not null,
    -- The entry that last stated a finding. Repeated findings without an entry of their own refer to it.
    finding_seq                bigint      not null,
    -- When the scheduler has to look at the case, or null if nothing happens to it by itself. planned_seq is the policy that
    -- this was worked out under.
    next_at                    timestamptz,
    planned_seq                bigint      not null,

    constraint cases_org_id_fingerprint_key unique (org_id, fingerprint),
    constraint cases_org_id_id_key unique (org_id, id),
    constraint cases_check_check check (
        (recipe is null) = (recipe_version is null) and (recipe is null) = (params is null) and (recipe is null) = (cause is not null)),
    -- A case without a recipe is never checked (evidence-spec.md, section 4.6), and one with a recipe never becomes unverifiable.
    constraint cases_without_recipe_check check (
        recipe is not null or state in ('new', 'unverifiable', 'closed_attested', 'risk_accepted') and running_run_id is null),
    constraint cases_with_recipe_check check (recipe is null or state <> 'unverifiable'),
    constraint cases_version_check check (created_seq <= entered_seq and entered_seq <= version),
    constraint cases_attempt_run_check check (
        (attempt_run_ended_at is null) = (attempt_run_created_at is null) and (attempt_run_ended_at is null) = (attempt_run_exposed is null)),
    constraint cases_suspended_check check ((suspended_seq is null) = (suspended_at is null)),
    constraint cases_confirmed_check check (
        (confirmed_seq is null) = (confirmed_at is null)
        and (state not in ('confirmed', 'remediating', 'verifying', 'closed_verified') or confirmed_seq is not null)),
    constraint cases_due_check check (due_at is null or state in ('confirmed', 'remediating', 'verifying')),
    constraint cases_work_check check (
        (work_by_type is null) = (work_by_id is null) and (work_by_type is null) = (state <> 'remediating')),
    constraint cases_claim_check check (
        num_nonnulls(claim_seq, claimed_at, claim_m, claim_n, claim_k, claim_min_interval_seconds, claim_window_seconds, clean_runs)
            = case when state in ('verifying', 'closed_verified') then 8 else 0 end
        and (claim_run_seq is null) = (claim_run_at is null) and (first_clean_at is null) = (coalesce(clean_runs, 0) = 0)),
    constraint cases_watch_check check (
        num_nonnulls(watch_seq, watch_since, watch_due_at) = case when state = 'closed_verified' then 3 else 0 end
        and (watch_finding_at is null or state = 'closed_verified')),
    constraint cases_last_run_check check ((last_run_id is null) = (last_run_at is null)),
    constraint cases_removed_check check ((removed_seq is null) = (removed_at is null)),
    constraint cases_domain_fkey foreign key (org_id, domain_id) references public.domains (org_id, id) on delete set null (domain_id),
    constraint cases_version_fkey foreign key (org_id, version) references public.ledger_entries (org_id, seq),
    constraint cases_running_run_fkey foreign key (org_id, running_run_id) references public.runs (org_id, id),
    constraint cases_last_run_fkey foreign key (org_id, last_run_id) references public.runs (org_id, id)
);
-- The scheduler asks every few seconds.
create index cases_due_idx on public.cases (org_id, next_at) where next_at is not null;
create index cases_planned_idx on public.cases (org_id, planned_seq) where next_at is not null;
create index cases_hostname_idx on public.cases (org_id, hostname);
create index cases_domain_idx on public.cases (org_id, domain_id);
alter table public.cases enable row level security;
alter table public.cases force row level security;
create policy tenant_isolation on public.cases
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
-- What identifies a case, and its check, never change.
grant select, insert, update (
    domain_id, domain_name, proof_ended_at, removed_seq, removed_at, severity, sources, findings, state, version,
    entered_seq, entered_at, entered_event, entered_reason, entered_run_id, running_run_id,
    attempt_run_created_at, attempt_run_ended_at, attempt_run_exposed, attempt_run_seq, undecided, suspended_seq, suspended_at,
    confirmed_seq, confirmed_at, due_at, work_by_type, work_by_id,
    claim_seq, claimed_at, claim_m, claim_n, claim_k, claim_min_interval_seconds, claim_window_seconds, claim_run_seq, claim_run_at,
    clean_runs, first_clean_at, watch_seq, watch_since, watch_due_at, watch_finding_at,
    reproductions, fix_attempts, watches, last_run_id, last_run_at, observed_reasons, single_vantage_point, relaxed_network,
    finding_seq, next_at, planned_seq) on public.cases to quittance_runtime;

-- What is kept from a claim of an outside source, and nothing else (finding-mapping.md, section 2).
create table public.findings (
    id                 uuid        primary key,
    org_id             uuid        not null,
    case_id            uuid        not null,
    source             text        not null constraint findings_source_check check (source in ('manual', 'nuclei')),
    -- The template id and the protocol of nuclei. Null for a manual finding.
    source_rule_id     text        constraint findings_source_rule_id_check check (char_length(source_rule_id) between 1 and 200),
    type               text        constraint findings_type_check check (char_length(type) between 1 and 200),
    title              text        not null constraint findings_title_check check (char_length(title) <= 200),
    severity           text        not null constraint findings_severity_check check (severity in ('critical', 'high', 'medium', 'low', 'info')),
    -- Where the source matched, apart from the host name, which is that of the case. matched is false if it did not say.
    matched            boolean     not null,
    matched_scheme     text        constraint findings_matched_scheme_check check (matched_scheme in ('http', 'https')),
    matched_port       integer     constraint findings_matched_port_check check (matched_port between 1 and 65535),
    matched_path       text        constraint findings_matched_path_check check (octet_length(matched_path) between 1 and 2048),
    query_removed      boolean     not null,
    parameters_removed boolean     not null,
    path_cut           boolean     not null,
    -- Before the year 10000, which no answer of the API could contain.
    observed_at        timestamptz constraint findings_observed_at_check check (observed_at < '10000-01-01 00:00:00+00'),
    received_at        timestamptz not null,
    received_by_type   text        not null constraint findings_received_by_type_check check (received_by_type in ('user', 'api_key')),
    received_by_id     uuid        not null,
    -- Of the uploaded file.
    file_sha256        bytea       constraint findings_file_sha256_check check (octet_length(file_sha256) = 32),
    -- The entry that recorded the finding. A repeated one has none of its own (docs/decisions/0016-cases-on-the-server.md, section 7):
    -- the entry is then the last that stated a finding of the case.
    entry_seq          bigint      not null,
    repeated           boolean     not null,
    -- Which finding of its case it is, from 1.
    number             integer     not null constraint findings_number_check check (number >= 1),
    constraint findings_matched_check check (
        matched or num_nonnulls(matched_scheme, matched_port, matched_path) = 0 and not (query_removed or parameters_removed or path_cut)),
    constraint findings_file_check check ((source = 'manual') = (file_sha256 is null)),
    constraint findings_number_key unique (org_id, case_id, number),
    constraint findings_case_fkey foreign key (org_id, case_id) references public.cases (org_id, id),
    constraint findings_entry_fkey foreign key (org_id, entry_seq) references public.ledger_entries (org_id, seq)
);
create unique index findings_entry_key on public.findings (org_id, entry_seq) where not repeated;
-- Counting what arrived within a day, for the limits.
create index findings_received_idx on public.findings (org_id, received_at);
alter table public.findings enable row level security;
alter table public.findings force row level security;
create policy tenant_isolation on public.findings
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert on public.findings to quittance_runtime;

-- Which entries of the ledger are about a case. The content is on the ledger only.
create table public.case_entries (
    org_id   uuid   not null,
    seq      bigint not null,
    case_id  uuid   not null,
    -- The state into which the entry moved the case. Null if it did not move it.
    moved_to text   constraint case_entries_moved_to_check check (moved_to in (
                        'new', 'confirmed', 'not_reproduced', 'unverifiable', 'remediating', 'verifying',
                        'closed_verified', 'closed_attested', 'risk_accepted')),
    -- When a person or an API key did it to the case. Null for the system and for findings, which have a limit of their own.
    acted_at timestamptz,
    primary key (org_id, seq),
    constraint case_entries_case_fkey foreign key (org_id, case_id) references public.cases (org_id, id),
    constraint case_entries_entry_fkey foreign key (org_id, seq) references public.ledger_entries (org_id, seq)
);
create index case_entries_case_idx on public.case_entries (org_id, case_id, seq);
create index case_entries_acted_idx on public.case_entries (org_id, acted_at) where acted_at is not null;
alter table public.case_entries enable row level security;
alter table public.case_entries force row level security;
create policy tenant_isolation on public.case_entries
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert on public.case_entries to quittance_runtime;

-- The runs of a case, and the observations that packs look up by their digest.
create index runs_case_idx on public.runs (org_id, case_id, created_at, id) where case_id is not null;
create index observations_digest_idx on public.observations (org_id, envelope_digest);
