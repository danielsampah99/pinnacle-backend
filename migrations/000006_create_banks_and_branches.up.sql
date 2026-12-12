create table banks
(
    id         uuid primary key      default uuidv7(),
    name       varchar(255) not null,
    prefix     varchar(64)  not null,
    swift_code varchar(11)  not null,
    created_at timestamptz  not null default now(),
    created_by uuid,
    updated_at timestamptz,
    updated_by uuid,
    deleted_at timestamptz,
    deleted_by uuid,

    constraint banks_name_not_blank check (btrim(name) <> '')
);

create table bank_branches
(
    id         uuid primary key      default uuidv7(),
    bank_id    uuid         not null references banks (id),
    name       varchar(255) not null,
    created_at timestamptz  not null default now(),
    created_by uuid,
    updated_at timestamptz,
    updated_by uuid,
    deleted_at timestamptz,
    deleted_by uuid
);

create index bank_branches_active_bank_id_idx
    on bank_branches (bank_id)
    where deleted_at is null;