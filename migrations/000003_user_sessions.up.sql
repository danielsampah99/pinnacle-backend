create table user_sessions
(
    token_hash bytea primary key,
    user_id    uuid        not null,
    created_at timestamptz not null default now(),
    expires_at timestamptz not null,
    revoked_at timestamptz,

    constraint user_sessions_token_hash_length check (octet_length(token_hash) = 32),
    constraint user_sessions_expiry_after_creation check (expires_at > created_at)
);

create index user_sessions_user_id_idx on user_sessions (user_id);
create index user_sessions_expires_at_idx on user_sessions (expires_at);