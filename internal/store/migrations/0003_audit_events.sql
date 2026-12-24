-- Append-only record of authentication and administration events.

create table public.audit_events (
    id            uuid        primary key,
    -- Null for events that belong to no organisation, such as a failed sign-in for an unknown address.
    org_id        uuid        references public.organizations (id),
    occurred_at   timestamptz not null,
    action        text        not null constraint audit_events_action_check check (action ~ '^[a-z_]+\.[a-z_]+$'),
    -- Null when nobody was signed in.
    actor_user_id uuid        references public.users (id),
    target_type   text        constraint audit_events_target_type_check check (target_type in ('user', 'api_key', 'organization')),
    target_id     uuid,
    details       jsonb       not null constraint audit_events_details_check check (jsonb_typeof(details) = 'object'),
    client_ip     inet,
    request_id    uuid,
    constraint audit_events_target_check check ((target_type is null) = (target_id is null))
);
create index audit_events_list_idx on public.audit_events (org_id, occurred_at, id);
alter table public.audit_events enable row level security;
alter table public.audit_events force row level security;
create policy tenant_isolation on public.audit_events
    using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
    with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
-- A transaction without an organisation may add events without one. It cannot read them: nobody can do that
-- through the server.
create policy without_organization on public.audit_events for insert
    with check (org_id is null and nullif(current_setting('app.org_id', true), '') is null);
grant select, insert on public.audit_events to quittance_runtime;

-- The missing privileges already stop the server. The triggers also stop the owner of the table from changing
-- rows by mistake.
create function public.reject_append_only_change() returns trigger
    language plpgsql
    set search_path = pg_catalog, pg_temp
as $$
begin
    raise exception 'table % is append-only', tg_table_name using errcode = 'object_not_in_prerequisite_state';
end
$$;
revoke all on function public.reject_append_only_change() from public;

create trigger reject_update_delete before update or delete on public.audit_events
    for each row execute function public.reject_append_only_change();
create trigger reject_truncate before truncate on public.audit_events
    for each statement execute function public.reject_append_only_change();
