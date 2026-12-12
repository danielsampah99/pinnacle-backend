-- name: CreateOccupation :one
INSERT INTO occupations (name, category, description, created_by)
VALUES ($1, $2, $3, $4)
RETURNING id;


-- name: GetOccupationByID :one
SELECT o.id,
       o.name,
       o.category,
       o.description,
       o.created_at,
       o.created_by,
       creator.display_name AS created_by_name,
       o.updated_at,
       o.updated_by,
       updater.display_name AS updated_by_name
FROM occupations AS o
         LEFT JOIN users AS creator ON creator.id = o.created_by
         LEFT JOIN users AS updater ON updater.id = o.updated_by
WHERE o.id = $1
  AND o.deleted_at IS NULL;


-- name: ListActiveOccupations :many
SELECT id, name, category, description
FROM occupations
WHERE deleted_at IS NULL
ORDER BY name, id;


-- name: ListInfiniteActiveOccupations :many
SELECT id, name, category, description
FROM occupations
WHERE deleted_at IS NULL
  AND (sqlc.narg('cursor_id')::uuid IS NULL OR id > sqlc.narg('cursor_id')::uuid)
ORDER BY id
LIMIT 101;


-- name: UpdateOccupation :one
UPDATE occupations
SET name        = $2,
    category    = $3,
    description = $4,
    updated_at  = now(),
    updated_by  = $5
WHERE occupations.id = $1
  AND deleted_at IS NULL
RETURNING id;


-- name: DeleteOccupation :one
UPDATE occupations
SET deleted_at = now(),
    deleted_by = $2
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;