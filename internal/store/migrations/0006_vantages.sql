-- Vantage points of the installation. All organisations share them, so these tables have no organisation. Which of them
-- an organisation's evidence may rest on follows from the key events on its ledger, not from this table alone.

create table public.vantages (
    id               uuid        primary key,
    -- Chosen with the enrolment token. It appears in tables, files and commands.
    name             text        not null constraint vantages_name_check check (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    operator_class   text        not null constraint vantages_operator_class_check check (operator_class in ('built_in', 'operator')),
    -- A vantage point has one key for as long as it exists (evidence-spec.md, section 4.3).
    public_key       bytea       not null constraint vantages_public_key_key unique
                                 constraint vantages_public_key_check check (octet_length(public_key) = 32),
    -- SHA-256 of the bearer credential. The vantage point inside the server has none, because it makes no requests.
    credential_hash  bytea       constraint vantages_credential_hash_key unique
                                 constraint vantages_credential_hash_check check (octet_length(credential_hash) = 32),
    enrolled_at      timestamptz not null,
    revoked_at       timestamptz,
    -- What it said when it last asked for work. All null until then.
    last_seen_at     timestamptz,
    agent_version    text        constraint vantages_agent_version_check check (char_length(agent_version) between 1 and 200),
    address_families text[]      constraint vantages_address_families_check check (address_families <@ array['ipv4', 'ipv6']),
    -- Its clock minus that of the server.
    clock_offset_ms  bigint,
    -- When it last reported with a clock that was close enough to that of the server to be given work.
    clock_right_at   timestamptz,
    constraint vantages_credential_class_check check ((operator_class = 'built_in') = (credential_hash is null)),
    constraint vantages_report_check check (
        (last_seen_at is null) = (agent_version is null) and (last_seen_at is null) = (address_families is null)
        and (last_seen_at is null) = (clock_offset_ms is null)
        and (clock_right_at is null or (last_seen_at is not null and clock_right_at <= last_seen_at)))
);
create unique index vantages_active_name_key on public.vantages (name) where revoked_at is null;
create unique index vantages_one_built_in_idx on public.vantages (operator_class) where operator_class = 'built_in' and revoked_at is null;
grant select, insert, update (revoked_at, last_seen_at, agent_version, address_families, clock_offset_ms, clock_right_at) on public.vantages to quittance_runtime;

create table public.vantage_enrolment_tokens (
    id         uuid        primary key,
    name       text        not null constraint vantage_enrolment_tokens_name_check check (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    token_hash bytea       not null constraint vantage_enrolment_tokens_token_hash_key unique
                           constraint vantage_enrolment_tokens_token_hash_check check (octet_length(token_hash) = 32),
    created_by uuid        not null references public.users (id),
    created_at timestamptz not null,
    expires_at timestamptz not null,
    -- Set once, together: a token enrols one vantage point.
    used_at    timestamptz,
    vantage_id uuid        constraint vantage_enrolment_tokens_vantage_id_key unique references public.vantages (id),
    constraint vantage_enrolment_tokens_expiry_check check (expires_at > created_at and expires_at <= created_at + interval '1 hour'),
    constraint vantage_enrolment_tokens_used_check check (
        (used_at is null) = (vantage_id is null) and used_at >= created_at and used_at < expires_at)
);
grant select, insert, update (used_at, vantage_id) on public.vantage_enrolment_tokens to quittance_runtime;
