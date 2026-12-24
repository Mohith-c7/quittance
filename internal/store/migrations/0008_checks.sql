-- Runs of checks, one job for each vantage point that takes part in a run, and the signed observations.

create table public.runs (
    id                uuid        primary key,
    org_id            uuid        not null references public.organizations (id),
    purpose           text        not null constraint runs_purpose_check check (purpose in ('ownership', 'reproduce', 'verify_fix', 'regression')),
    target            text        not null constraint runs_target_check check (char_length(target) between 1 and 253),
    recipe            text        not null,
    recipe_version    integer     not null constraint runs_recipe_version_check check (recipe_version >= 1),
    -- The canonical form, byte for byte what the vantage points get.
    params            text        not null constraint runs_params_check check (octet_length(params) between 2 and 8192),
    -- What the run is for. domain_id becomes null when the domain is removed.
    domain_id         uuid,
    case_id           uuid,
    -- Which reproduction, fix or watch of the case this is. The runs of a domain have none.
    attempt           integer     constraint runs_attempt_check check (attempt >= 1),
    -- The state that the run was made in, and the entry that it answers. No observation may start before that entry.
    answers_state     text        not null,
    answers_seq       bigint      not null,
    not_before        timestamptz not null,
    -- The quorum of the policy that the run was made under.
    quorum_m          integer     not null,
    quorum_n          integer     not null,
    created_at        timestamptz not null,
    -- After this time the run is concluded with what there is.
    deadline          timestamptz not null,
    -- The conclusion. It is written once.
    concluded_at      timestamptz,
    eligible_vantages integer     constraint runs_eligible_vantages_check check (eligible_vantages >= 0),
    verdict           text        constraint runs_verdict_check check (verdict in ('exposed', 'not_exposed', 'inconclusive')),
    reason            text        constraint runs_reason_check check (reason in ('quorum', 'split', 'insufficient_vantages', 'insufficient_results')),
    netguard          text        constraint runs_netguard_check check (netguard in ('enforced', 'relaxed')),
    -- False if what the run was made for had moved on. The verdict then changed nothing.
    applied           boolean,
    entry_seq         bigint,
    clean_streak      integer     constraint runs_clean_streak_check check (clean_streak >= 0),
    constraint runs_org_id_id_key unique (org_id, id),
    constraint runs_quorum_check check (1 <= quorum_m and quorum_m <= quorum_n and (quorum_n = 1 or 2 * quorum_m > quorum_n)),
    constraint runs_subject_check check (case when purpose = 'ownership' then case_id is null and attempt is null
                                              else case_id is not null and attempt is not null and domain_id is null end),
    constraint runs_deadline_check check (deadline > created_at),
    constraint runs_concluded_check check (
        (concluded_at is null) = (eligible_vantages is null) and (concluded_at is null) = (verdict is null)
        and (concluded_at is null) = (reason is null) and (concluded_at is null) = (netguard is null)
        and (concluded_at is null) = (applied is null)),
    -- A run without an effect has no entry, and an entry concludes one run.
    constraint runs_entry_check check (entry_seq is null or applied),
    constraint runs_entry_key unique (org_id, entry_seq),
    constraint runs_domain_fkey foreign key (org_id, domain_id) references public.domains (org_id, id) on delete set null (domain_id),
    constraint runs_answers_fkey foreign key (org_id, answers_seq) references public.ledger_entries (org_id, seq),
    constraint runs_entry_fkey foreign key (org_id, entry_seq) references public.ledger_entries (org_id, seq)
);
-- One ownership run of a domain, and one run of a case, at a time (evidence-spec.md, section 4.2).
create unique index runs_one_per_domain_idx on public.runs (domain_id) where concluded_at is null;
create unique index runs_one_per_case_idx on public.runs (case_id) where concluded_at is null;
create index runs_open_idx on public.runs (org_id, deadline) where concluded_at is null;
create index runs_created_idx on public.runs (org_id, created_at);
create index runs_target_idx on public.runs (org_id, target, created_at);
create index runs_domain_idx on public.runs (org_id, domain_id, created_at) where domain_id is not null;
alter table public.runs enable row level security;
alter table public.runs force row level security;
create policy tenant_isolation on public.runs
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert,
    update (concluded_at, eligible_vantages, verdict, reason, netguard, applied, entry_seq, clean_streak) on public.runs to quittance_runtime;

-- A concluded run stays as it is, except that it can lose its domain.
create function public.check_run_change() returns trigger
    language plpgsql
    set search_path = pg_catalog, pg_temp
as $$
begin
    if old.concluded_at is not null and to_jsonb(new) - 'domain_id' is distinct from to_jsonb(old) - 'domain_id' then
        raise exception 'run % has been concluded', old.id using errcode = 'object_not_in_prerequisite_state';
    end if;
    return new;
end
$$;
revoke all on function public.check_run_change() from public;
create trigger conclude_once before update on public.runs
    for each row execute function public.check_run_change();

create table public.jobs (
    id               uuid        primary key,
    org_id           uuid        not null,
    run_id           uuid        not null,
    vantage_id       uuid        not null references public.vantages (id),
    -- queued: waits for its vantage point. leased: it works on it, or its lease has run out and it may be leased again.
    -- answered: the observation is stored. abandoned: there will be none. revoked: the vantage point was revoked before
    -- the verdict, so its observation, if there is one, does not count.
    state            text        not null constraint jobs_state_check check (state in ('queued', 'leased', 'answered', 'abandoned', 'revoked')),
    available_at     timestamptz not null,
    -- How often it was leased, and the last lease.
    attempts         integer     not null constraint jobs_attempts_check check (attempts >= 0),
    leased_at        timestamptz,
    lease_expires_at timestamptz,
    constraint jobs_run_id_vantage_id_key unique (run_id, vantage_id),
    constraint jobs_org_id_id_key unique (org_id, id),
    constraint jobs_lease_check check (
        (attempts = 0) = (leased_at is null) and (leased_at is null) = (lease_expires_at is null) and lease_expires_at > leased_at),
    constraint jobs_leased_check check (state not in ('leased', 'answered') or attempts > 0),
    constraint jobs_run_fkey foreign key (org_id, run_id) references public.runs (org_id, id)
);
create index jobs_open_idx on public.jobs (vantage_id, org_id, available_at) where state in ('queued', 'leased');
create index jobs_last_lease_idx on public.jobs (vantage_id, org_id, leased_at) where leased_at is not null;
alter table public.jobs enable row level security;
alter table public.jobs force row level security;
create policy tenant_isolation on public.jobs
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert, update (state, attempts, leased_at, lease_expires_at) on public.jobs to quittance_runtime;

create table public.observations (
    -- It is identified by its job, which is under the signature.
    job_id          uuid        primary key,
    org_id          uuid        not null,
    run_id          uuid        not null,
    vantage_id      uuid        not null references public.vantages (id),
    -- The exact bytes that the vantage point sent. They are never parsed and written again.
    envelope        bytea       not null constraint observations_envelope_check check (octet_length(envelope) between 1 and 262144),
    envelope_digest bytea       not null constraint observations_envelope_digest_check check (envelope_digest = sha256(envelope)),
    -- Repeated from the envelope to count and filter by.
    outcome         text        not null constraint observations_outcome_check check (outcome in ('exposed', 'not_exposed', 'inconclusive')),
    received_at     timestamptz not null,
    constraint observations_job_fkey foreign key (org_id, job_id) references public.jobs (org_id, id),
    constraint observations_run_fkey foreign key (org_id, run_id) references public.runs (org_id, id)
);
create index observations_run_idx on public.observations (org_id, run_id);
create index observations_vantage_idx on public.observations (org_id, vantage_id, received_at);
alter table public.observations enable row level security;
alter table public.observations force row level security;
create policy tenant_isolation on public.observations
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert on public.observations to quittance_runtime;
create trigger reject_update_delete before update or delete on public.observations
    for each row execute function public.reject_append_only_change();
create trigger reject_truncate before truncate on public.observations
    for each statement execute function public.reject_append_only_change();

-- Vantage points work for all organisations, so a look-up has to cross them before a job is leased in the transaction of
-- its organisation. It answers only which organisations have work for one vantage point, first those that it has not
-- worked for the longest. 0002_identity.sql explains the second policy.
create policy definer_lookup on public.jobs for select to current_user
    using (current_setting('app.definer_lookup', true) = 'organizations_with_jobs');
create function public.organizations_with_jobs(for_vantage uuid, at timestamptz)
    returns table (org_id uuid)
    language plpgsql security definer
    set search_path = pg_catalog, pg_temp
as $$
begin
    perform set_config('app.definer_lookup', 'organizations_with_jobs', true);
    return query
        select w.org_id
        from (select distinct j.org_id from public.jobs j
              where j.vantage_id = for_vantage and j.state in ('queued', 'leased') and j.available_at <= at
                and (j.state = 'queued' or j.lease_expires_at <= at)) w
        order by (select max(l.leased_at) from public.jobs l
                  where l.vantage_id = for_vantage and l.org_id = w.org_id and l.leased_at is not null) nulls first, w.org_id;
    perform set_config('app.definer_lookup', '', true);
end
$$;
revoke all on function public.organizations_with_jobs(uuid, timestamptz) from public;
grant execute on function public.organizations_with_jobs(uuid, timestamptz) to quittance_runtime;
