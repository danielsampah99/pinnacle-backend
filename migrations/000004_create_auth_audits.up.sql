create table auth_login_audits
(
    id             uuid primary key     default uuidv7(),
    user_id        uuid,
    email          varchar(255),
    outcome        text        not null,
    failure_reason text,
    ip_address     inet,
    user_agent     text,
    created_at     timestamptz not null default now(),

    constraint auth_login_audits_outcome_check check (outcome in ('success', 'failure')),
    constraint auth_login_audits_failure_reason_check
        check ((outcome = 'success' and failure_reason is null)
            or (outcome = 'failure' and failure_reason is not null and btrim(failure_reason) <> '')),
    constraint auth_login_audits_email_length_check check (email is null or char_length(email) <= 255),
    constraint auth_login_audits_user_agent_length_check check (user_agent is null or char_length(user_agent) <= 1024),
    constraint auth_login_audits_failure_reason_length_check check (failure_reason is null or char_length(failure_reason) <= 64)
);

create index auth_login_audits_user_created_at_idx
    on auth_login_audits (user_id, created_at desc)
    where user_id is not null;

create index auth_login_audits_email_created_at_idx
    on auth_login_audits (email, created_at desc)
    where email is not null;

create index auth_login_audits_ip_created_at_idx
    on auth_login_audits (ip_address, created_at desc)
    where ip_address is not null;