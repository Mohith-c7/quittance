-- Privileges for the runtime role. They are granted to the group role quittance_runtime so that the
-- operator can choose the name of the login role; see docs/deployment/database.md.

do $$
begin
    if not exists (select from pg_catalog.pg_roles where rolname = 'quittance_runtime') then
        raise exception 'role quittance_runtime does not exist'
            using hint = 'Run the bootstrap SQL in docs/deployment/database.md first.';
    end if;
end
$$;

revoke all on schema public from public;
grant usage on schema public to quittance_runtime;

-- The server compares this table with the migrations it contains to decide whether it is ready.
grant select on public.schema_migrations to quittance_runtime;
