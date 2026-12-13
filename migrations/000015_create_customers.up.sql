create table customers
(
    id                    uuid primary key      default uuidv7(),
    first_name            varchar(100) not null,
    last_name             varchar(100),
    customer_number       varchar(40),
    address               varchar(200),
    phone_number          varchar(12),
    birth_date            timestamptz,
    age                   int,

    created_at            timestamptz  not null default now(),
    created_by            uuid,
    updated_at            timestamptz,
    updated_by            uuid,
    deleted_at            timestamptz,
    deleted_by            uuid
);