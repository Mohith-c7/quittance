-- What enrolment, revocation and the vantage point inside the server need beyond 0006_vantages.sql.

alter table public.vantages
    -- The operator who revoked it. Null if the server replaced the vantage point inside it.
    add column revoked_by            uuid  references public.users (id),
    -- The private key of the vantage point inside the server, encrypted under the master key. The others keep theirs to
    -- themselves. Revoking erases it.
    add column encrypted_private_key bytea,
    add constraint vantages_revoked_by_check check (revoked_by is null or revoked_at is not null),
    add constraint vantages_private_key_check check (
        encrypted_private_key is null or (operator_class = 'built_in' and revoked_at is null));
grant update (revoked_by, encrypted_private_key) on public.vantages to quittance_runtime;

alter table public.vantage_enrolment_tokens
    -- The organisation in which the operator was working, for the audit log. An operator may have none.
    add column created_in_org_id    uuid        references public.organizations (id),
    -- What the holder of the token has to sign with the new key. A new challenge replaces the last one.
    add column challenge            bytea       constraint vantage_enrolment_tokens_challenge_check check (octet_length(challenge) = 32),
    add column challenge_expires_at timestamptz,
    add constraint vantage_enrolment_tokens_challenge_expiry_check check ((challenge is null) = (challenge_expires_at is null));
grant update (challenge, challenge_expires_at) on public.vantage_enrolment_tokens to quittance_runtime;

-- Audit events can be about vantage points now.
alter table public.audit_events drop constraint audit_events_target_type_check;
alter table public.audit_events add constraint audit_events_target_type_check
    check (target_type in ('user', 'api_key', 'organization', 'domain', 'vantage'));
