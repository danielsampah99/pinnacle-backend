-- name: CreateBankAccountType :one
INSERT INTO bank_account_types (name, description, created_by)
VALUES ($1, $2, $3)
RETURNING id;


-- name: GetBankAccountTypeByID :one
SELECT bat.id,
       bat.name,
       bat.description,
       bat.created_at,
       bat.created_by,
       creator.display_name AS created_by_name,
       bat.updated_at,
       bat.updated_by,
       updater.display_name AS updated_by_name
FROM bank_account_types AS bat
         LEFT JOIN users AS creator ON creator.id = bat.created_by
         LEFT JOIN users AS updater ON updater.id = bat.updated_by
WHERE bat.id = $1
  AND bat.deleted_at IS NULL;


-- name: ListActiveBankAccountTypes :many
SELECT id, name, description
FROM bank_account_types
WHERE deleted_at IS NULL
ORDER BY name, id;


-- name: UpdateBankAccountType :one
UPDATE bank_account_types
SET name        = $2,
    description = $3,
    updated_at  = now(),
    updated_by  = $4
WHERE bank_account_types.id = $1
  AND deleted_at IS NULL
RETURNING id;


-- name: DeleteBankAccountType :one
UPDATE bank_account_types
SET deleted_at = now(),
    deleted_by = $2
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;