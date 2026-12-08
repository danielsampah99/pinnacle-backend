create table if not exists users
(
    id                   uuid primary key      default uuidv7(),
    email                varchar(255) not null,
    password_hash        text         not null,
    display_name         text,
    branch_id            uuid,
    department_id        uuid,
    must_change_password boolean      not null default false,
    created_at           timestamptz  not null default now(),
    updated_at           timestamptz,
    updated_by           uuid,
    deleted_at           timestamptz,
    deleted_by           uuid,

    constraint users_email_not_blank check (btrim(email) <> '')
);

create unique index users_active_email_lower_unique_idx
    on users (lower(email))
    where deleted_at is null;