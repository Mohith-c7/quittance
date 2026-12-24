-- Evidence packs that were made for a period of the ledger. docs/architecture/evidence-spec.md, section 8, defines the
-- content. What has been handed out must not change afterwards, so the table is append-only.

create table public.packs (
    id                   uuid        primary key,
    org_id               uuid        not null references public.organizations (id),
    created_at           timestamptz not null,
    -- Who made it: a person or an API key.
    created_by_user_id   uuid        references public.users (id),
    created_by_key_id    uuid        references public.api_keys (id),
    -- The period that was asked for. The end is not included.
    period_from          timestamptz not null,
    period_to            timestamptz not null,
    -- The entries that were recorded in it, and the last entry of the ledger at that time, which the checkpoint names.
    from_seq             bigint      not null,
    to_seq               bigint      not null,
    head_seq             bigint      not null,
    observations         integer     not null constraint packs_observations_check check (observations >= 0),
    -- Whether a verdict in it was made with a quorum of 1 of 1.
    single_vantage_point boolean     not null,
    -- Fingerprint of the key that signed the checkpoint.
    ledger_key           bytea       not null constraint packs_ledger_key_check check (octet_length(ledger_key) = 32),
    -- The file. The limit is packs.MaxBytes.
    content              bytea       not null constraint packs_content_check check (octet_length(content) between 1 and 67108864),
    digest               bytea       not null constraint packs_digest_check check (digest = sha256(content)),
    constraint packs_creator_check check (num_nonnulls(created_by_user_id, created_by_key_id) = 1),
    constraint packs_period_check check (period_from < period_to),
    constraint packs_range_check check (1 <= from_seq and from_seq <= to_seq and to_seq <= head_seq),
    constraint packs_head_fkey foreign key (org_id, head_seq) references public.ledger_entries (org_id, seq)
);
-- Downloads read the file in parts, which would each take as long as the whole if it were compressed.
alter table public.packs alter column content set storage external;
create index packs_list_idx on public.packs (org_id, created_at, id);
alter table public.packs enable row level security;
alter table public.packs force row level security;
create policy tenant_isolation on public.packs
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert on public.packs to quittance_runtime;
create trigger reject_update_delete before update or delete on public.packs
    for each row execute function public.reject_append_only_change();
create trigger reject_truncate before truncate on public.packs
    for each statement execute function public.reject_append_only_change();

alter table public.audit_events drop constraint audit_events_target_type_check;
alter table public.audit_events add constraint audit_events_target_type_check
    check (target_type in ('user', 'api_key', 'organization', 'domain', 'vantage', 'pack'));
