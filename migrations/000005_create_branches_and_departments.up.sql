create table branches
(
    id             uuid primary key      default uuidv7(),
    code           varchar(64)  not null,
    name           varchar(255) not null,
    description    text,
    is_head_office boolean      not null default false,
    created_at     timestamptz  not null default now(),
    created_by     uuid,
    updated_at     timestamptz,
    updated_by     uuid,
    deleted_at     timestamptz,
    deleted_by     uuid,

    constraint branches_code_not_blank check (btrim(code) <> ''),
    constraint branches_name_not_blank check (btrim(name) <> ''),
    constraint branches_description_length check (description is null or char_length(description) <= 1000)
);

create unique index branches_active_code_lower_unique_idx
    on branches (lower(code))
    where deleted_at is null;

create index branches_head_office_id_idx
    on branches (id)
    where deleted_at is null and is_head_office is true;

create table departments
(
    id          uuid primary key      default uuidv7(),
    code        varchar(64)  not null,
    name        varchar(255) not null,
    description text,
    created_at  timestamptz  not null default now(),
    created_by  uuid,
    updated_at  timestamptz,
    updated_by  uuid,
    deleted_at  timestamptz,
    deleted_by  uuid,

    constraint departments_code_not_blank check (btrim(code) <> ''),
    constraint departments_name_not_blank check (btrim(name) <> ''),
    constraint departments_description_length check (description is null or char_length(description) <= 1000)
);

create unique index departments_active_code_lower_unique_idx
    on departments (lower(code))
    where deleted_at is null;