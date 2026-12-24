-- Domains, the proof that the organisation controls them, and their host names.
--
-- Foreign keys between tenant tables include the organisation, because the check of a foreign key does not see row-level
-- security: a row could otherwise point to one of another organisation.

create table public.domains (
    id            uuid        primary key,
    org_id        uuid        not null references public.organizations (id),
    -- Lower case, A-label form, no trailing dot.
    name          text        not null constraint domains_name_check
                              check (char_length(name) <= 253 and name ~ '^[a-z0-9_-]+(\.[a-z0-9_-]+)+$'),
    -- The caller who added it.
    added_by_type text        not null constraint domains_added_by_type_check check (added_by_type in ('user', 'api_key')),
    added_by_id   uuid        not null,
    added_at      timestamptz not null,
    -- Not unique across organisations: two may claim the same domain, each with its own challenge.
    constraint domains_org_id_name_key unique (org_id, name),
    constraint domains_org_id_id_key unique (org_id, id)
);
alter table public.domains enable row level security;
alter table public.domains force row level security;
create policy tenant_isolation on public.domains
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert, delete on public.domains to quittance_runtime;

create table public.ownership_proofs (
    domain_id          uuid        primary key,
    org_id             uuid        not null,
    -- What the organisation publishes in the DNS. It is no secret. A domain that is added again gets another one.
    challenge          text        not null constraint ownership_proofs_challenge_key unique
                                   constraint ownership_proofs_challenge_check check (challenge ~ '^quittance-challenge=[A-Za-z0-9_-]{43}$'),
    -- pending: it has never succeeded. valid: checks are allowed until expires_at. failed: too many checks in a row did
    -- not find the record. expired: it ended without a renewal.
    state              text        not null constraint ownership_proofs_state_check check (state in ('pending', 'valid', 'failed', 'expired')),
    -- When it last succeeded, and when it ends without a renewal. One that has failed ended with decided_seq, before that.
    verified_at        timestamptz,
    expires_at         timestamptz,
    consecutive_misses integer     not null constraint ownership_proofs_consecutive_misses_check check (consecutive_misses >= 0),
    -- The entry that recorded the challenge.
    issued_seq         bigint      not null,
    -- The entry that last proved, renewed or ended the proof.
    decided_seq        bigint,
    -- The entry that the next check has to follow: the last one with the challenge or a verdict (evidence-spec.md, 4.2).
    answers_seq        bigint      not null,
    -- Null if it is checked only when somebody asks: it was never proven, for a long time.
    next_check_at      timestamptz,
    constraint ownership_proofs_pending_check check (
        (state = 'pending') = (verified_at is null) and (state = 'pending') = (expires_at is null) and (state = 'pending') = (decided_seq is null)),
    constraint ownership_proofs_validity_check check (expires_at > verified_at and expires_at <= verified_at + interval '2160 hours'),
    constraint ownership_proofs_domain_fkey foreign key (org_id, domain_id) references public.domains (org_id, id) on delete cascade,
    constraint ownership_proofs_issued_fkey foreign key (org_id, issued_seq) references public.ledger_entries (org_id, seq),
    constraint ownership_proofs_decided_fkey foreign key (org_id, decided_seq) references public.ledger_entries (org_id, seq),
    constraint ownership_proofs_answers_fkey foreign key (org_id, answers_seq) references public.ledger_entries (org_id, seq)
);
create index ownership_proofs_due_idx on public.ownership_proofs (org_id, next_check_at);
create index ownership_proofs_expiry_idx on public.ownership_proofs (org_id, expires_at) where state = 'valid';
alter table public.ownership_proofs enable row level security;
alter table public.ownership_proofs force row level security;
create policy tenant_isolation on public.ownership_proofs
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert, update (state, verified_at, expires_at, consecutive_misses, decided_seq, answers_seq, next_check_at)
    on public.ownership_proofs to quittance_runtime;

create table public.hostnames (
    id            uuid        primary key,
    org_id        uuid        not null,
    domain_id     uuid        not null,
    name          text        not null constraint hostnames_name_check
                              check (char_length(name) <= 253 and name ~ '^[a-z0-9_-]+(\.[a-z0-9_-]+)+$'),
    -- Whether somebody added it, or a finding needed it.
    origin        text        not null constraint hostnames_origin_check check (origin in ('manual', 'finding')),
    added_by_type text        not null constraint hostnames_added_by_type_check check (added_by_type in ('user', 'api_key')),
    added_by_id   uuid        not null,
    added_at      timestamptz not null,
    constraint hostnames_org_id_name_key unique (org_id, name),
    constraint hostnames_domain_fkey foreign key (org_id, domain_id) references public.domains (org_id, id) on delete cascade
);
create index hostnames_list_idx on public.hostnames (org_id, domain_id, name);
alter table public.hostnames enable row level security;
alter table public.hostnames force row level security;
create policy tenant_isolation on public.hostnames
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert, delete on public.hostnames to quittance_runtime;

alter table public.audit_events drop constraint audit_events_target_type_check;
alter table public.audit_events add constraint audit_events_target_type_check
    check (target_type in ('user', 'api_key', 'organization', 'domain'));
