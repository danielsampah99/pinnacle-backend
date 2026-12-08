alter table if exists users
    add column if not exists created_by uuid;