create table regions
(
    id         uuid primary key      default uuidv7(),
    name       varchar(255) not null,
    created_at timestamptz  not null default now(),
    created_by uuid,
    updated_at timestamptz,
    updated_by uuid,
    deleted_at timestamptz,
    deleted_by uuid
);

create table districts
(
    id         uuid primary key      default uuidv7(),
    region_id  uuid         not null references regions (id),
    name       varchar(255) not null,
    created_at timestamptz  not null default now(),
    created_by uuid,
    updated_at timestamptz,
    updated_by uuid,
    deleted_at timestamptz,
    deleted_by uuid
);