create table agency_types
(
    id         uuid primary key      default uuidv7(),
    name       varchar(255) not null,
    code       varchar(5)   not null,
    created_at timestamptz  not null default now(),
    created_by uuid,
    updated_at timestamptz,
    updated_by uuid,
    deleted_at timestamptz,
    deleted_by uuid
);