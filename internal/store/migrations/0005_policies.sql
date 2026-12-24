-- The policy in force for each organisation. The ledger has every policy that ever was; this row is the last one, with
-- the quotas, which are not evidence. internal/policy sets further limits. The constraints here are those that
-- verification relies on.

create table public.policies (
    org_id                       uuid        primary key references public.organizations (id),
    -- The policy-event that put the policy in force. It is also the version that two admins compare.
    ledger_seq                   bigint      not null,
    quorum_m                     integer     not null,
    quorum_n                     integer     not null,
    closure_k                    integer     not null constraint policies_closure_k_check check (closure_k >= 1),
    closure_min_interval_seconds bigint      not null constraint policies_closure_min_interval_check check (closure_min_interval_seconds >= 0),
    verification_window_seconds  bigint      not null constraint policies_verification_window_check check (verification_window_seconds >= 1),
    recheck_interval_seconds     bigint      not null constraint policies_recheck_interval_check check (recheck_interval_seconds >= 1),
    proof_validity_seconds       bigint      not null constraint policies_proof_validity_check
                                             check (proof_validity_seconds between 1 and 90 * 24 * 60 * 60),
    four_eyes                    boolean     not null,
    sla_critical_days            integer     not null constraint policies_sla_critical_check check (sla_critical_days >= 0),
    sla_high_days                integer     not null constraint policies_sla_high_check check (sla_high_days >= 0),
    sla_medium_days              integer     not null constraint policies_sla_medium_check check (sla_medium_days >= 0),
    sla_low_days                 integer     not null constraint policies_sla_low_check check (sla_low_days >= 0),
    max_hostnames                integer     not null constraint policies_max_hostnames_check check (max_hostnames >= 1),
    max_open_cases               integer     not null constraint policies_max_open_cases_check check (max_open_cases >= 1),
    max_pending_runs             integer     not null constraint policies_max_pending_runs_check check (max_pending_runs >= 1),
    max_runs_per_hour            integer     not null constraint policies_max_runs_per_hour_check check (max_runs_per_hour >= 1),
    min_check_spacing_seconds    integer     not null constraint policies_min_check_spacing_check check (min_check_spacing_seconds >= 1),
    changed_at                   timestamptz not null,
    constraint policies_quorum_check check (1 <= quorum_m and quorum_m <= quorum_n),
    constraint policies_majority_check check (quorum_n = 1 or 2 * quorum_m > quorum_n),
    constraint policies_entry_fkey foreign key (org_id, ledger_seq) references public.ledger_entries (org_id, seq)
);
alter table public.policies enable row level security;
alter table public.policies force row level security;
create policy tenant_isolation on public.policies
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert,
    update (ledger_seq, quorum_m, quorum_n, closure_k, closure_min_interval_seconds, verification_window_seconds,
            recheck_interval_seconds, proof_validity_seconds, four_eyes, sla_critical_days, sla_high_days, sla_medium_days,
            sla_low_days, max_hostnames, max_open_cases, max_pending_runs, max_runs_per_hour, min_check_spacing_seconds, changed_at)
    on public.policies to quittance_runtime;
