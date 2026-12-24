-- Identity and tenancy: organisations, users, sessions, memberships and API keys.
--
-- Privileges are granted per column where the server only needs to change some of them. In particular it can
-- never change users.is_operator or users.email, or move a row to another organisation or user.

create table public.organizations (
    id         uuid        primary key,
    slug       text        not null constraint organizations_slug_key unique
                           constraint organizations_slug_check check (slug ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    name       text        not null constraint organizations_name_check check (char_length(name) between 1 and 200),
    created_at timestamptz not null
);
create index organizations_created_at_idx on public.organizations (created_at, id);
grant select, insert on public.organizations to quittance_runtime;

create table public.users (
    id                   uuid        primary key,
    email                text        not null constraint users_email_check
                                     check (char_length(email) <= 254 and email ~ '^[^[:space:]@]+@[^[:space:]@]+$'),
    display_name         text        not null constraint users_display_name_check check (char_length(display_name) between 1 and 200),
    password_hash        text        not null constraint users_password_hash_check check (password_hash like '$argon2id$%'),
    is_operator          boolean     not null default false,
    must_change_password boolean     not null default false,
    created_at           timestamptz not null,
    -- Locks the person out of the whole installation. See docs/deployment/database.md.
    disabled_at          timestamptz,
    -- The admin who created the account, and in which organisation. Nobody proves that an address is theirs, so
    -- whoever adds the account to another organisation must be able to see this. Null for the account of the setup.
    created_by           uuid        references public.users (id),
    created_in_org_id    uuid        references public.organizations (id),
    constraint users_created_check check ((created_by is null) = (created_in_org_id is null))
);
create unique index users_email_key on public.users (lower(email));
grant select, insert, update (password_hash, must_change_password) on public.users to quittance_runtime;

create table public.sessions (
    id            uuid        primary key,
    token_hash    bytea       not null constraint sessions_token_hash_key unique
                              constraint sessions_token_hash_check check (octet_length(token_hash) = 32),
    user_id       uuid        not null references public.users (id) on delete cascade,
    -- Null for an operator who belongs to no organisation.
    active_org_id uuid        references public.organizations (id),
    csrf_secret   bytea       not null constraint sessions_csrf_secret_check check (octet_length(csrf_secret) = 32),
    created_at    timestamptz not null,
    last_seen_at  timestamptz not null,
    expires_at    timestamptz not null,
    constraint sessions_times_check check (last_seen_at >= created_at and expires_at > created_at)
);
create index sessions_user_id_idx on public.sessions (user_id);
create index sessions_expires_at_idx on public.sessions (expires_at);
grant select, insert, delete, update (active_org_id, last_seen_at) on public.sessions to quittance_runtime;

create table public.memberships (
    org_id      uuid        not null references public.organizations (id),
    user_id     uuid        not null references public.users (id),
    role        text        not null constraint memberships_role_check check (role in ('admin', 'approver', 'analyst', 'viewer')),
    created_at  timestamptz not null,
    disabled_at timestamptz,
    primary key (org_id, user_id)
);
create index memberships_user_id_idx on public.memberships (user_id);
create index memberships_list_idx on public.memberships (org_id, created_at, user_id);
alter table public.memberships enable row level security;
alter table public.memberships force row level security;
create policy tenant_isolation on public.memberships
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert, update (role, disabled_at) on public.memberships to quittance_runtime;

create table public.api_keys (
    id           uuid        primary key,
    org_id       uuid        not null references public.organizations (id),
    name         text        not null constraint api_keys_name_check check (char_length(name) between 1 and 100),
    secret_hash  bytea       not null constraint api_keys_secret_hash_key unique
                             constraint api_keys_secret_hash_check check (octet_length(secret_hash) = 32),
    -- The start of the secret, by which people recognise a key.
    prefix       text        not null constraint api_keys_prefix_check check (char_length(prefix) = 12),
    role         text        not null constraint api_keys_role_check check (role in ('admin', 'approver', 'analyst', 'viewer')),
    created_by   uuid        not null references public.users (id),
    created_at   timestamptz not null,
    last_used_at timestamptz,
    revoked_at   timestamptz
);
create index api_keys_list_idx on public.api_keys (org_id, created_at, id);
create index api_keys_creator_idx on public.api_keys (org_id, created_by) where revoked_at is null;
alter table public.api_keys enable row level security;
alter table public.api_keys force row level security;
create policy tenant_isolation on public.api_keys
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
grant select, insert, update (last_used_at, revoked_at) on public.api_keys to quittance_runtime;

-- Look-ups that are needed before the organisation is known. They run as the owner of the schema, to whom
-- FORCE ROW LEVEL SECURITY applies as well. These policies let the owner read, but only while one of the
-- functions below has set app.definer_lookup. Setting it does not help the server, because the policies do not
-- apply to its role. The functions cannot use a SET clause for this: only a superuser may name a custom
-- parameter there.

create policy definer_lookup on public.memberships for select to current_user
    using (current_setting('app.definer_lookup', true) = 'user_memberships');
create policy definer_lookup on public.api_keys for select to current_user
    using (current_setting('app.definer_lookup', true) = 'api_key_by_hash');

-- The organisations one user can act in, the oldest membership first.
create function public.user_memberships(for_user uuid)
    returns table (org_id uuid, slug text, name text, role text)
    language plpgsql security definer
    set search_path = pg_catalog, pg_temp
as $$
begin
    perform set_config('app.definer_lookup', 'user_memberships', true);
    return query
        select m.org_id, o.slug, o.name, m.role
        from public.memberships m
        join public.organizations o on o.id = m.org_id
        where m.user_id = for_user and m.disabled_at is null
        order by m.created_at, m.org_id;
    perform set_config('app.definer_lookup', '', true);
end
$$;
revoke all on function public.user_memberships(uuid) from public;
grant execute on function public.user_memberships(uuid) to quittance_runtime;

-- The key with this secret, unless it has been revoked or its creator is locked out of the installation.
create function public.api_key_by_hash(hash bytea)
    returns table (id uuid, org_id uuid, role text, last_used_at timestamptz)
    language plpgsql security definer
    set search_path = pg_catalog, pg_temp
as $$
begin
    perform set_config('app.definer_lookup', 'api_key_by_hash', true);
    return query
        select k.id, k.org_id, k.role, k.last_used_at
        from public.api_keys k
        join public.users u on u.id = k.created_by
        where k.secret_hash = hash and k.revoked_at is null and u.disabled_at is null;
    perform set_config('app.definer_lookup', '', true);
end
$$;
revoke all on function public.api_key_by_hash(bytea) from public;
grant execute on function public.api_key_by_hash(bytea) to quittance_runtime;
