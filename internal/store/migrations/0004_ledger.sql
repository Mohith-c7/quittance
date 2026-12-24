-- The signed ledger of each organisation: its keys, its entries and the checkpoints issued for it.
-- docs/architecture/evidence-spec.md defines the content; ARCHITECTURE.md, section 4, the lock order.

create table public.signing_keys (
    id                    uuid        primary key,
    org_id                uuid        not null references public.organizations (id),
    public_key            bytea       not null constraint signing_keys_public_key_check check (octet_length(public_key) = 32),
    -- Of the public key, as evidence uses it. A key belongs to one ledger only.
    fingerprint           bytea       not null constraint signing_keys_fingerprint_key unique
                                      constraint signing_keys_fingerprint_check check (fingerprint = sha256(public_key)),
    -- The 32-byte Ed25519 seed under the master key. The length is that of the ciphertext, so that a seed in clear is
    -- refused. Null once the key is retired: nothing may be signed with it again.
    encrypted_private_key bytea       constraint signing_keys_encrypted_private_key_check check (octet_length(encrypted_private_key) = 70),
    -- The first and the last entry that the key signs. The last is the rotation that names its successor.
    active_from_seq       bigint      not null constraint signing_keys_active_from_seq_check check (active_from_seq >= 1),
    retired_at_seq        bigint,
    created_at            timestamptz not null,
    retired_at            timestamptz,
    constraint signing_keys_range_check check (retired_at_seq >= active_from_seq),
    constraint signing_keys_retired_check check (
        (retired_at_seq is null) = (encrypted_private_key is not null) and (retired_at_seq is null) = (retired_at is null)),
    constraint signing_keys_org_id_active_from_seq_key unique (org_id, active_from_seq)
);
create unique index signing_keys_one_active_idx on public.signing_keys (org_id) where retired_at_seq is null;
alter table public.signing_keys enable row level security;
alter table public.signing_keys force row level security;
create policy tenant_isolation on public.signing_keys
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert, update (encrypted_private_key, retired_at_seq, retired_at) on public.signing_keys to quittance_runtime;

create table public.ledger_entries (
    org_id      uuid        not null references public.organizations (id),
    seq         bigint      not null,
    -- The predicate type without its common beginning and its version. Repeated from the envelope to filter by.
    kind        text        not null constraint ledger_entries_kind_check
                            check (kind in ('key-event', 'policy-event', 'ownership-proof', 'case-event', 'action-event')),
    recorded_at timestamptz not null,
    entry_hash  bytea       not null constraint ledger_entries_entry_hash_key unique,
    -- The exact bytes that were signed. They are never parsed and written again.
    envelope    bytea       not null constraint ledger_entries_envelope_check check (octet_length(envelope) between 1 and 1048576),
    primary key (org_id, seq)
);
create index ledger_entries_kind_idx on public.ledger_entries (org_id, kind, seq);
create index ledger_entries_time_idx on public.ledger_entries (org_id, recorded_at);
alter table public.ledger_entries enable row level security;
alter table public.ledger_entries force row level security;
create policy tenant_isolation on public.ledger_entries
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert on public.ledger_entries to quittance_runtime;

-- An entry must continue the chain: the next number, the hash of section 5 of the specification, and a time that is
-- not before that of the previous entry. The program sees to this too; here it holds for every writer. Two
-- transactions that add the same number at the same time meet at the primary key.
create function public.check_ledger_entry() returns trigger
    language plpgsql
    set search_path = pg_catalog, pg_temp
as $$
declare
    head record;
begin
    select e.seq, e.entry_hash, e.recorded_at into head
    from public.ledger_entries e
    where e.org_id = new.org_id
    order by e.seq desc
    limit 1;
    if not found then
        select 0::bigint as seq, decode(repeat('00', 32), 'hex') as entry_hash, '-infinity'::timestamptz as recorded_at into head;
    end if;
    if new.seq is distinct from head.seq + 1 then
        raise exception 'ledger entry % does not follow entry %', new.seq, head.seq using errcode = 'check_violation';
    end if;
    if new.entry_hash is distinct from sha256(
        convert_to('quittance-ledger-entry-v1', 'UTF8') || '\x00'::bytea || uuid_send(new.org_id) || int8send(new.seq)
        || head.entry_hash || sha256(new.envelope)) then
        raise exception 'ledger entry % has the wrong hash', new.seq using errcode = 'check_violation';
    end if;
    if new.recorded_at is null or new.recorded_at < head.recorded_at then
        raise exception 'ledger entry % is recorded before entry %', new.seq, head.seq using errcode = 'check_violation';
    end if;
    return new;
end
$$;
revoke all on function public.check_ledger_entry() from public;

create trigger check_chain before insert on public.ledger_entries
    for each row execute function public.check_ledger_entry();
create trigger reject_update_delete before update or delete on public.ledger_entries
    for each row execute function public.reject_append_only_change();
create trigger reject_truncate before truncate on public.ledger_entries
    for each statement execute function public.reject_append_only_change();

-- A key changes once: when it is retired by the entry at the head of the ledger, and loses its private part.
create function public.check_signing_key_change() returns trigger
    language plpgsql
    set search_path = pg_catalog, pg_temp
as $$
begin
    if tg_op = 'UPDATE' then
        if old.retired_at_seq is null and new.retired_at_seq is not null
            and (old.id, old.org_id, old.public_key, old.fingerprint, old.active_from_seq, old.created_at)
              = (new.id, new.org_id, new.public_key, new.fingerprint, new.active_from_seq, new.created_at)
            and exists (select from public.ledger_entries e where e.org_id = old.org_id and e.seq = new.retired_at_seq and e.kind = 'key-event')
            and not exists (select from public.ledger_entries e where e.org_id = old.org_id and e.seq > new.retired_at_seq)
        then
            return new;
        end if;
    end if;
    raise exception 'a signing key can only be retired, by the last entry of its ledger' using errcode = 'object_not_in_prerequisite_state';
end
$$;
revoke all on function public.check_signing_key_change() from public;

create trigger only_retire before update or delete on public.signing_keys
    for each row execute function public.check_signing_key_change();
create trigger reject_truncate before truncate on public.signing_keys
    for each statement execute function public.reject_append_only_change();

create table public.ledger_checkpoints (
    id        uuid        primary key,
    org_id    uuid        not null,
    seq       bigint      not null,
    issued_at timestamptz not null,
    -- The exact bytes that were signed.
    envelope  bytea       not null constraint ledger_checkpoints_envelope_check check (octet_length(envelope) between 1 and 1048576),
    constraint ledger_checkpoints_entry_fkey foreign key (org_id, seq) references public.ledger_entries (org_id, seq)
);
create index ledger_checkpoints_list_idx on public.ledger_checkpoints (org_id, issued_at, id);
alter table public.ledger_checkpoints enable row level security;
alter table public.ledger_checkpoints force row level security;
create policy tenant_isolation on public.ledger_checkpoints
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert on public.ledger_checkpoints to quittance_runtime;
create trigger reject_update_delete before update or delete on public.ledger_checkpoints
    for each row execute function public.reject_append_only_change();
create trigger reject_truncate before truncate on public.ledger_checkpoints
    for each statement execute function public.reject_append_only_change();
