-- name: CreateIDCardType :one
INSERT INTO id_card_types (name, description, created_by)
VALUES ($1, $2, $3)
RETURNING id;


-- name: GetIDCardTypeByID :one
SELECT ict.id,
       ict.name,
       ict.description,
       ict.created_at,
       ict.created_by,
       creator.display_name AS created_by_name,
       ict.updated_at,
       ict.updated_by,
       updater.display_name AS updated_by_name
FROM id_card_types AS ict
         LEFT JOIN users AS creator ON creator.id = ict.created_by
         LEFT JOIN users AS updater ON updater.id = ict.updated_by
WHERE ict.id = $1
  AND ict.deleted_at IS NULL;


-- name: ListActiveIDCardTypes :many
SELECT id, name, description
FROM id_card_types
WHERE deleted_at IS NULL
ORDER BY name, id;


-- name: UpdateIDCardType :one
UPDATE id_card_types
SET name        = $2,
    description = $3,
    updated_at  = now(),
    updated_by  = $4
WHERE id_card_types.id = $1
  AND deleted_at IS NULL
RETURNING id;


-- name: DeleteIDCardType :one
UPDATE id_card_types
SET deleted_at = now(),
    deleted_by = $2
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;