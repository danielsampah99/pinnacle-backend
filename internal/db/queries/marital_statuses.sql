-- name: CreateMaritalStatus :one
INSERT INTO marital_statuses (name, description, created_by)
VALUES ($1, $2, $3)
RETURNING id;


-- name: GetMaritalStatusByID :one
SELECT ms.id,
       ms.name,
       ms.description,
       ms.created_at,
       ms.created_by,
       creator.display_name AS created_by_name,
       ms.updated_at,
       ms.updated_by,
       updater.display_name AS updated_by_name
FROM marital_statuses AS ms
         LEFT JOIN users AS creator ON creator.id = ms.created_by
         LEFT JOIN users AS updater ON updater.id = ms.updated_by
WHERE ms.id = $1
  AND ms.deleted_at IS NULL;


-- name: ListActiveMaritalStatuses :many
SELECT id, name, description
FROM marital_statuses
WHERE deleted_at IS NULL
ORDER BY name, id;


-- name: UpdateMaritalStatus :one
UPDATE marital_statuses
SET name        = $2,
    description = $3,
    updated_at  = now(),
    updated_by  = $4
WHERE marital_statuses.id = $1
  AND deleted_at IS NULL
RETURNING id;


-- name: DeleteMaritalStatus :one
UPDATE marital_statuses
SET deleted_at = now(),
    deleted_by = $2
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;