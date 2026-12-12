create table occupations
(
    id          uuid primary key      default uuidv7(),
    name        varchar(255) not null,
    category    varchar(255),
    description text,
    created_at  timestamptz  not null default now(),
    created_by  uuid,
    updated_at  timestamptz,
    updated_by  uuid,
    deleted_at  timestamptz,
    deleted_by  uuid,

    constraint occupations_name_not_blank check (btrim(name) <> ''),
    constraint occupations_category_not_blank check (category is null or btrim(category) <> '')
);

create index occupations_active_name_lower_idx
    on occupations (lower(name), id)
    where deleted_at is null;